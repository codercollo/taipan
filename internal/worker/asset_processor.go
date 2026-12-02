package worker

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/platform/logger"
)

// AssetProcessor verifies the archive copy before making an upload deliverable.
// Preview/transcode generation can be added after this durable verification step.
type AssetProcessor struct {
	DB    *sql.DB
	Blobs domain.BlobStore
}

func NewAssetProcessor(db *sql.DB, blobs domain.BlobStore) *AssetProcessor {
	return &AssetProcessor{DB: db, Blobs: blobs}
}

func (p *AssetProcessor) ProcessOne(ctx context.Context) (bool, error) {
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var jobID int64
	var assetID, key, expectedHash, contentType string
	var expectedSize int64
	err = tx.QueryRowContext(ctx, `
		SELECT j.id, a.id::text, a.object_key, a.size_bytes, a.sha256, a.content_type
		FROM asset_jobs j JOIN assets a ON a.id=j.asset_id
		WHERE j.status IN ('QUEUED','FAILED') AND j.attempts < 5
		ORDER BY j.id FOR UPDATE OF j SKIP LOCKED LIMIT 1`).Scan(&jobID, &assetID, &key, &expectedSize, &expectedHash, &contentType)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	logger.FromContext(ctx).Info("asset job claimed", "job_id", jobID, "asset_id", assetID)
	if _, err = tx.ExecContext(ctx, `UPDATE asset_jobs SET status='PROCESSING', attempts=attempts+1, started_at=now(), last_error='' WHERE id=$1`, jobID); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}

	reader, err := p.Blobs.Get(ctx, key)
	var localPath string
	if err == nil {
		var tmp *os.File
		tmp, err = os.CreateTemp("", "taipan-asset-")
		if err == nil {
			localPath = tmp.Name()
			defer os.Remove(localPath)
		}
		h := sha256.New()
		var size int64
		if err == nil {
			size, err = io.Copy(tmp, io.TeeReader(reader, h))
		}
		closeErr := reader.Close()
		if tmp != nil {
			if e := tmp.Close(); err == nil {
				err = e
			}
		}
		if err == nil {
			err = closeErr
		}
		if err == nil && (size != expectedSize || fmt.Sprintf("%x", h.Sum(nil)) != expectedHash) {
			err = fmt.Errorf("archive verification failed: expected size/hash %d/%s, got %d/%x", expectedSize, expectedHash, size, h.Sum(nil))
		}
	}

	if err != nil {
		logger.FromContext(ctx).Error("asset job failed", "job_id", jobID, "asset_id", assetID, "outcome", "failure", slog.String("error", err.Error()))
		_, updateErr := p.DB.ExecContext(ctx, `UPDATE asset_jobs SET status=CASE WHEN attempts >= 5 THEN 'FAILED' ELSE 'QUEUED' END, last_error=$2 WHERE id=$1`, jobID, err.Error())
		return true, updateErr
	}
	previewKey := ""
	if strings.HasPrefix(contentType, "image/") || strings.HasPrefix(contentType, "video/") {
		previewKey, err = p.generatePreview(ctx, assetID, contentType, localPath)
		if err != nil {
			return p.fail(ctx, jobID, assetID, err)
		}
	}
	_, err = p.DB.ExecContext(ctx, `UPDATE assets SET status='READY', preview_key=$2 WHERE id=$1 AND status <> 'READY'`, assetID, previewKey)
	if err != nil {
		return true, err
	}
	_, err = p.DB.ExecContext(ctx, `UPDATE asset_jobs SET status='COMPLETE', completed_at=now() WHERE id=$1`, jobID)
	if err == nil {
		logger.FromContext(ctx).Info("asset job completed", "job_id", jobID, "asset_id", assetID, "outcome", "success")
	}
	return true, err
}

func (p *AssetProcessor) generatePreview(ctx context.Context, assetID, contentType, input string) (string, error) {
	extension := ".jpg"
	mime := "image/jpeg"
	args := []string{"-y", "-i", input, "-frames:v", "1", "-vf", "scale=640:-2"}
	if strings.HasPrefix(contentType, "video/") {
		extension = ".mp4"
		mime = "video/mp4"
		args = []string{"-y", "-i", input, "-t", "5", "-vf", "scale=640:-2", "-c:v", "libx264", "-preset", "ultrafast", "-an"}
	}
	out, err := os.CreateTemp("", "taipan-preview-*"+extension)
	if err != nil {
		return "", err
	}
	output := out.Name()
	if err = out.Close(); err != nil {
		return "", err
	}
	defer os.Remove(output)
	if err = exec.CommandContext(ctx, "ffmpeg", append(args, output)...).Run(); err != nil {
		return "", fmt.Errorf("generate preview: %w", err)
	}
	f, err := os.Open(output)
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("assets/%s/preview%s", assetID, extension)
	_, putErr := p.Blobs.Put(ctx, key, mime, f)
	closeErr := f.Close()
	if putErr != nil {
		return "", putErr
	}
	return key, closeErr
}

func (p *AssetProcessor) fail(ctx context.Context, jobID int64, assetID string, cause error) (bool, error) {
	_, err := p.DB.ExecContext(ctx, `UPDATE asset_jobs SET status=CASE WHEN attempts >= 5 THEN 'FAILED' ELSE 'QUEUED' END, last_error=$2 WHERE id=$1`, jobID, cause.Error())
	if err != nil {
		return true, err
	}
	_, err = p.DB.ExecContext(ctx, `UPDATE assets SET status='FAILED' WHERE id=$1 AND EXISTS (SELECT 1 FROM asset_jobs WHERE id=$2 AND attempts >= 5)`, assetID, jobID)
	return true, err
}

func (p *AssetProcessor) Run(ctx context.Context) error {
	for {
		processed, err := p.ProcessOne(ctx)
		if err != nil {
			return err
		}
		if processed {
			continue
		}
		t := time.NewTimer(500 * time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		}
	}
}

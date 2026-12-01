package postgres

import (
	"context"
	"database/sql"
	"github.com/codercollo/taipan/internal/domain"
	"time"
)

type AssetRepo struct{ DB *sql.DB }

func (r AssetRepo) ByID(ctx context.Context, id string) (domain.Asset, error) {
	var a domain.Asset
	err := r.DB.QueryRowContext(ctx, `SELECT id::text,tenant_id::text,owner_id,object_key,preview_key,content_type,size_bytes,sha256,status FROM assets WHERE id=$1`, id).Scan(&a.ID, &a.TenantID, &a.OwnerID, &a.Key, &a.PreviewKey, &a.ContentType, &a.Size, &a.SHA256, &a.Status)
	return a, err
}

func (r AssetRepo) CanView(ctx context.Context, tenantID, viewerID string, at time.Time) (bool, error) {
	var ok bool
	err := r.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM entitlements WHERE tenant_id=$1 AND viewer_id=$2 AND revoked_at IS NULL AND starts_at <= $3 AND expires_at > $3)`, tenantID, viewerID, at).Scan(&ok)
	return ok, err
}

func (r AssetRepo) Create(ctx context.Context, a domain.Asset) (domain.Asset, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return a, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `INSERT INTO assets(tenant_id,owner_id,object_key,content_type,size_bytes,sha256,status) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`, a.TenantID, a.OwnerID, a.Key, a.ContentType, a.Size, a.SHA256, a.Status).Scan(&a.ID)
	if err != nil {
		return a, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO asset_jobs(asset_id) VALUES($1)`, a.ID); err != nil {
		return a, err
	}
	if err = tx.Commit(); err != nil {
		return a, err
	}
	return a, nil
}
func (r AssetRepo) SetReady(ctx context.Context, id, preview string) (domain.Asset, error) {
	var a domain.Asset
	err := r.DB.QueryRowContext(ctx, `UPDATE assets SET status='READY',preview_key=$1 WHERE id=$2 RETURNING id::text,tenant_id::text,owner_id,object_key,preview_key,content_type,size_bytes,sha256,status`, preview, id).Scan(&a.ID, &a.TenantID, &a.OwnerID, &a.Key, &a.PreviewKey, &a.ContentType, &a.Size, &a.SHA256, &a.Status)
	return a, err
}

func (r AssetRepo) SetTelegramReference(ctx context.Context, id, fileID, botID string) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE assets SET telegram_file_id=$2, telegram_bot_id=$3 WHERE id=$1`, id, fileID, botID)
	return err
}

package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
	"io"
	"path/filepath"
	"time"
)

type ContentService struct {
	assets domain.AssetRepository
	blobs  domain.BlobStore
	clock  func() time.Time
}

func NewContentService(a domain.AssetRepository, b domain.BlobStore, now func() time.Time) *ContentService {
	if now == nil {
		now = time.Now
	}
	return &ContentService{assets: a, blobs: b, clock: now}
}

func (s *ContentService) Signer() domain.BlobSigner {
	signer, _ := s.blobs.(domain.BlobSigner)
	return signer
}
func (s *ContentService) Upload(ctx context.Context, tenantID, ownerID, name, contentType string, src io.Reader) (domain.Asset, error) {
	name = filepath.Base(name)
	if tenantID == "" || name == "" || name == "." {
		return domain.Asset{}, fmt.Errorf("tenant and filename are required")
	}
	hash := sha256.New()
	key := fmt.Sprintf("%s/assets/%d-%s", tenantID, s.clock().UnixNano(), name)
	limited := io.LimitReader(src, domain.MaxContentUploadBytes+1)
	obj, err := s.blobs.Put(ctx, key, contentType, io.TeeReader(limited, hash))
	if err != nil {
		return domain.Asset{}, err
	}
	if obj.Size > domain.MaxContentUploadBytes {
		_ = s.blobs.Delete(ctx, obj.Key)
		return domain.Asset{}, fmt.Errorf("file exceeds maximum size of 2000 MB")
	}
	asset, err := s.assets.Create(ctx, domain.Asset{TenantID: tenantID, OwnerID: ownerID, Key: obj.Key, ContentType: contentType, Size: obj.Size, SHA256: fmt.Sprintf("%x", hash.Sum(nil)), Status: string(domain.ContentUploading)})
	if err != nil {
		_ = s.blobs.Delete(ctx, obj.Key)
		return domain.Asset{}, err
	}
	return asset, nil
}
func (s *ContentService) MarkReady(ctx context.Context, id, previewKey string) (domain.Asset, error) {
	return s.assets.SetReady(ctx, id, previewKey)
}

func (s *ContentService) SetTelegramReference(ctx context.Context, assetID, fileID, botID string) error {
	return s.assets.SetTelegramReference(ctx, assetID, fileID, botID)
}

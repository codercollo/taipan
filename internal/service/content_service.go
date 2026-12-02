package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
	"io"
	"path/filepath"
	"sync"
	"time"
)

type ContentService struct {
	assets        domain.AssetRepository
	blobs         domain.BlobStore
	clock         func() time.Time
	pricing       domain.PricingRepository
	priceMu       sync.Mutex
	lastPriceEdit map[string]time.Time
}

func NewContentService(a domain.AssetRepository, b domain.BlobStore, now func() time.Time) *ContentService {
	if now == nil {
		now = time.Now
	}
	return &ContentService{assets: a, blobs: b, clock: now, lastPriceEdit: make(map[string]time.Time)}
}

func (s *ContentService) WithPricingRepository(r domain.PricingRepository) *ContentService {
	s.pricing = r
	return s
}
func (s *ContentService) CreatePricePlan(ctx context.Context, p domain.PricePlan) (domain.PricePlan, error) {
	if s.pricing == nil {
		return p, fmt.Errorf("pricing repository is required")
	}
	if err := p.Validate(); err != nil {
		return p, err
	}
	return s.pricing.CreatePricePlan(ctx, p)
}
func (s *ContentService) UpdatePricePlan(ctx context.Context, actor string, p domain.PricePlan, before any) (domain.PricePlan, error) {
	if s.pricing == nil {
		return p, fmt.Errorf("pricing repository is required")
	}
	if err := p.Validate(); err != nil {
		return p, err
	}
	s.priceMu.Lock()
	last := s.lastPriceEdit[p.ID]
	if !last.IsZero() && s.clock().Sub(last) < time.Minute {
		s.priceMu.Unlock()
		return p, fmt.Errorf("price edit rate limit exceeded")
	}
	s.lastPriceEdit[p.ID] = s.clock()
	s.priceMu.Unlock()
	updated, err := s.pricing.UpdatePricePlan(ctx, p)
	if err != nil {
		return p, err
	}
	if err = s.pricing.AuditPriceChange(ctx, p.TenantID, actor, "price_plan:"+p.ID, before, updated); err != nil {
		return p, err
	}
	return updated, nil
}
func (s *ContentService) CreatePost(ctx context.Context, p domain.Post) (domain.Post, error) {
	if s.pricing == nil {
		return p, fmt.Errorf("pricing repository is required")
	}
	if err := domain.ValidateAccessType(p.AccessType); err != nil {
		return p, err
	}
	return s.pricing.CreatePost(ctx, p)
}
func (s *ContentService) EditPostAccess(ctx context.Context, actor, postID, tenant string, a domain.AccessType, price *int64, tier *string, before any) (domain.Post, error) {
	if s.pricing == nil {
		return domain.Post{}, fmt.Errorf("pricing repository is required")
	}
	if err := domain.ValidateAccessType(a); err != nil {
		return domain.Post{}, err
	}
	p, err := s.pricing.UpdatePostAccess(ctx, postID, tenant, a, price, tier)
	if err != nil {
		return p, err
	}
	err = s.pricing.AuditPriceChange(ctx, tenant, actor, "post:"+postID, before, p)
	return p, err
}
func (s *ContentService) CreateCoupon(ctx context.Context, tenant string, c domain.Coupon) (string, error) {
	if s.pricing == nil {
		return "", fmt.Errorf("pricing repository is required")
	}
	if c.Kind != domain.CouponPercent && c.Kind != domain.CouponFixed {
		return "", fmt.Errorf("invalid coupon kind")
	}
	if c.MaxUses <= 0 || c.Value <= 0 {
		return "", fmt.Errorf("coupon value and uses must be positive")
	}
	return s.pricing.CreateCoupon(ctx, tenant, c)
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

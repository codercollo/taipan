package service

import (
	"context"
	"fmt"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

type AssetLookup interface {
	ByID(context.Context, string) (domain.Asset, error)
}
type EntitlementChecker interface {
	CanView(context.Context, string, string, time.Time) (bool, error)
}

type ContentDeliveryService struct {
	assets AssetLookup
	access EntitlementChecker
	signer domain.BlobSigner
	clock  func() time.Time
}

func NewContentDeliveryService(a AssetLookup, e EntitlementChecker, s domain.BlobSigner, now func() time.Time) *ContentDeliveryService {
	if now == nil {
		now = time.Now
	}
	return &ContentDeliveryService{assets: a, access: e, signer: s, clock: now}
}

func (s *ContentDeliveryService) URL(ctx context.Context, assetID, viewerID string, preview bool) (string, error) {
	if viewerID == "" {
		return "", fmt.Errorf("viewer id is required")
	}
	a, err := s.assets.ByID(ctx, assetID)
	if err != nil {
		return "", err
	}
	if a.Status != string(domain.ContentReady) {
		return "", fmt.Errorf("asset is not ready")
	}
	ok, err := s.access.CanView(ctx, a.TenantID, viewerID, s.clock().UTC())
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("viewer is not entitled")
	}
	key := a.Key
	if preview && a.PreviewKey != "" {
		key = a.PreviewKey
	}
	return s.signer.SignedURL(ctx, key, 5*time.Minute)
}

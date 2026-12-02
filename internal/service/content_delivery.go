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
	assets     AssetLookup
	access     EntitlementChecker
	deliveries interface {
		RecordDelivery(context.Context, domain.Delivery) error
	}
	signer domain.BlobSigner
	clock  func() time.Time
}

func (s *ContentDeliveryService) WithDeliveryRecorder(r interface {
	RecordDelivery(context.Context, domain.Delivery) error
}) *ContentDeliveryService {
	s.deliveries = r
	return s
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
	url, err := s.signer.SignedURL(ctx, key, 5*time.Minute)
	if err != nil {
		return "", err
	}
	if s.deliveries != nil {
		if err := s.deliveries.RecordDelivery(ctx, domain.Delivery{TenantID: a.TenantID, ViewerID: viewerID, AssetID: assetID, DeliveredAt: s.clock().UTC()}); err != nil {
			return "", err
		}
	}
	return url, nil
}

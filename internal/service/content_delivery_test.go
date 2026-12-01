package service

import (
	"context"
	"testing"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

type deliveryAssets struct{ asset domain.Asset }

func (f deliveryAssets) ByID(context.Context, string) (domain.Asset, error) { return f.asset, nil }

type deliveryAccess struct {
	allowed bool
	gotAt   time.Time
}

func (f *deliveryAccess) CanView(_ context.Context, _, _ string, at time.Time) (bool, error) {
	f.gotAt = at
	return f.allowed, nil
}

type deliverySigner struct {
	key    string
	expiry time.Duration
}

func (f *deliverySigner) SignedURL(_ context.Context, key string, expiry time.Duration) (string, error) {
	f.key, f.expiry = key, expiry
	return "signed://" + key, nil
}

func TestContentDeliveryRequiresEntitlement(t *testing.T) {
	access := &deliveryAccess{}
	signer := &deliverySigner{}
	s := NewContentDeliveryService(deliveryAssets{domain.Asset{ID: "a", TenantID: "t", Key: "master", Status: "READY"}}, access, signer, func() time.Time { return time.Unix(100, 0) })
	if _, err := s.URL(context.Background(), "a", "viewer", false); err == nil {
		t.Fatal("expected entitlement error")
	}
	if signer.key != "" {
		t.Fatal("signer called for unauthorized viewer")
	}
}

func TestContentDeliverySignsPreviewForEntitledViewer(t *testing.T) {
	access := &deliveryAccess{allowed: true}
	signer := &deliverySigner{}
	s := NewContentDeliveryService(deliveryAssets{domain.Asset{ID: "a", TenantID: "t", Key: "master", PreviewKey: "preview", Status: "READY"}}, access, signer, func() time.Time { return time.Unix(100, 0) })
	url, err := s.URL(context.Background(), "a", "viewer", true)
	if err != nil {
		t.Fatal(err)
	}
	if url != "signed://preview" || signer.key != "preview" {
		t.Fatalf("unexpected signed URL: %q key=%q", url, signer.key)
	}
	if signer.expiry != 5*time.Minute {
		t.Fatalf("expiry=%s", signer.expiry)
	}
}

func TestContentDeliveryRejectsUnreadyAsset(t *testing.T) {
	access := &deliveryAccess{allowed: true}
	s := NewContentDeliveryService(deliveryAssets{domain.Asset{ID: "a", TenantID: "t", Key: "master", Status: "UPLOADING"}}, access, &deliverySigner{}, time.Now)
	if _, err := s.URL(context.Background(), "a", "viewer", false); err == nil {
		t.Fatal("expected not-ready error")
	}
}

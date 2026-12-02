package service

import (
	"context"
	"github.com/codercollo/taipan/internal/domain"
	"testing"
	"time"
)

type pricingMemory struct {
	edits  int
	audits int
}

func (m *pricingMemory) CreatePricePlan(_ context.Context, p domain.PricePlan) (domain.PricePlan, error) {
	p.ID = "p1"
	return p, nil
}
func (m *pricingMemory) UpdatePricePlan(_ context.Context, p domain.PricePlan) (domain.PricePlan, error) {
	m.edits++
	return p, nil
}
func (m *pricingMemory) ListPricePlans(context.Context, string) ([]domain.PricePlan, error) {
	return nil, nil
}
func (m *pricingMemory) CreateCoupon(context.Context, string, domain.Coupon) (string, error) {
	return "c1", nil
}
func (m *pricingMemory) RedeemCoupon(context.Context, string, string, string, int64, time.Time) (domain.Coupon, error) {
	return domain.Coupon{}, nil
}
func (m *pricingMemory) AuditPriceChange(context.Context, string, string, string, any, any) error {
	m.audits++
	return nil
}
func (m *pricingMemory) CreatePost(_ context.Context, p domain.Post) (domain.Post, error) {
	return p, nil
}
func (m *pricingMemory) UpdatePostAccess(_ context.Context, id, tenant string, a domain.AccessType, price *int64, tier *string) (domain.Post, error) {
	return domain.Post{ID: id, TenantID: tenant, AccessType: a, PriceMinor: price, TierID: func() string {
		if tier == nil {
			return ""
		}
		return *tier
	}()}, nil
}
func (m *pricingMemory) RecordDelivery(context.Context, domain.Delivery) error { return nil }

func TestContentServiceAuditsAndRateLimitsPriceEdits(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := &pricingMemory{}
	s := NewContentService(nil, nil, func() time.Time { return now }).WithPricingRepository(r)
	p := domain.PricePlan{ID: "p1", TenantID: "t1", Name: "VIP", Kind: domain.PricePlanTier, PriceMinor: 100, Currency: "KES", Active: true}
	if _, err := s.UpdatePricePlan(context.Background(), "actor", p, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdatePricePlan(context.Background(), "actor", p, nil); err == nil {
		t.Fatal("expected rate limit")
	}
	if r.audits != 1 {
		t.Fatalf("audits=%d", r.audits)
	}
}

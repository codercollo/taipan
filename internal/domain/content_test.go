package domain

import (
	"testing"
	"time"
)

func TestPriceAndAccessGuardrails(t *testing.T) {
	p := PricePlan{Name: "VIP", Kind: PricePlanTier, PriceMinor: 1000, Currency: "KES"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := ValidateAccessType("tier:vip"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateAccessType("tier:"); err == nil {
		t.Fatal("expected invalid tier")
	}
	if err := ValidatePrice(100, 100); err == nil {
		t.Fatal("expected provider floor rejection")
	}
}

func TestPayoutPreviewAndCoupons(t *testing.T) {
	preview, err := NetPayoutPreview(10000, 200, 400)
	if err != nil {
		t.Fatal(err)
	}
	if preview.ProviderFeeMinor != 200 || preview.TaipanFeeMinor != 400 || preview.NetMinor != 9400 {
		t.Fatalf("preview=%+v", preview)
	}
	c := Coupon{Kind: CouponPercent, Value: 20, MaxUses: 1}
	discount, err := c.DiscountMinor(1000, time.Now())
	if err != nil || discount != 200 {
		t.Fatalf("discount=%d err=%v", discount, err)
	}
	c.UsedCount = 1
	if _, err = c.DiscountMinor(1000, time.Now()); err == nil {
		t.Fatal("expected exhausted coupon")
	}
}

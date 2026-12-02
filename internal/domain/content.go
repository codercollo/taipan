package domain

import (
	"fmt"
	"strings"
	"time"
)

// MaxContentUploadBytes follows the Telegram local Bot API 2000 MB limit.
const MaxContentUploadBytes int64 = 2_000_000_000

type ContentStatus string

const (
	ContentUploading ContentStatus = "UPLOADING"
	ContentReady     ContentStatus = "READY"
	ContentFailed    ContentStatus = "FAILED"
)

type PricePlanKind string

const (
	PricePlanSubscription PricePlanKind = "subscription"
	PricePlanTier         PricePlanKind = "tier"
	PricePlanDrop         PricePlanKind = "drop"
)

type PricePlan struct {
	ID, TenantID, Name, Currency, Scope string
	Kind                                PricePlanKind
	PriceMinor, DurationDays            int64
	Active                              bool
}

func (p PricePlan) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("price plan name is required")
	}
	if p.PriceMinor < 0 {
		return fmt.Errorf("price must not be negative")
	}
	if p.Currency == "" || len(p.Currency) != 3 {
		return fmt.Errorf("currency must be a three-letter code")
	}
	if p.Kind != PricePlanSubscription && p.Kind != PricePlanTier && p.Kind != PricePlanDrop {
		return fmt.Errorf("invalid price plan kind")
	}
	if p.DurationDays < 0 {
		return fmt.Errorf("duration must not be negative")
	}
	return nil
}

type AccessType string

const (
	AccessPublic      AccessType = "public"
	AccessSubscribers AccessType = "subscribers"
	AccessPayPerDrop  AccessType = "pay_per_drop"
)

func ValidateAccessType(access AccessType) error {
	if access == AccessPublic || access == AccessSubscribers || access == AccessPayPerDrop {
		return nil
	}
	if strings.HasPrefix(string(access), "tier:") && len(access) > len("tier:") {
		return nil
	}
	return fmt.Errorf("invalid access type %q", access)
}

func ValidatePrice(priceMinor, providerFloorMinor int64) error {
	if priceMinor <= providerFloorMinor {
		return fmt.Errorf("price must be above provider minimum")
	}
	return nil
}

type PayoutPreview struct{ GrossMinor, ProviderFeeMinor, TaipanFeeMinor, NetMinor int64 }

func NetPayoutPreview(grossMinor int64, providerFeeBPS, taipanFeeBPS int) (PayoutPreview, error) {
	if grossMinor < 0 || providerFeeBPS < 0 || taipanFeeBPS < 0 || providerFeeBPS+taipanFeeBPS > 10000 {
		return PayoutPreview{}, fmt.Errorf("invalid payout inputs")
	}
	provider := grossMinor * int64(providerFeeBPS) / 10000
	taipan := grossMinor * int64(taipanFeeBPS) / 10000
	return PayoutPreview{GrossMinor: grossMinor, ProviderFeeMinor: provider, TaipanFeeMinor: taipan, NetMinor: grossMinor - provider - taipan}, nil
}

type CouponKind string

const (
	CouponPercent CouponKind = "percent"
	CouponFixed   CouponKind = "fixed"
)

type Coupon struct {
	ID, TenantID, Code        string
	Kind                      CouponKind
	Value, MaxUses, UsedCount int64
	ExpiresAt                 time.Time
}

func (c Coupon) DiscountMinor(priceMinor int64, now time.Time) (int64, error) {
	if priceMinor < 0 || c.Value <= 0 || c.MaxUses <= 0 || c.UsedCount >= c.MaxUses {
		return 0, fmt.Errorf("coupon is not redeemable")
	}
	if !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt) {
		return 0, fmt.Errorf("coupon has expired")
	}
	var discount int64
	switch c.Kind {
	case CouponPercent:
		if c.Value > 100 {
			return 0, fmt.Errorf("coupon percentage is invalid")
		}
		discount = priceMinor * c.Value / 100
	case CouponFixed:
		discount = c.Value
	default:
		return 0, fmt.Errorf("invalid coupon kind")
	}
	if discount > priceMinor {
		discount = priceMinor
	}
	return discount, nil
}

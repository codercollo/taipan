package domain

import (
	"context"
	"io"
	"time"
)

type LedgerRepository interface {
	Post(ctx context.Context, transaction Transaction) (Transaction, error)
	ByID(ctx context.Context, id string) (Transaction, error)
}

type PaymentRepository interface {
	Create(context.Context, Payment) (Payment, error)
	ByReference(context.Context, string) (Payment, error)
	ByID(context.Context, string) (Payment, error)
	ByExternalReference(context.Context, string) (Payment, error)
	SetProviderReference(context.Context, string, ProviderReference) (Payment, error)
	Settle(context.Context, string, PaymentStatus, string) (Payment, error)
	Reverse(context.Context, string, string) (Payment, error)
}

type Outbox interface {
	Publish(context.Context, string, string, any) error
}

type PlanRepository interface {
	ByID(context.Context, string) (Plan, error)
	List(context.Context, bool) ([]Plan, error)
	GetTenantPlan(context.Context, string) (TenantPlan, error)
	SetTenantPlan(context.Context, string, TenantPlan) error
}

type TenantRepository interface {
	Create(context.Context, Tenant) (Tenant, error)
	ByOwner(context.Context, string) (Tenant, error)
}

type BotSession struct {
	BotID, TenantID, Step string
	ChatID, UserID        int64
	Payload               map[string]any
	UpdatedAt             time.Time
}

type BotSessionRepository interface {
	Get(context.Context, string, int64) (BotSession, error)
	Upsert(context.Context, BotSession) error
	Clear(context.Context, string, int64) error
}

type PricingRepository interface {
	CreatePricePlan(context.Context, PricePlan) (PricePlan, error)
	UpdatePricePlan(context.Context, PricePlan) (PricePlan, error)
	ListPricePlans(context.Context, string) ([]PricePlan, error)
	CreateCoupon(context.Context, string, Coupon) (string, error)
	RedeemCoupon(context.Context, string, string, string, int64, time.Time) (Coupon, error)
	AuditPriceChange(context.Context, string, string, string, any, any) error
	CreatePost(context.Context, Post) (Post, error)
	UpdatePostAccess(context.Context, string, string, AccessType, *int64, *string) (Post, error)
	RecordDelivery(context.Context, Delivery) error
}

type Post struct {
	ID, TenantID, AssetID, Caption, TierID string
	AccessType                             AccessType
	PriceMinor                             *int64
	Position                               int
}

type Delivery struct {
	TenantID, ViewerID, AssetID string
	DeliveredAt                 time.Time
}
type PayoutRepository interface {
	Create(context.Context, Payout) (Payout, error)
	ByID(context.Context, string) (Payout, error)
	SetProviderReference(context.Context, string, ProviderReference) (Payout, error)
	SetStatus(context.Context, string, PayoutStatus, string) (Payout, error)
}

type BlobStore interface {
	Put(context.Context, string, string, io.Reader) (BlobObject, error)
	Get(context.Context, string) (io.ReadCloser, error)
	Delete(context.Context, string) error
	PublicURL(string) string
}

type BlobSigner interface {
	SignedURL(context.Context, string, time.Duration) (string, error)
}
type BlobObject struct {
	Key, ContentType, ETag string
	Size                   int64
}
type Asset struct {
	ID, TenantID, OwnerID, Key, PreviewKey, ContentType, Status, TelegramFileID, TelegramBotID string
	Size                                                                                       int64
	SHA256                                                                                     string
}
type AssetRepository interface {
	Create(context.Context, Asset) (Asset, error)
	SetReady(context.Context, string, string) (Asset, error)
	SetTelegramReference(context.Context, string, string, string) error
}

type Entitlement struct {
	ID, TenantID, ViewerID, Scope string
	StartsAt, ExpiresAt           time.Time
	RevokedAt                     *time.Time
}

type EntitlementRepository interface {
	Active(context.Context, string, string, time.Time) ([]Entitlement, error)
	CanView(context.Context, string, string, string, time.Time) (bool, error)
	Renew(context.Context, string, string, time.Time, time.Duration) (Entitlement, error)
}

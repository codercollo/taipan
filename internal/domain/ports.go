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

package domain

import "context"

type CollectRequest struct {
	Provider          string
	AmountMinor       int64
	Currency          string
	PhoneNumber       string
	ExternalReference string
	CallbackURL       string
}

type ProviderReference struct {
	Provider          string
	Reference         string
	CheckoutRequestID string
}
type PaymentStatus string

const (
	PaymentQueued   PaymentStatus = "QUEUED"
	PaymentSuccess  PaymentStatus = "SUCCESS"
	PaymentFailed   PaymentStatus = "FAILED"
	PaymentReversed PaymentStatus = "REVERSED"
)

type Payment struct {
	ID                string
	TenantID          string
	ViewerID          string
	Provider          string
	ProviderReference string
	CheckoutRequestID string
	ExternalReference string
	Status            PaymentStatus
	AmountMinor       int64
	Currency          string
	LedgerTxnID       string
	PriceSnapshot     map[string]any
	CouponID          string
}

type PaymentEvent struct {
	Provider          string
	ProviderReference string
	CheckoutRequestID string
	ExternalReference string
	Status            PaymentStatus
	AmountMinor       int64
	Currency          string
}

type ProviderStatus struct {
	Status            PaymentStatus
	ProviderReference string
	AmountMinor       int64
	Currency          string
}
type PayoutRequest struct {
	AmountMinor   int64
	Currency      string
	DestinationID string
}
type PayoutStatus string

const (
	PayoutRequested PayoutStatus = "REQUESTED"
	PayoutHeld      PayoutStatus = "HELD"
	PayoutSubmitted PayoutStatus = "SUBMITTED"
	PayoutPaid      PayoutStatus = "PAID"
	PayoutFailed    PayoutStatus = "FAILED"
)

type Payout struct {
	ID, TenantID, Provider, ProviderReference, DestinationID, HoldTxnID string
	Status                                                              PayoutStatus
	AmountMinor                                                         int64
	Currency                                                            string
}
type PaymentProvider interface {
	Collect(context.Context, CollectRequest) (ProviderReference, error)
	Payout(context.Context, PayoutRequest) (ProviderReference, error)
	Status(context.Context, ProviderReference) (ProviderStatus, error)
}

package payments

import (
	"context"
	"errors"
	"fmt"

	"github.com/codercollo/taipan/internal/domain"
)

type Registry struct {
	Providers map[string]domain.PaymentProvider
	Default   string
}

func NewRegistry(payhero domain.PaymentProvider, nowpayments domain.PaymentProvider) *Registry {
	r := &Registry{Providers: map[string]domain.PaymentProvider{"payhero": payhero, "nowpayments": nowpayments}, Default: "payhero"}
	return r
}

func (r *Registry) Resolve(name string) (domain.PaymentProvider, error) {
	if name == "" {
		name = r.Default
	}
	if name == "paystack" {
		return nil, errors.New("paystack provider is not configured")
	}
	p, ok := r.Providers[name]
	if !ok || p == nil {
		return nil, fmt.Errorf("payment provider %q is not configured", name)
	}
	return p, nil
}

func (r *Registry) Collect(ctx context.Context, req domain.CollectRequest) (domain.ProviderReference, error) {
	p, err := r.Resolve(req.Provider)
	if err != nil {
		return domain.ProviderReference{}, err
	}
	return p.Collect(ctx, req)
}
func (r *Registry) Status(ctx context.Context, ref domain.ProviderReference) (domain.ProviderStatus, error) {
	p, err := r.Resolve(ref.Provider)
	if err != nil {
		return domain.ProviderStatus{}, err
	}
	return p.Status(ctx, ref)
}
func (r *Registry) Payout(ctx context.Context, req domain.PayoutRequest) (domain.ProviderReference, error) {
	p, err := r.Resolve(r.Default)
	if err != nil {
		return domain.ProviderReference{}, err
	}
	return p.Payout(ctx, req)
}

var _ domain.PaymentProvider = (*Registry)(nil)

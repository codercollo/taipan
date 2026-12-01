//go:build devtools

package devtools

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

type FakeProvider struct {
	Outcome     string // success, failed, pending, timeout
	AmountMinor int64
	Currency    string
	mu          sync.Mutex
	refs        map[string]domain.ProviderStatus
	next        int
}

func NewFakeProvider(outcome string) *FakeProvider {
	return &FakeProvider{Outcome: outcome, Currency: "KES", refs: map[string]domain.ProviderStatus{}}
}

func (f *FakeProvider) Collect(_ context.Context, req domain.CollectRequest) (domain.ProviderReference, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Outcome == "failed" {
		return domain.ProviderReference{}, errors.New("simulated payment failure")
	}
	if f.Outcome == "timeout" {
		return domain.ProviderReference{}, context.DeadlineExceeded
	}
	if f.refs == nil {
		f.refs = map[string]domain.ProviderStatus{}
	}
	f.next++
	ref := fmt.Sprintf("fake-%d-%d", time.Now().UnixNano(), f.next)
	status := domain.PaymentStatus(domain.PaymentSuccess)
	if f.Outcome == "pending" || f.Outcome == "delayed" {
		status = domain.PaymentQueued
	}
	currency := req.Currency
	if currency == "" {
		currency = f.Currency
	}
	f.refs[ref] = domain.ProviderStatus{Status: status, ProviderReference: ref, AmountMinor: req.AmountMinor, Currency: currency}
	return domain.ProviderReference{Reference: ref, CheckoutRequestID: "checkout-" + ref}, nil
}

func (f *FakeProvider) Status(_ context.Context, ref domain.ProviderReference) (domain.ProviderStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	status, ok := f.refs[ref.Reference]
	if !ok {
		return domain.ProviderStatus{}, errors.New("fake reference not found")
	}
	return status, nil
}

func (f *FakeProvider) Payout(_ context.Context, req domain.PayoutRequest) (domain.ProviderReference, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	ref := fmt.Sprintf("fake-payout-%d-%d", time.Now().UnixNano(), f.next)
	status := domain.PaymentSuccess
	if f.Outcome == "failed" {
		status = domain.PaymentFailed
	}
	if f.Outcome == "pending" || f.Outcome == "delayed" {
		status = domain.PaymentQueued
	}
	if f.refs == nil {
		f.refs = map[string]domain.ProviderStatus{}
	}
	f.refs[ref] = domain.ProviderStatus{Status: status, ProviderReference: ref, AmountMinor: req.AmountMinor, Currency: req.Currency}
	return domain.ProviderReference{Reference: ref}, nil
}

func (f *FakeProvider) SetStatus(reference string, status domain.PaymentStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.refs[reference]; ok {
		p.Status = status
		f.refs[reference] = p
	}
}

func (f *FakeProvider) Charge() error {
	switch f.Outcome {
	case "success":
		return nil
	case "failed":
		return errors.New("simulated payment failure")
	case "pending":
		return errors.New("simulated pending payment")
	default:
		return errors.New("unknown fake payment outcome")
	}
}

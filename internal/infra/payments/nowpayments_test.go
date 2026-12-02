package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/codercollo/taipan/internal/domain"
)

func TestNOWPaymentsCollectAndStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "api-key" {
			t.Fatalf("missing API key")
		}
		if r.URL.Path == "/v1/payment" {
			_, _ = w.Write([]byte(`{"payment_id":12345,"payment_status":"waiting"}`))
			return
		}
		if r.URL.Path == "/v1/payment/12345" {
			_, _ = w.Write([]byte(`{"payment_id":12345,"payment_status":"finished","price_amount":1.250000,"price_currency":"usdt"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	p := NewNOWPayments("api-key", "secret", server.URL)
	ref, err := p.Collect(context.Background(), domain.CollectRequest{AmountMinor: 1250000, Currency: "USDT", ExternalReference: "order-1"})
	if err != nil {
		t.Fatal(err)
	}
	if ref.Reference != "12345" || ref.Provider != "nowpayments" {
		t.Fatalf("unexpected ref: %+v", ref)
	}
	status, err := p.Status(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != domain.PaymentSuccess || status.AmountMinor != 1250000 || status.Currency != "USDT" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestNOWPaymentsIPNSignatureSortsKeysAndRejectsTamper(t *testing.T) {
	p := NewNOWPayments("", "secret", "")
	body := []byte(`{"z":2,"nested":{"b":2,"a":1},"a":1}`)
	canonical, err := canonicalJSON(body)
	if err != nil {
		t.Fatal(err)
	}
	h := hmac.New(sha512.New, []byte("secret"))
	_, _ = h.Write(canonical)
	valid := hex.EncodeToString(h.Sum(nil))
	if err := p.VerifyIPNSignature(body, valid); err != nil {
		t.Fatal(err)
	}
	if err := p.VerifyIPNSignature([]byte(strings.Replace(string(body), "2", "3", 1)), valid); err == nil {
		t.Fatal("expected tampered payload rejection")
	}
}

func TestRegistryResolvesProviders(t *testing.T) {
	payhero := &fakeProvider{}
	now := &fakeProvider{}
	r := NewRegistry(payhero, now)
	if got, err := r.Resolve("nowpayments"); err != nil || got != now {
		t.Fatalf("unexpected nowpayments provider: %v %v", got, err)
	}
	if _, err := r.Resolve("paystack"); err == nil {
		t.Fatal("expected paystack fallback error")
	}
}

type fakeProvider struct{}

func (*fakeProvider) Collect(context.Context, domain.CollectRequest) (domain.ProviderReference, error) {
	return domain.ProviderReference{}, nil
}
func (*fakeProvider) Payout(context.Context, domain.PayoutRequest) (domain.ProviderReference, error) {
	return domain.ProviderReference{}, nil
}
func (*fakeProvider) Status(context.Context, domain.ProviderReference) (domain.ProviderStatus, error) {
	return domain.ProviderStatus{}, nil
}

package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/codercollo/taipan/internal/domain"
)

func TestParsePayHeroEventUsesCallbackAsHint(t *testing.T) {
	event, err := ParsePayHeroEvent([]byte(`{"status":"completed","reference":"ph-1","amount":1250,"currency":"KES"}`))
	if err != nil {
		t.Fatal(err)
	}
	if event.Status != domain.PaymentSuccess || event.ProviderReference != "ph-1" || event.AmountMinor != 1250 {
		t.Fatalf("unexpected event: %+v", event)
	}
}

func TestParseNOWPaymentsEvent(t *testing.T) {
	event, err := ParseNOWPaymentsEvent([]byte(`{"payment_id":42,"order_id":"order-1","payment_status":"finished","price_amount":1.250000,"price_currency":"usdc"}`))
	if err != nil {
		t.Fatal(err)
	}
	if event.Provider != "nowpayments" || event.ProviderReference != "42" || event.AmountMinor != 1250000 || event.Currency != "USDC" {
		t.Fatalf("unexpected event: %+v", event)
	}
}

func TestNOWPaymentsWebhookRejectsInvalidSignature(t *testing.T) {
	h := NOWPaymentsWebhookHandler(nil, signatureVerifier{err: true})
	r := httptest.NewRequest(http.MethodPost, "/webhooks/nowpayments", strings.NewReader(`{"payment_id":42}`))
	r.Header.Set("x-nowpayments-sig", "bad")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

type signatureVerifier struct{ err bool }

func (v signatureVerifier) VerifyIPNSignature([]byte, string) error {
	if v.err {
		return testingError("invalid")
	}
	return nil
}

type testingError string

func (e testingError) Error() string { return string(e) }

func TestParsePayHeroEventAcceptsPendingCallback(t *testing.T) {
	event, err := ParsePayHeroEvent([]byte(`{"result":"pending","provider_reference":"ph-2"}`))
	if err != nil {
		t.Fatal(err)
	}
	if event.Status != domain.PaymentQueued {
		t.Fatalf("expected queued, got %s", event.Status)
	}
}

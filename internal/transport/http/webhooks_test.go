package http

import (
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

func TestParsePayHeroEventAcceptsPendingCallback(t *testing.T) {
	event, err := ParsePayHeroEvent([]byte(`{"result":"pending","provider_reference":"ph-2"}`))
	if err != nil {
		t.Fatal(err)
	}
	if event.Status != domain.PaymentQueued {
		t.Fatalf("expected queued, got %s", event.Status)
	}
}

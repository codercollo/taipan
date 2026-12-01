package http

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/service"
)

// PayHero callbacks are deliberately decoded into a small, tolerant shape.
// The callback is only a lookup hint; BillingService confirms with Status.
func ParsePayHeroEvent(body []byte) (domain.PaymentEvent, error) {
	var raw struct {
		Status            string `json:"status"`
		Result            string `json:"result"`
		Reference         string `json:"reference"`
		ProviderReference string `json:"provider_reference"`
		CheckoutRequestID string `json:"CheckoutRequestID"`
		ExternalReference string `json:"external_reference"`
		Amount            int64  `json:"amount"`
		Currency          string `json:"currency"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return domain.PaymentEvent{}, fmt.Errorf("invalid PayHero callback: %w", err)
	}
	status := strings.ToUpper(raw.Status)
	if status == "" {
		status = strings.ToUpper(raw.Result)
	}
	var paymentStatus domain.PaymentStatus
	switch status {
	case "SUCCESS", "COMPLETED", "PAID":
		paymentStatus = domain.PaymentSuccess
	case "FAILED", "CANCELLED", "CANCELED":
		paymentStatus = domain.PaymentFailed
	default:
		paymentStatus = domain.PaymentQueued
	}
	ref := raw.ProviderReference
	if ref == "" {
		ref = raw.Reference
	}
	return domain.PaymentEvent{Provider: "payhero", ProviderReference: ref, CheckoutRequestID: raw.CheckoutRequestID, ExternalReference: raw.ExternalReference, Status: paymentStatus, AmountMinor: raw.Amount, Currency: raw.Currency}, nil
}

func PayHeroWebhookHandler(billing *service.BillingService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		event, err := ParsePayHeroEvent(body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if _, err = billing.Confirm(r.Context(), event); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
}

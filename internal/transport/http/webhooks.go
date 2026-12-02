package http

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/service"
)

type NOWPaymentsIPNVerifier interface{ VerifyIPNSignature([]byte, string) error }

func ParseNOWPaymentsEvent(body []byte) (domain.PaymentEvent, error) {
	var raw struct {
		PaymentID json.RawMessage `json:"payment_id"`
		OrderID   string          `json:"order_id"`
		Status    string          `json:"payment_status"`
		Amount    json.Number     `json:"price_amount"`
		Currency  string          `json:"price_currency"`
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return domain.PaymentEvent{}, fmt.Errorf("invalid NOWPayments callback: %w", err)
	}
	ref := strings.Trim(string(raw.PaymentID), `"`)
	amount, err := strconv.ParseFloat(raw.Amount.String(), 64)
	if err != nil {
		return domain.PaymentEvent{}, fmt.Errorf("invalid NOWPayments amount: %w", err)
	}
	status := domain.PaymentQueued
	switch strings.ToLower(raw.Status) {
	case "failed", "expired", "refunded", "partially_paid":
		status = domain.PaymentFailed
	case "finished", "confirmed":
		status = domain.PaymentSuccess
	}
	return domain.PaymentEvent{Provider: "nowpayments", ProviderReference: ref, ExternalReference: raw.OrderID, Status: status, AmountMinor: int64(math.Round(amount * 1_000_000)), Currency: strings.ToUpper(raw.Currency)}, nil
}

func NOWPaymentsWebhookHandler(billing *service.BillingService, verifier NOWPaymentsIPNVerifier) http.Handler {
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
		if verifier == nil || verifier.VerifyIPNSignature(body, r.Header.Get("x-nowpayments-sig")) != nil {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		event, err := ParseNOWPaymentsEvent(body)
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

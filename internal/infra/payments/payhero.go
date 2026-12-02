package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/codercollo/taipan/internal/domain"
)

const defaultPayHeroBaseURL = "https://backend.payhero.co.ke"

// PayHero callbacks are hints only; callers must confirm status before ledger settlement.
type PayHero struct {
	BaseURL   string
	BasicAuth string
	ChannelID int
	Client    *http.Client
}

func NewPayHero(basicAuth string, channelID int, baseURL string) *PayHero {
	if baseURL == "" {
		baseURL = defaultPayHeroBaseURL
	}
	return &PayHero{BaseURL: strings.TrimRight(baseURL, "/"), BasicAuth: basicAuth, ChannelID: channelID, Client: http.DefaultClient}
}

func (p *PayHero) Collect(ctx context.Context, req domain.CollectRequest) (domain.ProviderReference, error) {
	if req.AmountMinor <= 0 || req.Currency != "KES" {
		return domain.ProviderReference{}, fmt.Errorf("payhero supports positive KES amounts only")
	}
	body := map[string]any{"amount": req.AmountMinor, "phone_number": req.PhoneNumber, "channel_id": p.ChannelID, "provider": "m-pesa", "external_reference": req.ExternalReference, "callback_url": req.CallbackURL}
	var out struct {
		Success           bool   `json:"success"`
		Status            string `json:"status"`
		Reference         string `json:"reference"`
		CheckoutRequestID string `json:"CheckoutRequestID"`
	}
	if err := p.doJSON(ctx, http.MethodPost, "/api/v2/payments", body, &out); err != nil {
		return domain.ProviderReference{}, err
	}
	if !out.Success || out.Reference == "" {
		return domain.ProviderReference{}, fmt.Errorf("payhero rejected payment: status=%s", out.Status)
	}
	return domain.ProviderReference{Provider: "payhero", Reference: out.Reference, CheckoutRequestID: out.CheckoutRequestID}, nil
}

func (p *PayHero) Status(ctx context.Context, ref domain.ProviderReference) (domain.ProviderStatus, error) {
	if ref.Reference == "" {
		return domain.ProviderStatus{}, fmt.Errorf("payhero reference is required")
	}
	path := "/api/v2/transaction-status?" + url.Values{"reference": []string{ref.Reference}}.Encode()
	var out struct {
		Status            string `json:"status"`
		ProviderReference string `json:"provider_reference"`
		Amount            int64  `json:"amount"`
		Currency          string `json:"currency"`
	}
	if err := p.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return domain.ProviderStatus{}, err
	}
	return domain.ProviderStatus{Status: domain.PaymentStatus(strings.ToUpper(out.Status)), ProviderReference: out.ProviderReference, AmountMinor: out.Amount, Currency: out.Currency}, nil
}

func (p *PayHero) Payout(context.Context, domain.PayoutRequest) (domain.ProviderReference, error) {
	return domain.ProviderReference{}, fmt.Errorf("payhero payout integration is not enabled yet")
}

func (p *PayHero) doJSON(ctx context.Context, method, path string, payload, out any) error {
	var body *strings.Reader
	if payload == nil {
		body = strings.NewReader("")
	} else {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = strings.NewReader(string(raw))
	}
	req, err := http.NewRequestWithContext(ctx, method, p.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Basic "+strings.TrimPrefix(p.BasicAuth, "Basic "))
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("payhero HTTP %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode payhero response: %w", err)
	}
	return nil
}

func ParseChannelID(value string) (int, error) { return strconv.Atoi(value) }

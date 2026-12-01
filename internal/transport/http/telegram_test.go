package http

import (
	"context"
	"github.com/codercollo/taipan/internal/transport/bot"
	"net/http/httptest"
	"strings"
	"testing"
)

type telegramMessenger struct{ calls int }

func (m *telegramMessenger) SendMessage(context.Context, int64, string, bot.Keyboard) error {
	m.calls++
	return nil
}
func (*telegramMessenger) EditMessage(context.Context, int64, int, string, bot.Keyboard) error {
	return nil
}
func (*telegramMessenger) AnswerCallback(context.Context, string) error { return nil }

func TestTelegramWebhookAcknowledgesCommand(t *testing.T) {
	r := httptest.NewRequest("POST", "/webhooks/telegram/123", strings.NewReader(`{"message":{"text":"/start"}}`))
	w := httptest.NewRecorder()
	m := &telegramMessenger{}
	TelegramWebhookHandler(nil, "", m)(w, r)
	if w.Code != 200 {
		t.Fatalf("status=%d, want 200", w.Code)
	}
	if m.calls != 1 {
		t.Fatalf("sendMessage calls=%d, want 1", m.calls)
	}
}

func TestTelegramWebhookRejectsBadSecret(t *testing.T) {
	r := httptest.NewRequest("POST", "/webhooks/telegram/123", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	TelegramWebhookHandler(nil, "secret", nil)(w, r)
	if w.Code != 401 {
		t.Fatalf("status=%d, want 401", w.Code)
	}
}

func TestTelegramWebhookRoutesDeepLinkAndCallback(t *testing.T) {
	m := &telegramMessenger{}
	deepLink := `{"message":{"chat":{"id":7},"text":"/start pricing"}}`
	w := httptest.NewRecorder()
	TelegramWebhookHandler(nil, "", m)(w, httptest.NewRequest("POST", "/webhooks/telegram/123", strings.NewReader(deepLink)))
	if w.Code != 200 || m.calls != 1 {
		t.Fatalf("deep link status=%d calls=%d", w.Code, m.calls)
	}
	callback := `{"callback_query":{"id":"cb","data":"pricing","message":{"message_id":9,"chat":{"id":7}}}}`
	w = httptest.NewRecorder()
	TelegramWebhookHandler(nil, "", m)(w, httptest.NewRequest("POST", "/webhooks/telegram/123", strings.NewReader(callback)))
	if w.Code != 200 {
		t.Fatalf("callback status=%d", w.Code)
	}
}

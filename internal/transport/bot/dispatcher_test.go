package bot

import (
	"context"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
	"testing"
)

type fakeMessenger struct {
	sent, edited, answered int
	text                   string
	keyboard               Keyboard
}

type fakeSessions struct{ values map[string]domain.BotSession }

func (s *fakeSessions) key(bot string, chat int64) string { return fmt.Sprintf("%s/%d", bot, chat) }
func (s *fakeSessions) Get(_ context.Context, bot string, chat int64) (domain.BotSession, error) {
	v, ok := s.values[s.key(bot, chat)]
	if !ok {
		return domain.BotSession{}, fmt.Errorf("not found")
	}
	return v, nil
}
func (s *fakeSessions) Upsert(_ context.Context, v domain.BotSession) error {
	if s.values == nil {
		s.values = map[string]domain.BotSession{}
	}
	s.values[s.key(v.BotID, v.ChatID)] = v
	return nil
}
func (s *fakeSessions) Clear(_ context.Context, bot string, chat int64) error {
	delete(s.values, s.key(bot, chat))
	return nil
}

func (f *fakeMessenger) SendMessage(_ context.Context, _ int64, text string, keyboard Keyboard) error {
	f.sent++
	f.text, f.keyboard = text, keyboard
	return nil
}
func (f *fakeMessenger) EditMessage(_ context.Context, _ int64, _ int, text string, keyboard Keyboard) error {
	f.edited++
	f.text, f.keyboard = text, keyboard
	return nil
}
func (f *fakeMessenger) AnswerCallback(context.Context, string) error { f.answered++; return nil }

func TestNormalizeAliasesAndDeepLinks(t *testing.T) {
	tests := []struct {
		name, text, callback, payload string
		want                          Intent
	}{
		{"plain pricing", "pricing", "", "", IntentPricing},
		{"slash alias", "/prices", "", "", IntentPricing},
		{"mention", "/help@taipan_x_bot", "", "", IntentSupport},
		{"deep link", "/start pricing", "", "", IntentPricing},
		{"payload", "/start", "", "pricing", IntentPricing},
		{"callback", "", "how_it_works", "", IntentHowItWorks},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Normalize(tc.text, tc.callback, tc.payload); got != tc.want {
				t.Fatalf("intent=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestDispatcherSendsWelcomeWithGrid(t *testing.T) {
	m := &fakeMessenger{}
	if err := (Dispatcher{Messenger: m}).Handle(context.Background(), Event{ChatID: 42, Text: "/start"}); err != nil {
		t.Fatal(err)
	}
	if m.sent != 1 || m.edited != 0 || len(m.keyboard) != 2 || len(m.keyboard[0]) != 2 {
		t.Fatalf("send=%d edit=%d keyboard=%v", m.sent, m.edited, m.keyboard)
	}
}

func TestDispatcherAcknowledgesAndEditsCallback(t *testing.T) {
	m := &fakeMessenger{}
	if err := (Dispatcher{Messenger: m}).Handle(context.Background(), Event{ChatID: 42, MessageID: 7, CallbackID: "cb1", CallbackData: "pricing"}); err != nil {
		t.Fatal(err)
	}
	if m.answered != 1 || m.edited != 1 || m.sent != 0 || m.text == "" {
		t.Fatalf("answered=%d edited=%d sent=%d", m.answered, m.edited, m.sent)
	}
}

func TestDeepLinksAndCheckoutActions(t *testing.T) {
	if got := ParseDeepLink("post_abc"); got.Kind != "post" || got.Value != "abc" {
		t.Fatalf("deep link=%+v", got)
	}
	if got := Normalize("", "checkout:nowpayments", ""); got != IntentCheckout {
		t.Fatalf("intent=%q", got)
	}
	m := &fakeMessenger{}
	if err := (Dispatcher{Messenger: m}).Handle(context.Background(), Event{ChatID: 42, StartPayload: "post_abc"}); err != nil {
		t.Fatal(err)
	}
	if len(m.keyboard) != 2 || m.keyboard[1][1].Data != "checkout:nowpayments" {
		t.Fatalf("keyboard=%v", m.keyboard)
	}
}

func TestDispatcherPersistsCheckoutAndConnectSteps(t *testing.T) {
	sessions := &fakeSessions{}
	m := &fakeMessenger{}
	d := Dispatcher{Messenger: m, Sessions: sessions}
	if err := d.Handle(context.Background(), Event{BotID: "master", ChatID: 9, CallbackData: "connect_bot"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := sessions.Get(context.Background(), "master", 9); got.Step != "connect_bot_token" {
		t.Fatalf("session=%+v", got)
	}
	if err := d.Handle(context.Background(), Event{BotID: "master", ChatID: 9, CallbackData: "checkout:payhero"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := sessions.Get(context.Background(), "master", 9); got.Step != "checkout_phone_or_invoice" {
		t.Fatalf("session=%+v", got)
	}
}

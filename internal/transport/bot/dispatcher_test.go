package bot

import (
	"context"
	"testing"
)

type fakeMessenger struct {
	sent, edited, answered int
	text                   string
	keyboard               Keyboard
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

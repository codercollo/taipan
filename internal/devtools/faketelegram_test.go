//go:build devtools

package devtools

import (
	"context"
	"testing"

	"github.com/codercollo/taipan/internal/transport/bot"
)

func TestFakeTelegramRecordsInteractiveFlow(t *testing.T) {
	f := &FakeTelegram{}
	d := bot.Dispatcher{Messenger: f}
	if err := d.Handle(context.Background(), bot.Event{ChatID: 7, Text: "/start"}); err != nil {
		t.Fatal(err)
	}
	first := f.History()[0]
	if first.MessageID != 1 || first.Edited || len(first.Keyboard) != 2 {
		t.Fatalf("first=%+v", first)
	}
	if err := d.Handle(context.Background(), bot.Event{ChatID: 7, MessageID: first.MessageID, CallbackID: "cb-1", CallbackData: "get_started"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Handle(context.Background(), bot.Event{ChatID: 7, MessageID: first.MessageID, CallbackID: "cb-2", CallbackData: "pricing"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Handle(context.Background(), bot.Event{ChatID: 7, MessageID: first.MessageID, CallbackID: "cb-3", CallbackData: "back"}); err != nil {
		t.Fatal(err)
	}
	h := f.History()
	if len(h) != 4 || !h[1].Edited || !h[2].Edited || !h[3].Edited {
		t.Fatalf("history=%+v", h)
	}
	if len(f.Callbacks()) != 3 {
		t.Fatalf("callbacks=%v", f.Callbacks())
	}
	if h[3].Text != "Welcome to Taipan. What would you like to do?" {
		t.Fatalf("back text=%q", h[3].Text)
	}
}

func TestFakeTelegramDeepLink(t *testing.T) {
	f := &FakeTelegram{}
	if err := (bot.Dispatcher{Messenger: f}).Handle(context.Background(), bot.Event{ChatID: 9, Text: "/start pricing", StartPayload: "pricing"}); err != nil {
		t.Fatal(err)
	}
	h := f.History()
	if len(h) != 1 || h[0].Text != "Here are the available plans. Choose an option to continue." {
		t.Fatalf("history=%+v", h)
	}
}

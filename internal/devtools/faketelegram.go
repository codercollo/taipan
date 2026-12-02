//go:build devtools

package devtools

import (
	"context"
	"net/http/httptest"
	"sync"

	"github.com/codercollo/taipan/internal/transport/bot"
	apphttp "github.com/codercollo/taipan/internal/transport/http"
)

type RecordedMessage struct {
	MessageID      int
	ChatID         int64
	Text           string
	Keyboard       bot.Keyboard
	Edited         bool
	MediaType      string
	FileID         string
	Caption        string
	ProtectContent bool
}

func (f *FakeTelegram) recordMedia(chatID int64, kind, fileID, caption string, keyboard bot.Keyboard, protect bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextMessageID++
	f.Messages = append(f.Messages, RecordedMessage{MessageID: f.nextMessageID, ChatID: chatID, Text: caption, Caption: caption, Keyboard: cloneKeyboard(keyboard), MediaType: kind, FileID: fileID, ProtectContent: protect})
}
func (f *FakeTelegram) SendPhoto(_ context.Context, chatID int64, fileID, caption string, keyboard bot.Keyboard, protect bool) error {
	f.recordMedia(chatID, "photo", fileID, caption, keyboard, protect)
	return nil
}
func (f *FakeTelegram) SendVideo(_ context.Context, chatID int64, fileID, caption string, keyboard bot.Keyboard, protect bool) error {
	f.recordMedia(chatID, "video", fileID, caption, keyboard, protect)
	return nil
}
func (f *FakeTelegram) SendDocument(_ context.Context, chatID int64, fileID, caption string, keyboard bot.Keyboard, protect bool) error {
	f.recordMedia(chatID, "document", fileID, caption, keyboard, protect)
	return nil
}

type FakeTelegram struct {
	mu                sync.Mutex
	Messages          []RecordedMessage
	AnsweredCallbacks []string
	nextMessageID     int
}

func NewFakeTelegram() *FakeTelegram { return &FakeTelegram{} }

// Server exposes the same webhook handler used by the application for local
// scripts that want a real HTTP boundary without Telegram or a tunnel.
func (f *FakeTelegram) Server(secret string) *httptest.Server {
	return httptest.NewServer(apphttp.TelegramWebhookHandler(nil, secret, f))
}

func (f *FakeTelegram) SendMessage(_ context.Context, chatID int64, text string, keyboard bot.Keyboard) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextMessageID++
	f.Messages = append(f.Messages, RecordedMessage{MessageID: f.nextMessageID, ChatID: chatID, Text: text, Keyboard: cloneKeyboard(keyboard)})
	return nil
}

func (f *FakeTelegram) EditMessage(_ context.Context, chatID int64, messageID int, text string, keyboard bot.Keyboard) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Messages = append(f.Messages, RecordedMessage{MessageID: messageID, ChatID: chatID, Text: text, Keyboard: cloneKeyboard(keyboard), Edited: true})
	return nil
}

func (f *FakeTelegram) AnswerCallback(_ context.Context, callbackID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.AnsweredCallbacks = append(f.AnsweredCallbacks, callbackID)
	return nil
}

func (f *FakeTelegram) Send(chatID int64, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.Messages = append(f.Messages, RecordedMessage{
		MessageID: f.nextMessageID + 1,
		ChatID:    chatID,
		Text:      message,
	})
	f.nextMessageID++
}

func (f *FakeTelegram) History() []RecordedMessage {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := append([]RecordedMessage(nil), f.Messages...)
	for i := range out {
		out[i].Keyboard = cloneKeyboard(out[i].Keyboard)
	}
	return out
}

func (f *FakeTelegram) Callbacks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.AnsweredCallbacks...)
}

func cloneKeyboard(k bot.Keyboard) bot.Keyboard {
	out := make(bot.Keyboard, len(k))
	for i := range k {
		out[i] = append([]bot.Button(nil), k[i]...)
	}
	return out
}

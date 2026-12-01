//go:build devtools

package devtools

import "sync"

type RecordedMessage struct {
	ChatID int64
	Text   string
}

type FakeTelegram struct {
	mu       sync.Mutex
	Messages []RecordedMessage
}

func (f *FakeTelegram) Send(chatID int64, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.Messages = append(f.Messages, RecordedMessage{
		ChatID: chatID,
		Text:   message,
	})
}

func (f *FakeTelegram) History() []RecordedMessage {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]RecordedMessage(nil), f.Messages...)
}

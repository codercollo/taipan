package domain

import (
	"context"
	"io"
)

type TelegramFile struct {
	FileID, BotID, Name, ContentType string
	Size                             int64
}

type TelegramFileProvider interface {
	Download(context.Context, TelegramFile) (io.ReadCloser, error)
}

type TelegramBot struct{ ID, TenantID, OwnerID string }
type TelegramBotCredentials struct {
	Bot            TelegramBot
	EncryptedToken []byte
	WebhookSecret  string
}
type TelegramBotRegistry interface {
	Resolve(context.Context, string) (TelegramBot, error)
}
type SecureTelegramBotRegistry interface {
	ResolveCredentials(context.Context, string) (TelegramBotCredentials, error)
}

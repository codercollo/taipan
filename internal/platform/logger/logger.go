package logger

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
)

type contextKey struct{}

// NewFromEnv creates the application logger. LOG_LEVEL accepts debug, info,
// warn, or error. LOG_FORMAT accepts json or text; text is the dev default.
func NewFromEnv(w io.Writer) *slog.Logger {
	level := new(slog.LevelVar)
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LOG_LEVEL"))) {
	case "debug":
		level.Set(slog.LevelDebug)
	case "warn", "warning":
		level.Set(slog.LevelWarn)
	case "error":
		level.Set(slog.LevelError)
	default:
		level.Set(slog.LevelInfo)
	}
	format := strings.ToLower(strings.TrimSpace(os.Getenv("LOG_FORMAT")))
	if format == "" {
		if strings.EqualFold(os.Getenv("APP_ENV"), "prod") || strings.EqualFold(os.Getenv("APP_ENV"), "production") {
			format = "json"
		} else {
			format = "text"
		}
	}
	if w == nil {
		w = os.Stdout
	}
	var handler slog.Handler
	options := &slog.HandlerOptions{Level: level}
	if format == "json" {
		handler = slog.NewJSONHandler(w, options)
	} else {
		handler = slog.NewTextHandler(w, options)
	}
	return slog.New(handler)
}

func With(ctx context.Context, l *slog.Logger) context.Context {
	if l == nil {
		return ctx
	}
	return context.WithValue(ctx, contextKey{}, l)
}

func FromContext(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(contextKey{}).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}

func withAttr(ctx context.Context, key string, value any) context.Context {
	return With(ctx, FromContext(ctx).With(slog.Any(key, value)))
}

func WithRequestID(ctx context.Context, value string) context.Context {
	return withAttr(ctx, "request_id", value)
}
func WithBotID(ctx context.Context, value string) context.Context {
	return withAttr(ctx, "bot_id", value)
}
func WithChatID(ctx context.Context, value int64) context.Context {
	return withAttr(ctx, "chat_id", value)
}
func WithTenantID(ctx context.Context, value string) context.Context {
	return withAttr(ctx, "tenant_id", value)
}
func WithPaymentID(ctx context.Context, value string) context.Context {
	return withAttr(ctx, "payment_id", value)
}

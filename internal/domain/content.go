package domain

// MaxContentUploadBytes follows the Telegram local Bot API 2000 MB limit.
const MaxContentUploadBytes int64 = 2_000_000_000

type ContentStatus string

const (
	ContentUploading ContentStatus = "UPLOADING"
	ContentReady     ContentStatus = "READY"
	ContentFailed    ContentStatus = "FAILED"
)

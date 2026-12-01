//go:build devtools

package devtools

type WebhookSimulator struct {
	Secret string
}

func (w *WebhookSimulator) Replay(payload []byte) []byte {
	return append([]byte(nil), payload...)
}

//go:build devtools

package devtools

type Faults struct {
	PaymentFailure  bool
	WebhookFailure  bool
	StorageFailure  bool
	TelegramFailure bool
	DatabaseFailure bool
	FakeTime        int64
}

func (f *Faults) Reset() {
	*f = Faults{}
}

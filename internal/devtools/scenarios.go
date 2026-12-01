//go:build devtools

package devtools

type Scenario struct {
	Name        string
	Description string
	Steps       []string
}

func DefaultScenarios() []Scenario {
	return []Scenario{
		{
			Name:        "successful-payment",
			Description: "Payment followed by entitlement grant",
			Steps:       []string{"checkout", "settle", "grant-access"},
		},
		{
			Name:        "failed-payment",
			Description: "Failed payment without entitlement",
			Steps:       []string{"checkout", "fail"},
		},
		{
			Name:        "payment-reversal",
			Description: "Storno and access revocation",
			Steps:       []string{"settle", "storno", "revoke-access"},
		},
	}
}

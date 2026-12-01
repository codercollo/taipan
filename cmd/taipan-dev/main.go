//go:build devtools

package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/codercollo/taipan/internal/devtools"
	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/infra/postgres"
	"github.com/codercollo/taipan/internal/service"
)

func main() {
	outcome := flag.String("outcome", "success", "Fake payment outcome: success, failed, pending")
	flag.Parse()

	if flag.NArg() == 0 {
		usage()
		return
	}

	command := flag.Arg(0)

	switch command {
	case "seed":
		db, err := postgres.Open(devDatabaseURL())
		if err != nil {
			log.Fatal(err)
		}
		defer db.Close()
		migrations := os.Getenv("MIGRATIONS_DIR")
		if migrations == "" {
			migrations = "migrations"
		}
		if err = postgres.Migrate(context.Background(), db, migrations); err != nil {
			log.Fatal(err)
		}
		result, err := devtools.Seed(context.Background(), db, devtools.DefaultSeedConfig())
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("seeded tenant=%s viewer=%s\nLEDGER_CLEARING_ACCOUNT_ID=%d\nLEDGER_CREATOR_ACCOUNT_ID=%d\nLEDGER_REVENUE_ACCOUNT_ID=%d\nTAIPAN_FEE_BPS=400\n", result.TenantID, result.ViewerID, result.ClearingAccountID, result.CreatorAccountID, result.RevenueAccountID)
	case "pay":
		if err := runPay(*outcome); err != nil {
			log.Fatal(err)
		}
	case "payout":
		if err := runPayout(*outcome); err != nil {
			log.Fatal(err)
		}
	case "storno":
		if flag.NArg() < 2 {
			log.Fatal("usage: taipan-dev storno <payment-id> [reason]")
		}
		reason := "dev chargeback"
		if flag.NArg() > 2 {
			reason = flag.Arg(2)
		}
		if err := runStorno(flag.Arg(1), reason); err != nil {
			log.Fatal(err)
		}
	case "reset", "replay", "advance", "check":
		fmt.Printf("Taipan dev command: %s\n", command)
		fmt.Println("Development handler scaffold: implementation required.")
	case "help":
		usage()
	default:
		fmt.Printf("Unknown command: %s\n", command)
		usage()
		os.Exit(1)
	}
}

func runStorno(paymentID, reason string) error {
	db, err := postgres.Open(devDatabaseURL())
	if err != nil {
		return err
	}
	defer db.Close()
	migrations := os.Getenv("MIGRATIONS_DIR")
	if migrations == "" {
		migrations = "migrations"
	}
	if err = postgres.Migrate(context.Background(), db, migrations); err != nil {
		return err
	}
	ledger := service.NewLedgerService(postgres.LedgerRepo{DB: db}, time.Now)
	billing := service.NewBillingService(postgres.PaymentRepo{DB: db}, nil, ledger, postgres.OutboxRepo{DB: db}, time.Now, service.SettlementAccounts{}, 0)
	p, err := billing.Storno(context.Background(), paymentID, "storno:"+paymentID, reason)
	if err != nil {
		return err
	}
	fmt.Printf("payment=%s status=%s reason=%s\n", p.ID, p.Status, reason)
	return nil
}

func runPayout(outcome string) error {
	db, err := postgres.Open(devDatabaseURL())
	if err != nil {
		return err
	}
	defer db.Close()
	m := os.Getenv("MIGRATIONS_DIR")
	if m == "" {
		m = "migrations"
	}
	if err = postgres.Migrate(context.Background(), db, m); err != nil {
		return err
	}
	provider := devtools.NewFakeProvider(outcome)
	ledger := service.NewLedgerService(postgres.LedgerRepo{DB: db}, time.Now)
	payouts := service.NewPayoutService(postgres.PayoutRepo{DB: db}, provider, ledger, postgres.OutboxRepo{DB: db}, time.Now, 1002, 1004)
	p, err := payouts.Request(context.Background(), domain.Payout{TenantID: devtools.SeedTenantID, Provider: "fake", AmountMinor: 100, Currency: "KES", DestinationID: "254700000000"})
	if err != nil {
		return err
	}
	p, err = payouts.Confirm(context.Background(), p.ID)
	if err != nil {
		return err
	}
	fmt.Printf("payout=%s status=%s provider_ref=%s\n", p.ID, p.Status, p.ProviderReference)
	return nil
}

func runPay(outcome string) error {
	db, err := postgres.Open(devDatabaseURL())
	if err != nil {
		return err
	}
	defer db.Close()
	migrations := os.Getenv("MIGRATIONS_DIR")
	if migrations == "" {
		migrations = "migrations"
	}
	if err = postgres.Migrate(context.Background(), db, migrations); err != nil {
		return err
	}
	provider := devtools.NewFakeProvider(outcome)
	ledger := service.NewLedgerService(postgres.LedgerRepo{DB: db}, time.Now)
	billing := service.NewBillingService(postgres.PaymentRepo{DB: db}, provider, ledger, postgres.OutboxRepo{DB: db}, time.Now, service.SettlementAccounts{Clearing: 1001, CreatorLiability: 1002, TaipanRevenue: 1003}, 400)
	external := fmt.Sprintf("dev-payment-%d", time.Now().UnixNano())
	payment, err := billing.Collect(context.Background(), domain.Payment{TenantID: devtools.SeedTenantID, ViewerID: devtools.SeedTenantID, Provider: "fake", ExternalReference: external}, domain.CollectRequest{AmountMinor: 1000, Currency: "KES", PhoneNumber: "254700000000", ExternalReference: external, CallbackURL: "http://localhost:8080/webhooks/payhero"})
	if err != nil {
		if outcome == "failed" {
			fmt.Printf("payment=%s status=FAILED provider_error=%v\n", payment.ID, err)
			return nil
		}
		return err
	}
	settled, err := billing.Confirm(context.Background(), domain.PaymentEvent{Provider: "fake", ExternalReference: external})
	if err != nil {
		return err
	}
	fmt.Printf("payment=%s status=%s provider_ref=%s ledger_txn=%s\n", settled.ID, settled.Status, payment.ProviderReference, settled.LedgerTxnID)
	return nil
}

func devDatabaseURL() string {
	if value := os.Getenv("DATABASE_URL"); value != "" {
		return value
	}
	return "postgres://taipan:dev_only_password@localhost:5433/taipan_dev?sslmode=disable"
}

func usage() {
	fmt.Print(`
Taipan Development CLI

Usage:
  taipan-dev <command>

Commands:
  seed       Seed development data
  reset      Reset development database
  pay        Simulate payment
  payout     Simulate creator payout
  replay     Replay webhook
  advance    Advance fake clock
  storno     Simulate transaction reversal
  check      Inspect system integrity
`)
}

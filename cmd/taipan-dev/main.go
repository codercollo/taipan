//go:build devtools

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/codercollo/taipan/internal/devtools"
	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/infra/postgres"
	"github.com/codercollo/taipan/internal/service"
	apphttp "github.com/codercollo/taipan/internal/transport/http"
	"github.com/codercollo/taipan/internal/worker"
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
	case "bot", "fake-user":
		if err := runBot(os.Args[2:]); err != nil {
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
	case "advance":
		if flag.NArg() < 2 {
			log.Fatal("usage: taipan-dev advance <duration>")
		}
		d, err := time.ParseDuration(flag.Arg(1))
		if err != nil {
			log.Fatal(err)
		}
		clock := devtools.NewFakeClock(time.Now().UTC())
		clock.Advance(d)
		fmt.Printf("fake_time=%s advanced=%s\n", clock.Now().Format(time.RFC3339), d)
	case "check":
		if err := runCheck(); err != nil {
			log.Fatal(err)
		}
	case "dump-ledger":
		if err := dumpLedger(); err != nil {
			log.Fatal(err)
		}
	case "reset", "replay":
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

func runCheck() error {
	db, err := postgres.Open(devDatabaseURL())
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := context.Background()
	migrations := os.Getenv("MIGRATIONS_DIR")
	if migrations == "" {
		migrations = "migrations"
	}
	if err = postgres.Migrate(ctx, db, migrations); err != nil {
		return err
	}
	if err = worker.VerifyLedgerCheckpoints(ctx, db); err != nil {
		return err
	}
	var unbalanced int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT txn_id FROM ledger_entries GROUP BY txn_id,currency HAVING COALESCE(SUM(amount_minor) FILTER (WHERE direction='D'),0) <> COALESCE(SUM(amount_minor) FILTER (WHERE direction='C'),0)) q`).Scan(&unbalanced)
	if err != nil {
		return err
	}
	var mismatched int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM account_balances b LEFT JOIN (SELECT account_id,COALESCE(SUM(CASE WHEN direction='D' THEN amount_minor ELSE -amount_minor END),0) balance FROM ledger_entries GROUP BY account_id) e ON e.account_id=b.account_id WHERE b.balance_minor <> COALESCE(e.balance,0)`).Scan(&mismatched)
	if err != nil {
		return err
	}
	if unbalanced != 0 || mismatched != 0 {
		return fmt.Errorf("ledger integrity failed: unbalanced=%d balance_mismatches=%d", unbalanced, mismatched)
	}
	fmt.Printf("ledger integrity ok: unbalanced=%d balance_mismatches=%d\n", unbalanced, mismatched)
	return nil
}

func dumpLedger() error {
	db, err := postgres.Open(devDatabaseURL())
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(context.Background(), `SELECT e.id,e.txn_id::text,e.account_id,e.direction,e.amount_minor,e.currency,e.created_at FROM ledger_entries e ORDER BY e.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	enc := json.NewEncoder(os.Stdout)
	for rows.Next() {
		var id, accountID, amount int64
		var txnID, direction, currency string
		var created time.Time
		if err := rows.Scan(&id, &txnID, &accountID, &direction, &amount, &currency, &created); err != nil {
			return err
		}
		if err := enc.Encode(map[string]any{"id": id, "txn_id": txnID, "account_id": accountID, "direction": direction, "amount_minor": amount, "currency": currency, "created_at": created}); err != nil {
			return err
		}
	}
	return rows.Err()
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
  dump-ledger Export ledger entries as JSON lines
  storno     Simulate transaction reversal
  check      Inspect system integrity
  bot        Run the terminal Telegram bot simulator (use --help for options)
  fake-user  Alias for bot
`)
}

func runBot(args []string) error {
	fs := flag.NewFlagSet("bot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	url := fs.String("url", "", "running webhook URL; empty uses the in-process handler")
	botID := fs.String("bot-id", "dev-bot", "Telegram bot ID")
	chatID := fs.Int64("chat-id", 42, "chat/user ID")
	secret := fs.String("secret", os.Getenv("TELEGRAM_WEBHOOK_SECRET"), "webhook secret")
	script := fs.String("script", "", "semicolon-separated inputs; empty starts the REPL")
	if err := fs.Parse(args); err != nil {
		return err
	}

	fake := &devtools.FakeTelegram{}
	var handler http.Handler
	if *url == "" {
		handler = apphttp.TelegramWebhookHandler(nil, *secret, fake)
	}
	runner := &botSimulator{url: *url, botID: *botID, chatID: *chatID, secret: *secret, fake: fake, handler: handler}
	inputs := []string{}
	if *script != "" {
		inputs = strings.Split(*script, ";")
	}
	if len(inputs) == 0 {
		fmt.Println("Taipan fake Telegram. Type /start, a button number/data, /as creator, /document <file_id>, or quit.")
		s := bufio.NewScanner(os.Stdin)
		for {
			fmt.Print("> ")
			if !s.Scan() {
				break
			}
			line := strings.TrimSpace(s.Text())
			if line == "" {
				continue
			}
			if strings.EqualFold(line, "quit") || strings.EqualFold(line, "exit") {
				break
			}
			if err := runner.Input(line); err != nil {
				fmt.Printf("error: %v\n", err)
			}
		}
		return s.Err()
	}
	for _, input := range inputs {
		if err := runner.Input(strings.TrimSpace(input)); err != nil {
			return err
		}
	}
	return nil
}

type botSimulator struct {
	url, botID, secret string
	chatID             int64
	fake               *devtools.FakeTelegram
	handler            http.Handler
	role               string
	callback           int
}

func (s *botSimulator) Input(input string) error {
	if strings.HasPrefix(strings.ToLower(input), "/as ") {
		s.role = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(input), "/as "))
		fmt.Printf(`{"type":"switch_role","role":%q}`+"\n", s.role)
		return nil
	}
	var payload []byte
	var description string
	if n, err := strconv.Atoi(input); err == nil {
		data, messageID, ok := s.latestButton(n)
		if !ok {
			return fmt.Errorf("button %d is not available", n)
		}
		s.callback++
		payload = callbackUpdate(s.chatID, messageID, fmt.Sprintf("cb-%d", s.callback), data)
		description = "callback_query"
	} else if strings.HasPrefix(strings.ToLower(input), "click ") {
		data := strings.TrimSpace(input[6:])
		messageID, ok := s.latestMessageID()
		if !ok {
			return fmt.Errorf("no bot message to edit")
		}
		s.callback++
		payload = callbackUpdate(s.chatID, messageID, fmt.Sprintf("cb-%d", s.callback), data)
		description = "callback_query"
	} else if strings.HasPrefix(strings.ToLower(input), "/document ") {
		fileID := strings.TrimSpace(input[len("/document "):])
		payload = documentUpdate(s.chatID, fileID)
		description = "document"
	} else if strings.HasPrefix(strings.ToLower(input), "/photo ") {
		fileID := strings.TrimSpace(input[len("/photo "):])
		payload = photoUpdate(s.chatID, fileID)
		description = "photo"
	} else if strings.HasPrefix(input, "{") {
		payload = []byte(input)
		description = "raw_update"
	} else {
		payload = messageUpdate(s.chatID, input)
		description = "message"
	}
	fmt.Printf(`{"request":"%s","role":%q,"payload":%s}`+"\n", description, s.role, payload)
	if s.url != "" {
		req, err := http.NewRequest(http.MethodPost, s.url, strings.NewReader(string(payload)))
		if err != nil {
			return err
		}
		if s.secret != "" {
			req.Header.Set("X-Telegram-Bot-Api-Secret-Token", s.secret)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		fmt.Printf(`{"response_status":%d}`+"\n", resp.StatusCode)
		return nil
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/telegram/"+s.botID, strings.NewReader(string(payload)))
	req.SetPathValue("bot_id", s.botID)
	s.handler.ServeHTTP(w, req)
	fmt.Printf(`{"response_status":%d}`+"\n", w.Code)
	s.printNewMessages()
	return nil
}

func (s *botSimulator) latestMessageID() (int, bool) {
	h := s.fake.History()
	if len(h) == 0 {
		return 0, false
	}
	return h[len(h)-1].MessageID, true
}
func (s *botSimulator) latestButton(n int) (string, int, bool) {
	h := s.fake.History()
	if len(h) == 0 || n < 1 {
		return "", 0, false
	}
	m := h[len(h)-1]
	i := 0
	for _, row := range m.Keyboard {
		for _, b := range row {
			i++
			if i == n {
				return b.Data, m.MessageID, true
			}
		}
	}
	return "", 0, false
}
func (s *botSimulator) printNewMessages() {
	h := s.fake.History()
	if len(h) == 0 {
		return
	}
	m := h[len(h)-1]
	fmt.Printf(`{"reply":"%s","message_id":%d,"edited":%t,"buttons":[`, m.Text, m.MessageID, m.Edited)
	i := 0
	for _, row := range m.Keyboard {
		for _, b := range row {
			i++
			if i > 1 {
				fmt.Print(",")
			}
			fmt.Printf(`{"index":%d,"text":%q,"callback_data":%q}`, i, b.Text, b.Data)
		}
	}
	fmt.Println("]}")
}

func messageUpdate(chat int64, text string) []byte {
	return mustJSON(map[string]any{"message": map[string]any{"message_id": 1, "chat": map[string]any{"id": chat}, "text": text}})
}
func callbackUpdate(chat int64, message int, id, data string) []byte {
	return mustJSON(map[string]any{"callback_query": map[string]any{"id": id, "data": data, "message": map[string]any{"message_id": message, "chat": map[string]any{"id": chat}}}})
}
func documentUpdate(chat int64, file string) []byte {
	return mustJSON(map[string]any{"message": map[string]any{"message_id": 1, "chat": map[string]any{"id": chat}, "document": map[string]any{"file_id": file, "file_name": file, "mime_type": "application/octet-stream"}}})
}
func photoUpdate(chat int64, file string) []byte {
	return mustJSON(map[string]any{"message": map[string]any{"message_id": 1, "chat": map[string]any{"id": chat}, "photo": []any{map[string]any{"file_id": file, "width": 1, "height": 1}}}})
}
func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

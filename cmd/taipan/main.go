package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/infra/media"
	"github.com/codercollo/taipan/internal/infra/payments"
	"github.com/codercollo/taipan/internal/infra/postgres"
	telegraminfra "github.com/codercollo/taipan/internal/infra/telegram"
	"github.com/codercollo/taipan/internal/service"
	apphttp "github.com/codercollo/taipan/internal/transport/http"
	"github.com/codercollo/taipan/internal/worker"
)

func main() {
	role := flag.String("role", "api", "Application role: api or worker")
	flag.Parse()

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	var err error

	switch *role {
	case "api":
		log.Println("Starting Taipan API...")
		err = runAPI(ctx)

	case "worker":
		log.Println("Starting Taipan Worker...")
		err = runWorker(ctx)

	default:
		log.Fatalf("Unknown role %q. Use --role=api or --role=worker", *role)
	}

	if err != nil {
		log.Fatalf("Application stopped: %v", err)
	}

	log.Println("Taipan stopped gracefully.")
}

func runAPI(ctx context.Context) error {
	db, err := postgres.Open(os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	dir := os.Getenv("MIGRATIONS_DIR")
	if dir == "" {
		dir = "migrations"
	}
	if err = postgres.Migrate(ctx, db, dir); err != nil {
		return err
	}
	channel, _ := strconv.Atoi(os.Getenv("PAYHERO_CHANNEL_ID"))
	provider := payments.NewPayHero(os.Getenv("PAYHERO_BASIC_AUTH"), channel, os.Getenv("PAYHERO_API_BASE_URL"))
	ledger := service.NewLedgerService(postgres.LedgerRepo{DB: db}, time.Now)
	accounts := service.SettlementAccounts{Clearing: envInt64("LEDGER_CLEARING_ACCOUNT_ID"), CreatorLiability: envInt64("LEDGER_CREATOR_ACCOUNT_ID"), TaipanRevenue: envInt64("LEDGER_REVENUE_ACCOUNT_ID")}
	fee := envInt64("TAIPAN_FEE_BPS")
	billing := service.NewBillingService(postgres.PaymentRepo{DB: db}, provider, ledger, postgres.OutboxRepo{DB: db}, time.Now, accounts, fee)
	content, err := buildContentService(db)
	if err != nil {
		return err
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	delivery := service.NewContentDeliveryService(postgres.AssetRepo{DB: db}, postgres.AssetRepo{DB: db}, blobSigner(content), time.Now)
	telegramBot := telegraminfra.BotAPI{BaseURL: os.Getenv("TELEGRAM_API_URL"), Token: os.Getenv("TELEGRAM_BOT_TOKEN")}
	if telegramBot.Token != "" && telegramBot.BaseURL != "" {
		if err := telegramBot.SetMyCommands(ctx); err != nil {
			log.Printf("telegram setMyCommands: %v", err)
		}
	}
	telegramIngest := &service.TelegramIngestService{Files: telegramBot, Content: content, Bots: postgres.TelegramBotRepo{DB: db}}
	srv := &http.Server{Addr: addr, Handler: apphttp.NewRouter(billing, content, delivery, telegramIngest, os.Getenv("TELEGRAM_WEBHOOK_SECRET"), telegramBot)}
	go func() {
		if e := srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
			log.Printf("http server: %v", e)
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func blobSigner(content *service.ContentService) domain.BlobSigner {
	return content.Signer()
}

func buildContentService(db *sql.DB) (*service.ContentService, error) {
	store, err := buildBlobStore()
	if err != nil {
		return nil, err
	}
	return service.NewContentService(postgres.AssetRepo{DB: db}, store, time.Now), nil
}

func buildBlobStore() (domain.BlobStore, error) {
	provider := os.Getenv("BLOB_PROVIDER")
	var store domain.BlobStore
	var err error
	if provider == "s3" {
		s3, e := media.NewS3BlobStore(os.Getenv("BLOB_ENDPOINT"), os.Getenv("BLOB_BUCKET"), os.Getenv("BLOB_ACCESS_KEY"), os.Getenv("BLOB_SECRET_KEY"), strings.HasPrefix(os.Getenv("BLOB_ENDPOINT"), "https://"))
		err = e
		if err == nil && os.Getenv("BLOB_PUBLIC_ENDPOINT") != "" {
			err = s3.SetPublicEndpoint(os.Getenv("BLOB_PUBLIC_ENDPOINT"), strings.HasPrefix(os.Getenv("BLOB_PUBLIC_ENDPOINT"), "https://"), os.Getenv("BLOB_ACCESS_KEY"), os.Getenv("BLOB_SECRET_KEY"))
		}
		store = s3
	} else {
		root := os.Getenv("BLOB_ROOT")
		if root == "" {
			root = "var/blobs"
		}
		store = media.NewLocalBlobStore(root, os.Getenv("BLOB_PUBLIC_URL"))
	}
	if err != nil {
		return nil, err
	}
	return store, nil
}

func runWorker(ctx context.Context) error {
	db, err := postgres.Open(os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	dir := os.Getenv("MIGRATIONS_DIR")
	if dir == "" {
		dir = "migrations"
	}
	if err = postgres.Migrate(ctx, db, dir); err != nil {
		return err
	}
	log.Println("Outbox worker started")
	blobs, err := buildBlobStore()
	if err != nil {
		return err
	}
	errCh := make(chan error, 2)
	go func() { errCh <- worker.NewOutboxConsumer(db, time.Now).Run(ctx) }()
	go func() { errCh <- worker.NewAssetProcessor(db, blobs).Run(ctx) }()
	return <-errCh
}

func envInt64(name string) int64 { v, _ := strconv.ParseInt(os.Getenv(name), 10, 64); return v }

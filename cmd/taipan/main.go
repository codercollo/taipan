package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	appconfig "github.com/codercollo/taipan/internal/config"
	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/infra"
	"github.com/codercollo/taipan/internal/infra/media"
	"github.com/codercollo/taipan/internal/infra/payments"
	"github.com/codercollo/taipan/internal/infra/postgres"
	telegraminfra "github.com/codercollo/taipan/internal/infra/telegram"
	"github.com/codercollo/taipan/internal/platform/logger"
	"github.com/codercollo/taipan/internal/service"
	transportbot "github.com/codercollo/taipan/internal/transport/bot"
	apphttp "github.com/codercollo/taipan/internal/transport/http"
	"github.com/codercollo/taipan/internal/worker"
)

func main() {
	appLog := logger.NewFromEnv(nil)
	slog.SetDefault(appLog)
	role := flag.String("role", "api", "Application role: api or worker")
	flag.Parse()
	cfg, err := appconfig.Load("")
	if err != nil {
		appLog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	if err = cfg.ValidateStartup(devtoolsBuild); err != nil {
		appLog.Error("startup safety check failed", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	switch *role {
	case "api":
		appLog.Info("starting Taipan API")
		err = runAPI(ctx, cfg)

	case "worker":
		appLog.Info("starting Taipan worker")
		err = runWorker(ctx, cfg)

	default:
		appLog.Error("unknown application role", "role", *role)
		os.Exit(2)
	}

	if err != nil {
		appLog.Error("application stopped", "error", err)
		os.Exit(1)
	}

	appLog.Info("Taipan stopped gracefully")
}

func runAPI(ctx context.Context, cfg appconfig.Config) error {
	db, err := postgres.Open(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = postgres.Migrate(ctx, db, cfg.MigrationsDir); err != nil {
		return err
	}
	payhero := payments.NewPayHero(cfg.PayHeroBasicAuth, cfg.PayHeroChannelID, cfg.PayHeroAPIBaseURL)
	nowpayments := payments.NewNOWPayments(cfg.NOWPaymentsAPIKey, cfg.NOWPaymentsIPNSecret, cfg.NOWPaymentsAPIBaseURL)
	provider := payments.NewRegistry(payhero, nowpayments)
	ledger := service.NewLedgerService(postgres.LedgerRepo{DB: db}, time.Now)
	accounts := service.SettlementAccounts{Clearing: cfg.LedgerClearingAccountID, CreatorLiability: cfg.LedgerCreatorAccountID, TaipanRevenue: cfg.LedgerRevenueAccountID}
	fee := cfg.TaipanFeeBPS
	pricingRepo := postgres.PricingRepo{DB: db}
	billing := service.NewBillingService(postgres.PaymentRepo{DB: db}, provider, ledger, postgres.OutboxRepo{DB: db}, time.Now, accounts, fee).WithPricingRepository(pricingRepo)
	content, err := buildContentService(db, cfg)
	if err != nil {
		return err
	}
	addr := cfg.HTTPAddr
	access := service.NewAccessService(postgres.EntitlementRepo{DB: db}, time.Now)
	delivery := service.NewContentDeliveryService(postgres.AssetRepo{DB: db}, access, blobSigner(content), time.Now).WithDeliveryRecorder(pricingRepo)
	tenantService := service.NewTenantService(postgres.PlanRepo{DB: db}, ledger, time.Now, accounts).WithTenantRepository(postgres.TenantRepo{DB: db})
	telegramBot := telegraminfra.BotAPI{BaseURL: cfg.TelegramAPIURL, Token: cfg.TelegramBotToken}
	key := []byte(cfg.EncryptionKey)
	if len(key) > 0 {
		if err = infra.ValidateEncryptionKey(key); err != nil {
			return err
		}
	}
	var messenger transportbot.Messenger = telegramBot
	var files domain.TelegramFileProvider = telegramBot
	if len(key) > 0 {
		registry := telegraminfra.Registry{Repo: postgres.TelegramBotRepo{DB: db}, Key: key, BaseURL: cfg.TelegramAPIURL}
		messenger, files = registry, registry
	}
	if telegramBot.Token != "" && telegramBot.BaseURL != "" {
		if err := telegramBot.SetMyCommands(ctx); err != nil {
			slog.Default().Error("telegram setMyCommands failed", "error", err)
		}
	}
	masterUsername := cfg.TelegramMasterBotUsername
	if masterUsername == "" && telegramBot.Token != "" && telegramBot.BaseURL != "" {
		if me, err := telegramBot.GetMe(ctx); err == nil {
			masterUsername = me.Username
		}
	}
	telegramIngest := &service.TelegramIngestService{Files: files, Content: content, Bots: postgres.TelegramBotRepo{DB: db}}
	dispatcher := transportbot.Dispatcher{Tenant: tenantService, Content: content, Delivery: delivery, Billing: billing, Access: access, MasterBotID: cfg.TelegramMasterBotID, MasterBotUsername: masterUsername, Sessions: postgres.BotSessionRepo{DB: db}}
	srv := &http.Server{Addr: addr, Handler: apphttp.NewRouter(billing, content, delivery, telegramIngest, cfg.TelegramWebhookSecret, messenger, nowpayments, dispatcher)}
	go func() {
		if e := srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
			slog.Default().Error("http server failed", "error", e)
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

func buildContentService(db *sql.DB, cfg appconfig.Config) (*service.ContentService, error) {
	store, err := buildBlobStore(cfg)
	if err != nil {
		return nil, err
	}
	return service.NewContentService(postgres.AssetRepo{DB: db}, store, time.Now), nil
}

func buildBlobStore(cfg appconfig.Config) (domain.BlobStore, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.BlobProvider)) {
	case "", "local":
		root := cfg.BlobRoot
		if root == "" {
			root = "var/blobs"
		}
		return media.NewLocalBlobStore(root, ""), nil
	case "s3":
		return buildS3BlobStore(cfg.BlobEndpoint, cfg.BlobPublicEndpoint, cfg.BlobBucket, cfg.BlobAccessKey, cfg.BlobSecretKey)
	case "gcp", "gcs":
		if cfg.BlobGCPCredentialsJSON != "" || cfg.BlobGCPCredentialsFile != "" {
			gcs, err := media.NewGCSBlobStore(cfg.BlobEndpoint, cfg.BlobBucket, cfg.BlobGCPCredentialsJSON, cfg.BlobGCPCredentialsFile)
			if err != nil {
				return nil, err
			}
			gcs.SetPublicEndpoint(cfg.BlobPublicEndpoint)
			return gcs, nil
		}
		endpoint := cfg.BlobEndpoint
		if endpoint == "" {
			endpoint = "https://storage.googleapis.com"
		}
		return buildS3BlobStore(endpoint, cfg.BlobPublicEndpoint, cfg.BlobBucket, cfg.BlobAccessKey, cfg.BlobSecretKey)
	case "azure":
		account := firstNonEmpty(cfg.BlobAzureAccount, cfg.BlobAccessKey)
		key := firstNonEmpty(cfg.BlobAzureKey, cfg.BlobSecretKey)
		container := firstNonEmpty(cfg.BlobAzureContainer, cfg.BlobBucket)
		azure, err := media.NewAzureBlobStore(cfg.BlobEndpoint, container, account, key)
		if err != nil {
			return nil, err
		}
		azure.SetPublicEndpoint(cfg.BlobPublicEndpoint)
		return azure, nil
	default:
		return nil, fmt.Errorf("unsupported blob provider %q", cfg.BlobProvider)
	}
}

func buildS3BlobStore(endpoint, publicEndpoint, bucket, accessKey, secretKey string) (domain.BlobStore, error) {
	s3, err := media.NewS3BlobStore(endpoint, bucket, accessKey, secretKey, strings.HasPrefix(endpoint, "https://"))
	if err != nil {
		return nil, err
	}
	if publicEndpoint != "" {
		if err := s3.SetPublicEndpoint(publicEndpoint, strings.HasPrefix(publicEndpoint, "https://"), accessKey, secretKey); err != nil {
			return nil, err
		}
	}
	return s3, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func runWorker(ctx context.Context, cfg appconfig.Config) error {
	db, err := postgres.Open(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = postgres.Migrate(ctx, db, cfg.MigrationsDir); err != nil {
		return err
	}
	slog.Default().Info("outbox worker started")
	blobs, err := buildBlobStore(cfg)
	if err != nil {
		return err
	}
	payhero := payments.NewPayHero(cfg.PayHeroBasicAuth, cfg.PayHeroChannelID, cfg.PayHeroAPIBaseURL)
	nowpayments := payments.NewNOWPayments(cfg.NOWPaymentsAPIKey, cfg.NOWPaymentsIPNSecret, cfg.NOWPaymentsAPIBaseURL)
	providers := payments.NewRegistry(payhero, nowpayments)
	jobs := &worker.Jobs{DB: db, Clock: nil, Providers: providers, Blobs: blobs, Ledger: service.NewLedgerService(postgres.LedgerRepo{DB: db}, time.Now)}
	scheduler := worker.NewScheduler(nil, []worker.Job{{Name: "reconciliation", Interval: cfg.SchedulerInterval, Run: jobs.Reconcile}, {Name: "renewal_reminders", Interval: cfg.SchedulerInterval, Run: jobs.RenewalReminders}, {Name: "referral_credits", Interval: cfg.SchedulerInterval, Run: jobs.ReferralCredits}, {Name: "archive_purge", Interval: 24 * time.Hour, Run: jobs.PurgeLapsedArchives}, {Name: "ledger_checkpoint", Interval: 24 * time.Hour, Run: jobs.LedgerCheckpoint}})
	errCh := make(chan error, 3)
	consumer := worker.NewOutboxConsumer(db, time.Now)
	if cfg.EncryptionKey != "" {
		if keyErr := infra.ValidateEncryptionKey([]byte(cfg.EncryptionKey)); keyErr != nil {
			return keyErr
		}
		registry := telegraminfra.Registry{Repo: postgres.TelegramBotRepo{DB: db}, Key: []byte(cfg.EncryptionKey), BaseURL: cfg.TelegramAPIURL}
		consumer.WithTelegramResolver(registry.ResolveMessenger)
	}
	go func() { errCh <- consumer.Run(ctx) }()
	go func() { errCh <- worker.NewAssetProcessor(db, blobs).Run(ctx) }()
	go func() { errCh <- scheduler.Run(ctx) }()
	return <-errCh
}

func envInt64(name string) int64 { v, _ := strconv.ParseInt(os.Getenv(name), 10, 64); return v }

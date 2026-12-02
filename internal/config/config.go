package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config is the application composition configuration. It is intentionally a
// plain value so commands and tests can inject it without reading process env.
type Config struct {
	AppEnv, Role, HTTPAddr, DatabaseURL, MigrationsDir                                                      string
	DevtoolsEnabled                                                                                         bool
	BlobProvider, BlobRoot, BlobEndpoint, BlobPublicEndpoint, BlobBucket                                    string
	BlobAccessKey, BlobSecretKey                                                                            string
	BlobGCPCredentialsFile, BlobGCPCredentialsJSON                                                          string
	BlobAzureAccount, BlobAzureContainer, BlobAzureKey                                                      string
	TelegramBotToken, TelegramAPIURL, TelegramWebhookSecret, TelegramMasterBotID, TelegramMasterBotUsername string
	PayHeroBasicAuth, PayHeroAPIBaseURL                                                                     string
	PayHeroChannelID                                                                                        int
	NOWPaymentsAPIKey, NOWPaymentsAPIBaseURL, NOWPaymentsIPNSecret                                          string
	EncryptionKey                                                                                           string
	LedgerClearingAccountID, LedgerCreatorAccountID, LedgerRevenueAccountID                                 int64
	TaipanFeeBPS                                                                                            int64
	WorkerPollInterval, SchedulerInterval                                                                   time.Duration
}

func Load(configFile string) (Config, error) {
	v := viper.New()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	v.SetDefault("APP_ENV", "dev")
	v.SetDefault("APP_ROLE", "api")
	v.SetDefault("HTTP_ADDR", ":8080")
	v.SetDefault("MIGRATIONS_DIR", "migrations")
	v.SetDefault("TELEGRAM_API_URL", "https://api.telegram.org")
	v.SetDefault("NOWPAYMENTS_API_BASE_URL", "https://api.nowpayments.io")
	v.SetDefault("WORKER_POLL_INTERVAL", "500ms")
	v.SetDefault("SCHEDULER_INTERVAL", "1m")
	if configFile != "" {
		v.SetConfigFile(configFile)
		if err := v.ReadInConfig(); err != nil {
			return Config{}, fmt.Errorf("read config: %w", err)
		}
	}
	parseDuration := func(key string) (time.Duration, error) {
		d, err := time.ParseDuration(v.GetString(key))
		if err != nil {
			return 0, fmt.Errorf("%s: %w", key, err)
		}
		return d, nil
	}
	poll, err := parseDuration("WORKER_POLL_INTERVAL")
	if err != nil {
		return Config{}, err
	}
	schedule, err := parseDuration("SCHEDULER_INTERVAL")
	if err != nil {
		return Config{}, err
	}
	gcpCredFile := v.GetString("BLOB_GCP_CREDENTIALS_FILE")
	if gcpCredFile == "" {
		gcpCredFile = v.GetString("GOOGLE_APPLICATION_CREDENTIALS")
	}
	return Config{
		AppEnv: v.GetString("APP_ENV"), Role: v.GetString("APP_ROLE"), HTTPAddr: v.GetString("HTTP_ADDR"), DatabaseURL: v.GetString("DATABASE_URL"), MigrationsDir: v.GetString("MIGRATIONS_DIR"),
		DevtoolsEnabled: v.GetBool("DEVTOOLS_ENABLED"),
		BlobProvider:    v.GetString("BLOB_PROVIDER"), BlobRoot: v.GetString("BLOB_ROOT"), BlobEndpoint: v.GetString("BLOB_ENDPOINT"), BlobPublicEndpoint: v.GetString("BLOB_PUBLIC_ENDPOINT"), BlobBucket: v.GetString("BLOB_BUCKET"), BlobAccessKey: v.GetString("BLOB_ACCESS_KEY"), BlobSecretKey: v.GetString("BLOB_SECRET_KEY"),
		BlobGCPCredentialsFile: gcpCredFile, BlobGCPCredentialsJSON: v.GetString("BLOB_GCP_CREDENTIALS_JSON"),
		BlobAzureAccount: v.GetString("BLOB_AZURE_ACCOUNT"), BlobAzureContainer: v.GetString("BLOB_AZURE_CONTAINER"), BlobAzureKey: v.GetString("BLOB_AZURE_KEY"),
		TelegramBotToken: v.GetString("TELEGRAM_BOT_TOKEN"), TelegramAPIURL: v.GetString("TELEGRAM_API_URL"), TelegramWebhookSecret: v.GetString("TELEGRAM_WEBHOOK_SECRET"), TelegramMasterBotID: v.GetString("TELEGRAM_MASTER_BOT_ID"), TelegramMasterBotUsername: v.GetString("TELEGRAM_MASTER_BOT_USERNAME"),
		PayHeroBasicAuth: v.GetString("PAYHERO_BASIC_AUTH"), PayHeroAPIBaseURL: v.GetString("PAYHERO_API_BASE_URL"), PayHeroChannelID: v.GetInt("PAYHERO_CHANNEL_ID"),
		NOWPaymentsAPIKey: v.GetString("NOWPAYMENTS_API_KEY"), NOWPaymentsAPIBaseURL: v.GetString("NOWPAYMENTS_API_BASE_URL"), NOWPaymentsIPNSecret: v.GetString("NOWPAYMENTS_IPN_SECRET"), EncryptionKey: v.GetString("ENCRYPTION_KEY"),
		LedgerClearingAccountID: v.GetInt64("LEDGER_CLEARING_ACCOUNT_ID"), LedgerCreatorAccountID: v.GetInt64("LEDGER_CREATOR_ACCOUNT_ID"), LedgerRevenueAccountID: v.GetInt64("LEDGER_REVENUE_ACCOUNT_ID"), TaipanFeeBPS: v.GetInt64("TAIPAN_FEE_BPS"), WorkerPollInterval: poll, SchedulerInterval: schedule,
	}, nil
}

func (c Config) Production() bool {
	return strings.EqualFold(c.AppEnv, "prod") || strings.EqualFold(c.AppEnv, "production")
}

func (c Config) ValidateStartup(devtoolsBuild bool) error {
	if c.Production() && (c.DevtoolsEnabled || devtoolsBuild) {
		return fmt.Errorf("refusing production startup with devtools enabled")
	}
	return nil
}

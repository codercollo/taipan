package config

import "testing"

func TestLoadReadsEnvironmentAndDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("NOWPAYMENTS_API_KEY", "key")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL != "postgres://example" || cfg.NOWPaymentsAPIKey != "key" || cfg.MigrationsDir != "migrations" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestProductionRejectsDevtools(t *testing.T) {
	cfg := Config{AppEnv: "production"}
	if err := cfg.ValidateStartup(true); err == nil {
		t.Fatal("expected production devtools build rejection")
	}
	cfg = Config{AppEnv: "prod", DevtoolsEnabled: true}
	if err := cfg.ValidateStartup(false); err == nil {
		t.Fatal("expected DEVTOOLS_ENABLED rejection")
	}
	if err := (Config{AppEnv: "dev"}).ValidateStartup(true); err != nil {
		t.Fatal(err)
	}
}

func TestLoadCloudBlobStorageConfig(t *testing.T) {
	t.Setenv("BLOB_PROVIDER", "azure")
	t.Setenv("BLOB_AZURE_ACCOUNT", "taipanacct")
	t.Setenv("BLOB_AZURE_CONTAINER", "media")
	t.Setenv("BLOB_AZURE_KEY", "c2VjcmV0")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/tmp/gcp.json")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BlobProvider != "azure" || cfg.BlobAzureAccount != "taipanacct" || cfg.BlobAzureContainer != "media" || cfg.BlobAzureKey != "c2VjcmV0" {
		t.Fatalf("unexpected azure config: %+v", cfg)
	}
	if cfg.BlobGCPCredentialsFile != "/tmp/gcp.json" {
		t.Fatalf("unexpected gcp credentials file: %q", cfg.BlobGCPCredentialsFile)
	}
}

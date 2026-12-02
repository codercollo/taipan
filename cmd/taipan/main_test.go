package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"testing"

	appconfig "github.com/codercollo/taipan/internal/config"
	"github.com/codercollo/taipan/internal/infra/media"
)

func TestBuildBlobStoreSupportsLocalS3GCPAndAzure(t *testing.T) {
	local, err := buildBlobStore(appconfig.Config{BlobProvider: "local", BlobRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := local.(*media.LocalBlobStore); !ok {
		t.Fatalf("expected LocalBlobStore, got %T", local)
	}

	s3Store, err := buildBlobStore(appconfig.Config{BlobProvider: "s3", BlobEndpoint: "http://localhost:9000", BlobBucket: "b", BlobAccessKey: "k", BlobSecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s3Store.(*media.S3BlobStore); !ok {
		t.Fatalf("expected S3BlobStore, got %T", s3Store)
	}

	gcpHMAC, err := buildBlobStore(appconfig.Config{BlobProvider: "gcp", BlobBucket: "gcs-b", BlobAccessKey: "hmac-k", BlobSecretKey: "hmac-s"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := gcpHMAC.(*media.S3BlobStore); !ok {
		t.Fatalf("expected S3BlobStore for gcp HMAC mode, got %T", gcpHMAC)
	}

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	credsJSON, _ := json.Marshal(map[string]string{
		"client_email": "bot@proj.iam.gserviceaccount.com",
		"private_key":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	gcsStore, err := buildBlobStore(appconfig.Config{BlobProvider: "gcs", BlobBucket: "gcs-b", BlobGCPCredentialsJSON: string(credsJSON)})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := gcsStore.(*media.GCSBlobStore); !ok {
		t.Fatalf("expected GCSBlobStore, got %T", gcsStore)
	}

	azureStore, err := buildBlobStore(appconfig.Config{
		BlobProvider:       "azure",
		BlobAzureAccount:   "acct",
		BlobAzureContainer: "media",
		BlobAzureKey:       base64.StdEncoding.EncodeToString([]byte("secret-key")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := azureStore.(*media.AzureBlobStore); !ok {
		t.Fatalf("expected AzureBlobStore, got %T", azureStore)
	}

	if _, err := buildBlobStore(appconfig.Config{BlobProvider: "unknown"}); err == nil {
		t.Fatal("expected unsupported blob provider error")
	}
}

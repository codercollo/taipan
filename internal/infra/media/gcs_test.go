package media

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testGCPCredentialsJSON(t *testing.T, tokenURL string) string {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	raw, err := json.Marshal(map[string]string{
		"client_email": "taipan-bot@test-project.iam.gserviceaccount.com",
		"private_key":  pemKey,
		"token_uri":    tokenURL,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestGCSBlobStorePutGetDeleteAndSignedURL(t *testing.T) {
	var mu sync.Mutex
	objects := make(map[string][]byte)
	tokenCalls := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/token" && r.Method == http.MethodPost:
			tokenCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-123", "expires_in": 3600})
		case r.URL.Path == "/upload/storage/v1/b/taipan-bucket/o" && r.Method == http.MethodPost:
			if r.Header.Get("Authorization") != "Bearer tok-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			name := r.URL.Query().Get("name")
			data, _ := io.ReadAll(r.Body)
			objects[name] = data
			_ = json.NewEncoder(w).Encode(map[string]string{"size": "9", "etag": "gcs-etag"})
		case strings.HasPrefix(r.URL.Path, "/storage/v1/b/taipan-bucket/o/") && r.Method == http.MethodGet:
			if r.Header.Get("Authorization") != "Bearer tok-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			name, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/storage/v1/b/taipan-bucket/o/"))
			data, ok := objects[name]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case strings.HasPrefix(r.URL.Path, "/storage/v1/b/taipan-bucket/o/") && r.Method == http.MethodDelete:
			name, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/storage/v1/b/taipan-bucket/o/"))
			delete(objects, name)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	credFile := filepath.Join(t.TempDir(), "gcp.json")
	if err := os.WriteFile(credFile, []byte(testGCPCredentialsJSON(t, srv.URL+"/token")), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := NewGCSBlobStore(srv.URL, "taipan-bucket", "", credFile)
	if err != nil {
		t.Fatal(err)
	}
	store.clock = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) }

	obj, err := store.Put(context.Background(), "tenant1/assets/pic.jpg", "image/jpeg", strings.NewReader("hello gcs"))
	if err != nil {
		t.Fatal(err)
	}
	if obj.Size != 9 || obj.ETag != "gcs-etag" {
		t.Fatalf("unexpected put object: %+v", obj)
	}

	rc, err := store.Get(context.Background(), "tenant1/assets/pic.jpg")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "hello gcs" {
		t.Fatalf("got %q", got)
	}

	if err := store.Delete(context.Background(), "tenant1/assets/pic.jpg"); err != nil {
		t.Fatal(err)
	}
	if tokenCalls != 1 {
		t.Fatalf("expected cached token reuse (1 call), got %d", tokenCalls)
	}

	store.SetPublicEndpoint("https://storage.googleapis.com")
	signed, err := store.SignedURL(context.Background(), "tenant1/assets/pic.jpg", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Get("X-Goog-Algorithm") != "GOOG4-RSA-SHA256" || u.Query().Get("X-Goog-Signature") == "" {
		t.Fatalf("unexpected gcs signed url: %s", signed)
	}
}

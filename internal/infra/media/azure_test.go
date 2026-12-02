package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAzureBlobStorePutGetDeleteAndSignedURL(t *testing.T) {
	var mu sync.Mutex
	blocks := make(map[string][]byte)
	blobs := make(map[string][]byte)
	var gotBlockListContentType string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "SharedKey taipanacct:") {
			t.Fatalf("missing SharedKey auth header: %q", r.Header.Get("Authorization"))
		}
		key := strings.TrimPrefix(r.URL.Path, "/media/")
		comp := r.URL.Query().Get("comp")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPut && comp == "block":
			data, _ := io.ReadAll(r.Body)
			blocks[r.URL.Query().Get("blockid")] = data
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPut && comp == "blocklist":
			gotBlockListContentType = r.Header.Get("x-ms-blob-content-type")
			body, _ := io.ReadAll(r.Body)
			// Reassemble uploaded blocks in order.
			var combined bytes.Buffer
			for _, id := range extractLatestBlockIDs(string(body)) {
				combined.Write(blocks[id])
			}
			blobs[key] = combined.Bytes()
			w.Header().Set("ETag", `"azure-etag-1"`)
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			blobs[key] = data
			w.Header().Set("ETag", `"azure-empty"`)
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodGet:
			data, ok := blobs[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case r.Method == http.MethodDelete:
			delete(blobs, key)
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	accountKey := base64.StdEncoding.EncodeToString([]byte("super-secret-azure-key-bytes"))
	store, err := NewAzureBlobStore(srv.URL, "media", "taipanacct", accountKey)
	if err != nil {
		t.Fatal(err)
	}
	store.clock = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) }

	obj, err := store.Put(context.Background(), "tenant1/assets/video.mp4", "video/mp4", strings.NewReader("hello azure"))
	if err != nil {
		t.Fatal(err)
	}
	if obj.Size != 11 || obj.ETag != "azure-etag-1" || gotBlockListContentType != "video/mp4" {
		t.Fatalf("unexpected put result: %+v ct=%q", obj, gotBlockListContentType)
	}

	rc, err := store.Get(context.Background(), "tenant1/assets/video.mp4")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "hello azure" {
		t.Fatalf("got %q", got)
	}

	store.SetPublicEndpoint("https://cdn.example.com")
	signed, err := store.SignedURL(context.Background(), "tenant1/assets/video.mp4", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "cdn.example.com" || u.Query().Get("sp") != "r" || u.Query().Get("sr") != "b" || u.Query().Get("sig") == "" {
		t.Fatalf("unexpected signed url: %s", signed)
	}

	if err := store.Delete(context.Background(), "tenant1/assets/video.mp4"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(context.Background(), "tenant1/assets/video.mp4"); err == nil {
		t.Fatal("expected error after delete")
	}
}

func extractLatestBlockIDs(xmlBody string) []string {
	var ids []string
	for {
		start := strings.Index(xmlBody, "<Latest>")
		if start < 0 {
			break
		}
		xmlBody = xmlBody[start+len("<Latest>"):]
		end := strings.Index(xmlBody, "</Latest>")
		if end < 0 {
			break
		}
		ids = append(ids, xmlBody[:end])
		xmlBody = xmlBody[end+len("</Latest>"):]
	}
	return ids
}

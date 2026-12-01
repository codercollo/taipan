package media

import (
	"context"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type LocalBlobStore struct{ Root, BaseURL string }

func NewLocalBlobStore(root, baseURL string) *LocalBlobStore {
	return &LocalBlobStore{Root: root, BaseURL: strings.TrimRight(baseURL, "/")}
}
func (s *LocalBlobStore) path(key string) string {
	clean := filepath.Clean(key)
	if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return ""
	}
	return filepath.Join(s.Root, clean)
}
func (s *LocalBlobStore) Put(_ context.Context, key, contentType string, r io.Reader) (domain.BlobObject, error) {
	p := s.path(key)
	if p == "" {
		return domain.BlobObject{}, fmt.Errorf("invalid blob key")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return domain.BlobObject{}, err
	}
	f, err := os.Create(p)
	if err != nil {
		return domain.BlobObject{}, err
	}
	n, copyErr := io.Copy(f, r)
	closeErr := f.Close()
	if copyErr != nil {
		return domain.BlobObject{}, copyErr
	}
	if closeErr != nil {
		return domain.BlobObject{}, closeErr
	}
	return domain.BlobObject{Key: key, ContentType: contentType, Size: n}, nil
}
func (s *LocalBlobStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	p := s.path(key)
	if p == "" {
		return nil, fmt.Errorf("invalid blob key")
	}
	return os.Open(p)
}
func (s *LocalBlobStore) Delete(_ context.Context, key string) error {
	p := s.path(key)
	if p == "" {
		return fmt.Errorf("invalid blob key")
	}
	return os.Remove(p)
}
func (s *LocalBlobStore) PublicURL(key string) string {
	return strings.TrimRight(s.BaseURL, "/") + "/" + key
}

func (s *LocalBlobStore) SignedURL(_ context.Context, key string, _ time.Duration) (string, error) {
	return s.PublicURL(key), nil
}

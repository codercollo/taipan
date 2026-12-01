package service

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

type telegramAssetRepo struct {
	asset         domain.Asset
	fileID, botID string
}

func (r *telegramAssetRepo) Create(_ context.Context, a domain.Asset) (domain.Asset, error) {
	a.ID = "asset-1"
	r.asset = a
	return a, nil
}
func (r *telegramAssetRepo) SetReady(context.Context, string, string) (domain.Asset, error) {
	return r.asset, nil
}
func (r *telegramAssetRepo) SetTelegramReference(_ context.Context, _, fileID, botID string) error {
	r.fileID, r.botID = fileID, botID
	return nil
}

type telegramBlob struct{ data string }

func (b *telegramBlob) Put(_ context.Context, key, contentType string, r io.Reader) (domain.BlobObject, error) {
	data, _ := io.ReadAll(r)
	b.data = string(data)
	return domain.BlobObject{Key: key, ContentType: contentType, Size: int64(len(data))}, nil
}
func (b *telegramBlob) Get(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(b.data)), nil
}
func (b *telegramBlob) Delete(context.Context, string) error { return nil }
func (b *telegramBlob) PublicURL(key string) string          { return key }

type fakeTelegramFiles struct{ got domain.TelegramFile }

func (f *fakeTelegramFiles) Download(_ context.Context, file domain.TelegramFile) (io.ReadCloser, error) {
	f.got = file
	return io.NopCloser(strings.NewReader("telegram media")), nil
}

func TestTelegramIngestArchivesAndStoresReference(t *testing.T) {
	repo, blob, files := &telegramAssetRepo{}, &telegramBlob{}, &fakeTelegramFiles{}
	content := NewContentService(repo, blob, time.Now)
	s := &TelegramIngestService{Files: files, Content: content}
	a, err := s.Ingest(context.Background(), "tenant-1", "owner-1", domain.TelegramFile{FileID: "file-1", BotID: "bot-1", Name: "photo.jpg", ContentType: "image/jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "asset-1" || repo.fileID != "file-1" || repo.botID != "bot-1" {
		t.Fatalf("reference not persisted: %+v %s %s", a, repo.fileID, repo.botID)
	}
	if files.got.FileID != "file-1" || blob.data != "telegram media" {
		t.Fatalf("media not archived")
	}
}

func TestTelegramIngestRequiresBotAndFileIDs(t *testing.T) {
	s := &TelegramIngestService{Files: &fakeTelegramFiles{}, Content: NewContentService(&telegramAssetRepo{}, &telegramBlob{}, time.Now)}
	if _, err := s.Ingest(context.Background(), "tenant", "owner", domain.TelegramFile{}); err == nil {
		t.Fatal("expected missing Telegram identity error")
	}
}

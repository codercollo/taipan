package service

import (
	"context"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
)

type TelegramIngestService struct {
	Files   domain.TelegramFileProvider
	Content *ContentService
	Bots    domain.TelegramBotRegistry
}

func (s *TelegramIngestService) IngestBotUpdate(ctx context.Context, botID string, file domain.TelegramFile) (domain.Asset, error) {
	b, err := s.Bots.Resolve(ctx, botID)
	if err != nil {
		return domain.Asset{}, err
	}
	file.BotID = botID
	return s.Ingest(ctx, b.TenantID, b.OwnerID, file)
}

func (s *TelegramIngestService) Ingest(ctx context.Context, tenantID, ownerID string, file domain.TelegramFile) (domain.Asset, error) {
	if file.FileID == "" || file.BotID == "" {
		return domain.Asset{}, fmt.Errorf("telegram file id and bot id are required")
	}
	r, err := s.Files.Download(ctx, file)
	if err != nil {
		return domain.Asset{}, err
	}
	defer r.Close()
	a, err := s.Content.Upload(ctx, tenantID, ownerID, file.Name, file.ContentType, r)
	if err != nil {
		return domain.Asset{}, err
	}
	if err = s.Content.SetTelegramReference(ctx, a.ID, file.FileID, file.BotID); err != nil {
		return domain.Asset{}, err
	}
	a.TelegramFileID, a.TelegramBotID = file.FileID, file.BotID
	return a, nil
}

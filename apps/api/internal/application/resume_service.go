package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type ResumeService struct {
	store  domain.Store
	parser domain.DocParser
	cfg    Config
}

func NewResumeService(store domain.Store, parser domain.DocParser, cfg Config) *ResumeService {
	return &ResumeService{
		store:  store,
		parser: parser,
		cfg:    cfg,
	}
}

func (s *ResumeService) Upload(ctx context.Context, userID, filename string, data []byte) (domain.Resume, error) {
	if int64(len(data)) == 0 || int64(len(data)) > s.cfg.MaxResumeBytes {
		return domain.Resume{}, fmt.Errorf("%w: file must be 1 byte to 5 MB", domain.ErrValidation)
	}
	extracted, err := s.parser.ParseResume(ctx, filepath.Base(filename), data)
	if err != nil {
		return domain.Resume{}, err
	}
	trimmed := strings.TrimSpace(extracted)
	if len(trimmed) < 20 {
		return domain.Resume{}, fmt.Errorf("%w: could not extract enough text from resume", domain.ErrValidation)
	}

	sum := sha256.Sum256([]byte(trimmed))
	now := time.Now().UTC()
	title := strings.TrimSpace(filepath.Base(filename))
	if title == "" || title == "." {
		title = "resume"
	}

	return s.store.CreateResume(ctx, domain.Resume{
		ID:            uuid.NewString(),
		UserID:        userID,
		Title:         title,
		ExtractedText: trimmed,
		ContentSHA256: hex.EncodeToString(sum[:]),
		CreatedAt:     now,
		ExpiresAt:     now.Add(s.cfg.ResumeRetention),
	})
}

func (s *ResumeService) Get(ctx context.Context, resumeID, userID string) (domain.Resume, error) {
	return s.store.GetResumeByID(ctx, resumeID, userID)
}

func (s *ResumeService) List(ctx context.Context, userID string) ([]domain.Resume, error) {
	return s.store.ListResumesByUser(ctx, userID)
}

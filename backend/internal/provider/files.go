package provider

import (
	"context"
	"errors"

	"github.com/axisvela/kelivela/backend/internal/model"
)

var (
	ErrNotFound     = errors.New("provider: not found")
	ErrConflict     = errors.New("provider: conflict")
	ErrNotSupported = errors.New("provider: not supported")
)

type WriteFileRequest struct {
	ProviderID      string
	Path            string
	Data            []byte
	ExpectedVersion string
}

type Files interface {
	ReadFile(ctx context.Context, providerID, path string) (model.FileData, error)
	WriteFile(ctx context.Context, req WriteFileRequest) (model.FileEntry, error)
	ListFiles(ctx context.Context, providerID, path string) ([]model.FileEntry, error)
	DeleteFile(ctx context.Context, providerID, path string, recursive bool) (bool, error)
}

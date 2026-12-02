package core

import (
	"context"
	"encoding/base64"
	"errors"
	"path"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

const maxListEntries = 1000

func (s *Service) ReadFile(ctx context.Context, p model.Principal, sandboxID, target string) (model.FileContent, error) {
	if err := validateFilePath(target); err != nil {
		return model.FileContent{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, files, err := s.fileSandboxLocked(ctx, p, sandboxID, "files.read")
	if err != nil {
		return model.FileContent{}, err
	}
	data, err := files.ReadFile(ctx, current.ProviderID, target)
	if err != nil {
		return model.FileContent{}, mapProviderFileError(err)
	}
	if int64(len(data.Data)) > current.Limits.MaxFileBytes {
		return model.FileContent{}, model.NewError(model.CodeResourceExhausted, "file exceeds the sandbox limit")
	}
	return model.FileContent{
		Path: data.Path, Name: data.Name, Size: int64(len(data.Data)), Version: data.Version,
		ContentBase64: base64.StdEncoding.EncodeToString(data.Data),
	}, nil
}

func (s *Service) WriteFile(ctx context.Context, p model.Principal, sandboxID, target string, data []byte, expectedVersion string) (model.FileEntry, error) {
	if err := validateFilePath(target); err != nil {
		return model.FileEntry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, files, err := s.fileSandboxLocked(ctx, p, sandboxID, "files.write")
	if err != nil {
		return model.FileEntry{}, err
	}
	if int64(len(data)) > current.Limits.MaxFileBytes {
		return model.FileEntry{}, model.NewError(model.CodeResourceExhausted, "file exceeds the sandbox limit")
	}
	if expectedVersion != "" && !contains(current.Capabilities, "files.versioned_write") {
		return model.FileEntry{}, model.NewError(model.CodeCapabilityUnsupported, "sandbox lacks versioned write")
	}
	entry, err := files.WriteFile(ctx, provider.WriteFileRequest{
		ProviderID: current.ProviderID, Path: target, Data: data, ExpectedVersion: expectedVersion,
	})
	if err != nil {
		return model.FileEntry{}, mapProviderFileError(err)
	}
	return entry, nil
}

func (s *Service) ListFiles(ctx context.Context, p model.Principal, sandboxID, root string) ([]model.FileEntry, error) {
	if err := validateDirectory(root); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, files, err := s.fileSandboxLocked(ctx, p, sandboxID, "files.read")
	if err != nil {
		return nil, err
	}
	entries, err := files.ListFiles(ctx, current.ProviderID, root)
	if err != nil {
		return nil, mapProviderFileError(err)
	}
	if len(entries) > maxListEntries {
		return nil, model.NewError(model.CodeResourceExhausted, "listing exceeds %d entries", maxListEntries)
	}
	return entries, nil
}

func (s *Service) DeleteFile(ctx context.Context, p model.Principal, sandboxID, target string, recursive bool) error {
	if err := validateFilePath(target); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, files, err := s.fileSandboxLocked(ctx, p, sandboxID, "files.write")
	if err != nil {
		return err
	}
	deleted, err := files.DeleteFile(ctx, current.ProviderID, target, recursive)
	if err != nil {
		return mapProviderFileError(err)
	}
	if !deleted {
		return model.NewError(model.CodeNotFound, "path not found")
	}
	return nil
}

func (s *Service) fileSandboxLocked(ctx context.Context, p model.Principal, sandboxID, capability string) (*model.Sandbox, provider.Files, error) {
	current, err := s.sandboxForLocked(p, sandboxID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.expireSandboxLocked(ctx, current); err != nil {
		return nil, nil, err
	}
	if current.State != model.SandboxReady {
		return nil, nil, model.NewError(model.CodeConflict, "sandbox is %s", current.State)
	}
	if !contains(current.Capabilities, capability) {
		return nil, nil, model.NewError(model.CodePermissionDenied, "sandbox lacks %s", capability)
	}
	files, ok := s.provider.(provider.Files)
	if !ok {
		return nil, nil, model.NewError(model.CodeCapabilityUnsupported, "provider does not support files")
	}
	return current, files, nil
}

func mapProviderFileError(err error) error {
	switch {
	case errors.Is(err, provider.ErrNotFound):
		return model.NewError(model.CodeNotFound, "file or directory not found")
	case errors.Is(err, provider.ErrConflict):
		return model.NewError(model.CodeConflict, "file version conflict")
	case errors.Is(err, provider.ErrNotSupported):
		return model.NewError(model.CodeCapabilityUnsupported, "file operation is not supported")
	default:
		return model.NewError(model.CodeUnavailable, "provider file operation failed")
	}
}

func fileBaseName(target string) string {
	return path.Base(target)
}

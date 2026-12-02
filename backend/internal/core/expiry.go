package core

import (
	"context"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/store"
)

func (s *Service) RunExpiry(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.ExpireDue()
		}
	}
}

func (s *Service) ExpireDue() int {
	s.mu.Lock()
	updates := make([]model.Sandbox, 0)
	cleanup := make([]string, 0)
	for _, sandbox := range s.store.Sandboxes {
		if sandbox.State != model.SandboxReady || sandbox.ExpiresAt == nil {
			continue
		}
		if s.now().UTC().Before(*sandbox.ExpiresAt) {
			continue
		}
		updated := model.CloneSandbox(*sandbox)
		updated.State = model.SandboxExpired
		updated.Revision++
		if !s.hasUnresolvedLocked(updated.ID) {
			updated.State = model.SandboxClosing
			updated.Revision++
			cleanup = append(cleanup, updated.ID)
		}
		updates = append(updates, updated)
	}
	if len(updates) == 0 {
		s.mu.Unlock()
		return 0
	}
	if err := s.durableSave(context.Background(), store.Snapshot{Sandboxes: updates}); err != nil {
		s.mu.Unlock()
		return 0
	}
	for _, updated := range updates {
		*s.store.Sandboxes[updated.ID] = updated
	}
	s.mu.Unlock()
	for _, id := range cleanup {
		s.wg.Add(1)
		go s.destroy(id)
	}
	return len(updates)
}

func (s *Service) expireSandboxLocked(ctx context.Context, sandbox *model.Sandbox) error {
	if sandbox.State != model.SandboxReady || sandbox.ExpiresAt == nil {
		return nil
	}
	if s.now().UTC().Before(*sandbox.ExpiresAt) {
		return nil
	}
	updated := model.CloneSandbox(*sandbox)
	updated.State = model.SandboxExpired
	updated.Revision++
	if err := s.durableSave(ctx, store.Snapshot{Sandboxes: []model.Sandbox{updated}}); err != nil {
		return err
	}
	*sandbox = updated
	return nil
}

func (s *Service) hasUnresolvedLocked(sandboxID string) bool {
	for _, operation := range s.store.Operations {
		if operation.SandboxID == sandboxID && operation.State.Unresolved() {
			return true
		}
	}
	return false
}

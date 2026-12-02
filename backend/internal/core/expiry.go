package core

import (
	"context"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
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
	count := 0
	cleanup := make([]string, 0)
	for _, sandbox := range s.store.Sandboxes {
		if !s.expireLocked(sandbox) {
			continue
		}
		count++
		if !s.hasUnresolvedLocked(sandbox.ID) {
			sandbox.State = model.SandboxClosing
			sandbox.Revision++
			cleanup = append(cleanup, sandbox.ID)
		}
	}
	s.mu.Unlock()
	for _, id := range cleanup {
		s.wg.Add(1)
		go s.destroy(id)
	}
	return count
}

func (s *Service) expireLocked(sandbox *model.Sandbox) bool {
	if sandbox.State != model.SandboxReady || sandbox.ExpiresAt == nil {
		return false
	}
	if s.now().UTC().Before(*sandbox.ExpiresAt) {
		return false
	}
	sandbox.State = model.SandboxExpired
	sandbox.Revision++
	return true
}

func (s *Service) hasUnresolvedLocked(sandboxID string) bool {
	for _, operation := range s.store.Operations {
		if operation.SandboxID == sandboxID && operation.State.Unresolved() {
			return true
		}
	}
	return false
}

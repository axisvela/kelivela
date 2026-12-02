package core

import "github.com/axisvela/kelivela/backend/internal/model"

func (s *Service) ExpireDue() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, sandbox := range s.store.Sandboxes {
		if s.expireLocked(sandbox) {
			count++
		}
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

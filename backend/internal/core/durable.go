package core

import (
	"context"
	"strings"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
	"github.com/axisvela/kelivela/backend/internal/store"
)

func (s *Service) durableSave(ctx context.Context, snapshot store.Snapshot) error {
	if s.durable == nil {
		return nil
	}
	if err := s.durable.Save(ctx, snapshot); err != nil {
		return model.NewError(model.CodeUnavailable, "persistence write failed")
	}
	return nil
}

func (s *Service) persistSandboxLocked(ctx context.Context, sandbox model.Sandbox) error {
	return s.durableSave(ctx, store.Snapshot{Sandboxes: []model.Sandbox{sandbox}})
}

func (s *Service) persistOperationLocked(ctx context.Context, operation model.Operation) error {
	return s.durableSave(ctx, store.Snapshot{Operations: []model.Operation{operation}})
}

func (s *Service) persistIdempotencyLocked(ctx context.Context, key string, record store.IdempotencyRecord) error {
	scoped, err := scopedIdempotency(key, record, s.now().UTC())
	if err != nil {
		return err
	}
	return s.durableSave(ctx, store.Snapshot{Idempotency: []store.Idempotency{scoped}})
}

func scopedIdempotency(key string, record store.IdempotencyRecord, now time.Time) (store.Idempotency, error) {
	parts := strings.Split(key, "\x00")
	if len(parts) != 4 {
		return store.Idempotency{}, model.NewError(model.CodeInvalidArgument, "invalid idempotency scope")
	}
	return store.Idempotency{
		Tenant: parts[0], Subject: parts[1], Action: parts[2], Key: parts[3],
		Digest: record.Digest, ResourceKind: record.ResourceKind, ResourceID: record.ResourceID,
		CreatedAt: now,
	}, nil
}

func idempotencyMapKey(record store.Idempotency) string {
	return record.Tenant + "\x00" + record.Subject + "\x00" + record.Action + "\x00" + record.Key
}

func NewWithBackend(ctx context.Context, p provider.Provider, templates []model.Template, backend store.Backend) (*Service, error) {
	service := buildService(p, templates, backend)
	snapshot, err := backend.Load(ctx)
	if err != nil {
		return nil, model.NewError(model.CodeUnavailable, "persistence load failed")
	}
	now := service.now().UTC()
	recovered := store.Snapshot{}
	for _, sandbox := range snapshot.Sandboxes {
		current := model.CloneSandbox(sandbox)
		if current.State == model.SandboxCreating || current.State == model.SandboxClosing {
			current.State = model.SandboxCleanupUnknown
			current.Revision++
			current.Error = model.NewError(model.CodeOutcomeUnknown, "sandbox state is unknown after restart")
			recovered.Sandboxes = append(recovered.Sandboxes, model.CloneSandbox(current))
		}
		service.store.Sandboxes[current.ID] = &current
	}
	for _, operation := range snapshot.Operations {
		current := model.CloneOperation(operation)
		switch current.State {
		case model.OperationQueued:
			current.State = model.OperationCanceled
			current.StopEvidence = "not_started"
			current.Revision++
			current.UpdatedAt = now
			recovered.Operations = append(recovered.Operations, model.CloneOperation(current))
		case model.OperationRunning, model.OperationCancelRequested:
			current.State = model.OperationOutcomeUnknown
			current.StopEvidence = ""
			current.Error = model.NewError(model.CodeOutcomeUnknown, "operation outcome is unknown after restart")
			current.Revision++
			current.UpdatedAt = now
			recovered.Operations = append(recovered.Operations, model.CloneOperation(current))
		}
		service.store.Operations[current.ID] = &current
	}
	for _, record := range snapshot.Idempotency {
		service.store.Idempotency[idempotencyMapKey(record)] = store.IdempotencyRecord{
			Digest: record.Digest, ResourceKind: record.ResourceKind, ResourceID: record.ResourceID,
		}
	}
	if len(recovered.Sandboxes) > 0 || len(recovered.Operations) > 0 {
		if err := service.durableSave(ctx, recovered); err != nil {
			return nil, err
		}
	}
	return service, nil
}

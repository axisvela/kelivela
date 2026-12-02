package core

import (
	"context"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
	"github.com/axisvela/kelivela/backend/internal/store"
)

func (s *Service) Cancel(ctx context.Context, p model.Principal, operationID, key string) (model.Operation, error) {
	if key == "" {
		return model.Operation{}, model.NewError(model.CodeInvalidArgument, "idempotency key is required")
	}
	digest, err := digest(operationID)
	if err != nil {
		return model.Operation{}, err
	}
	keyID := idempotencyKey(p, "operation.cancel", key)

	s.mu.Lock()
	if record, ok := s.store.Idempotency[keyID]; ok {
		if record.Digest != digest {
			s.mu.Unlock()
			return model.Operation{}, model.NewError(model.CodeConflict, "idempotency key reused with a different request")
		}
		op, found := s.store.Operations[record.ResourceID]
		if !found {
			s.mu.Unlock()
			return model.Operation{}, model.NewError(model.CodeConflict, "idempotent operation is no longer available")
		}
		if _, err := s.sandboxForLocked(p, op.SandboxID); err != nil {
			s.mu.Unlock()
			return model.Operation{}, model.NewError(model.CodeNotFound, "operation not found")
		}
		out := model.CloneOperation(*op)
		s.mu.Unlock()
		return out, nil
	}
	op, ok := s.store.Operations[operationID]
	if !ok {
		s.mu.Unlock()
		return model.Operation{}, model.NewError(model.CodeNotFound, "operation not found")
	}
	current, err := s.sandboxForLocked(p, op.SandboxID)
	if err != nil {
		s.mu.Unlock()
		return model.Operation{}, model.NewError(model.CodeNotFound, "operation not found")
	}
	record := store.IdempotencyRecord{Digest: digest, ResourceKind: "operation", ResourceID: op.ID}
	scoped, err := scopedIdempotency(keyID, record, s.now().UTC())
	if err != nil {
		s.mu.Unlock()
		return model.Operation{}, err
	}
	if op.State != model.OperationRunning {
		updated := model.CloneOperation(*op)
		if updated.State == model.OperationQueued {
			updated.State = model.OperationCanceled
			updated.StopEvidence = "not_started"
			updated.Revision++
			updated.UpdatedAt = s.now().UTC()
		}
		snapshot := store.Snapshot{Idempotency: []store.Idempotency{scoped}}
		if updated.State == model.OperationCanceled {
			snapshot.Operations = []model.Operation{updated}
		}
		if err := s.durableSave(ctx, snapshot); err != nil {
			s.mu.Unlock()
			return model.Operation{}, err
		}
		*op = updated
		s.store.Idempotency[keyID] = record
		out := model.CloneOperation(updated)
		s.mu.Unlock()
		return out, nil
	}

	updated := model.CloneOperation(*op)
	updated.State = model.OperationCancelRequested
	updated.Revision++
	updated.UpdatedAt = s.now().UTC()
	if err := s.durableSave(ctx, store.Snapshot{
		Operations: []model.Operation{updated}, Idempotency: []store.Idempotency{scoped},
	}); err != nil {
		s.mu.Unlock()
		return model.Operation{}, err
	}
	*op = updated
	s.store.Idempotency[keyID] = record
	sandboxID, providerID, token := updated.SandboxID, current.ProviderID, updated.ExecutionToken
	s.mu.Unlock()

	result, stopErr := s.provider.Stop(ctx, provider.StopRequest{
		SandboxID: sandboxID, ProviderID: providerID,
		OperationID: operationID, ExecutionToken: token, StopToken: randomToken(),
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok = s.store.Operations[operationID]
	if !ok || op.State != model.OperationCancelRequested {
		if ok {
			return model.CloneOperation(*op), nil
		}
		return model.Operation{}, model.NewError(model.CodeConflict, "operation is no longer available")
	}
	updated = model.CloneOperation(*op)
	updated.Revision++
	updated.UpdatedAt = s.now().UTC()
	if stopErr != nil || !result.Confirmed {
		updated.State = model.OperationOutcomeUnknown
		updated.Error = model.NewError(model.CodeOutcomeUnknown, "stop was not confirmed")
	} else {
		updated.State = model.OperationCanceled
		updated.Error = nil
		updated.StopEvidence = result.Evidence
		if updated.StopEvidence == "" {
			updated.StopEvidence = "provider_confirmed"
		}
	}
	if err := s.durableSave(ctx, store.Snapshot{Operations: []model.Operation{updated}}); err != nil {
		return model.Operation{}, err
	}
	*op = updated
	return model.CloneOperation(updated), nil
}

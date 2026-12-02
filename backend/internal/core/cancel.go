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
	if op.State != model.OperationRunning {
		s.store.Idempotency[keyID] = store.IdempotencyRecord{Digest: digest, ResourceKind: "operation", ResourceID: op.ID}
		if op.State == model.OperationQueued {
			op.State = model.OperationCanceled
			op.StopEvidence = "not_started"
			op.Revision++
			op.UpdatedAt = s.now().UTC()
		}
		out := model.CloneOperation(*op)
		s.mu.Unlock()
		return out, nil
	}
	op.State = model.OperationCancelRequested
	op.Revision++
	op.UpdatedAt = s.now().UTC()
	s.store.Idempotency[keyID] = store.IdempotencyRecord{Digest: digest, ResourceKind: "operation", ResourceID: op.ID}
	sandboxID, providerID, token := op.SandboxID, current.ProviderID, op.ExecutionToken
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
	op.Revision++
	op.UpdatedAt = s.now().UTC()
	if stopErr != nil || !result.Confirmed {
		op.State = model.OperationOutcomeUnknown
		op.Error = model.NewError(model.CodeOutcomeUnknown, "stop was not confirmed")
		return model.CloneOperation(*op), nil
	}
	op.State = model.OperationCanceled
	op.Error = nil
	op.StopEvidence = result.Evidence
	if op.StopEvidence == "" {
		op.StopEvidence = "provider_confirmed"
	}
	return model.CloneOperation(*op), nil
}

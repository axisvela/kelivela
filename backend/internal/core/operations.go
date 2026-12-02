package core

import (
	"context"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
	"github.com/axisvela/kelivela/backend/internal/store"
)

func (s *Service) Submit(ctx context.Context, p model.Principal, sandboxID, key string, req model.SubmitOperationRequest) (model.Operation, bool, error) {
	if key == "" {
		return model.Operation{}, false, model.NewError(model.CodeInvalidArgument, "idempotency key is required")
	}
	if err := validateCommand(req); err != nil {
		return model.Operation{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.sandboxForLocked(p, sandboxID)
	if err != nil {
		return model.Operation{}, false, err
	}
	if err := s.expireSandboxLocked(ctx, current); err != nil {
		return model.Operation{}, false, err
	}
	timeout := req.TimeoutMS
	if timeout == 0 {
		timeout = current.Limits.CommandTimeoutMS
	}
	limit := req.MaxOutputBytes
	if limit == 0 {
		limit = current.Limits.MaxOutputBytes
	}
	if timeout < 1 || timeout > current.Limits.CommandTimeoutMS || limit < 1 || limit > current.Limits.MaxOutputBytes {
		return model.Operation{}, false, model.NewError(model.CodeInvalidArgument, "command limits exceed the sandbox limits")
	}
	argv := append([]string(nil), req.Argv...)
	digest, err := digest(struct {
		SandboxID      string
		Kind           string
		Argv           []string
		Dir            string
		TimeoutMS      int64
		MaxOutputBytes int64
	}{sandboxID, req.Kind, argv, req.Dir, timeout, limit})
	if err != nil {
		return model.Operation{}, false, err
	}
	keyID := idempotencyKey(p, "operation.submit", key)
	if record, ok := s.store.Idempotency[keyID]; ok {
		if record.Digest != digest {
			return model.Operation{}, false, model.NewError(model.CodeConflict, "idempotency key reused with a different request")
		}
		op, found := s.store.Operations[record.ResourceID]
		if !found || op.SandboxID != sandboxID {
			return model.Operation{}, false, model.NewError(model.CodeConflict, "idempotent operation is no longer available")
		}
		return model.CloneOperation(*op), false, nil
	}
	if current.State != model.SandboxReady {
		return model.Operation{}, false, model.NewError(model.CodeConflict, "sandbox is %s", current.State)
	}
	if !contains(current.Capabilities, "commands.execute") {
		return model.Operation{}, false, model.NewError(model.CodePermissionDenied, "sandbox lacks command execution capability")
	}
	if s.provider == nil {
		return model.Operation{}, false, model.NewError(model.CodeCapabilityUnsupported, "command execution is not configured")
	}
	now := s.now().UTC()
	op := &model.Operation{
		ID:             newID("op_"),
		SandboxID:      sandboxID,
		Kind:           "command",
		State:          model.OperationQueued,
		Revision:       1,
		CreatedAt:      now,
		UpdatedAt:      now,
		Owner:          p,
		ExecutionToken: randomToken(),
		Request:        model.StoredCommandRequest{SandboxID: sandboxID, Argv: argv, Dir: req.Dir, TimeoutMS: timeout, MaxOutputBytes: limit},
	}
	record := store.IdempotencyRecord{Digest: digest, ResourceKind: "operation", ResourceID: op.ID}
	scoped, err := scopedIdempotency(keyID, record, now)
	if err != nil {
		return model.Operation{}, false, err
	}
	if err := s.durableSave(ctx, store.Snapshot{
		Operations: []model.Operation{*op}, Idempotency: []store.Idempotency{scoped},
	}); err != nil {
		return model.Operation{}, false, err
	}
	s.store.Operations[op.ID] = op
	s.store.Idempotency[keyID] = record
	out := model.CloneOperation(*op)
	s.wg.Add(1)
	go s.execute(op.ID)
	return out, true, nil
}

func (s *Service) GetOperation(_ context.Context, p model.Principal, operationID string) (model.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.store.Operations[operationID]
	if !ok {
		return model.Operation{}, model.NewError(model.CodeNotFound, "operation not found")
	}
	if _, err := s.sandboxForLocked(p, op.SandboxID); err != nil {
		return model.Operation{}, model.NewError(model.CodeNotFound, "operation not found")
	}
	return model.CloneOperation(*op), nil
}

func (s *Service) execute(operationID string) {
	defer s.wg.Done()
	s.mu.Lock()
	op, ok := s.store.Operations[operationID]
	if !ok || op.State != model.OperationQueued {
		s.mu.Unlock()
		return
	}
	current, ok := s.store.Sandboxes[op.SandboxID]
	if !ok || current.State != model.SandboxReady {
		s.mu.Unlock()
		return
	}
	updated := model.CloneOperation(*op)
	updated.State = model.OperationRunning
	updated.Revision++
	updated.UpdatedAt = s.now().UTC()
	if err := s.durableSave(context.Background(), store.Snapshot{Operations: []model.Operation{updated}}); err != nil {
		s.mu.Unlock()
		return
	}
	*op = updated
	req := model.CloneStoredCommandRequest(updated.Request)
	providerID := current.ProviderID
	token := updated.ExecutionToken
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutMS)*time.Millisecond)
	defer cancel()
	result, err := s.provider.Execute(ctx, provider.ExecRequest{
		SandboxID: req.SandboxID, ProviderID: providerID,
		OperationID: operationID, ExecutionToken: token,
		Argv: req.Argv, Dir: req.Dir,
		Timeout:        time.Duration(req.TimeoutMS) * time.Millisecond,
		MaxOutputBytes: req.MaxOutputBytes,
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok = s.store.Operations[operationID]
	if !ok || op.State != model.OperationRunning {
		return
	}
	updated = model.CloneOperation(*op)
	updated.Revision++
	updated.UpdatedAt = s.now().UTC()
	if err != nil {
		updated.State = model.OperationOutcomeUnknown
		updated.Error = model.NewError(model.CodeOutcomeUnknown, "command outcome is unknown")
	} else {
		exitCode := result.ExitCode
		updated.ExitCode = &exitCode
		updated.Stdout = result.Stdout
		updated.Stderr = result.Stderr
		updated.Truncated = result.Truncated
		updated.StopEvidence = "process_exit"
		if exitCode == 0 {
			updated.State = model.OperationSucceeded
		} else {
			updated.State = model.OperationFailed
			updated.Error = model.NewError(model.CodeExecutionFailed, "command exited with code %d", exitCode)
		}
	}
	if err := s.durableSave(context.Background(), store.Snapshot{Operations: []model.Operation{updated}}); err != nil {
		return
	}
	*op = updated
}

package core

import (
	"context"
	"sync"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
	"github.com/axisvela/kelivela/backend/internal/store"
)

type Service struct {
	mu        sync.Mutex
	store     *store.Memory
	provider  provider.Provider
	durable   store.Backend
	templates map[string]model.Template
	now       func() time.Time
	wg        sync.WaitGroup
}

func New(p provider.Provider, templates []model.Template) *Service {
	return buildService(p, templates, nil)
}

func buildService(p provider.Provider, templates []model.Template, backend store.Backend) *Service {
	index := make(map[string]model.Template, len(templates))
	for _, template := range templates {
		index[template.ID+"\x00"+template.Version] = template
	}
	return &Service{
		store:     store.NewMemory(),
		provider:  p,
		durable:   backend,
		templates: index,
		now:       time.Now,
	}
}

func (s *Service) Wait() {
	s.wg.Wait()
}

func (s *Service) Info() model.Info {
	return model.Info{
		ProtocolVersion: model.ProtocolVersion,
		Capabilities: []string{
			"sandbox.create", "sandbox.attach", "sandbox.close",
			"operations.get", "operations.cancel", "commands.execute",
		},
	}
}

func (s *Service) Create(ctx context.Context, p model.Principal, key string, req model.CreateSandboxRequest) (model.Sandbox, bool, error) {
	if p.Tenant == "" || p.Subject == "" {
		return model.Sandbox{}, false, model.NewError(model.CodeUnauthenticated, "principal is required")
	}
	if key == "" {
		return model.Sandbox{}, false, model.NewError(model.CodeInvalidArgument, "idempotency key is required")
	}
	if s.provider == nil {
		return model.Sandbox{}, false, model.NewError(model.CodeCapabilityUnsupported, "sandbox provider is not configured")
	}
	caps, err := validateCreate(req)
	if err != nil {
		return model.Sandbox{}, false, err
	}
	digest, err := digest(struct {
		TemplateID      string
		TemplateVersion string
		TTLSeconds      int64
		Capabilities    []string
		Requirements    model.Controls
	}{req.TemplateID, req.TemplateVersion, req.TTLSeconds, caps, req.Requirements})
	if err != nil {
		return model.Sandbox{}, false, err
	}
	keyID := idempotencyKey(p, "sandbox.create", key)

	s.mu.Lock()
	if record, ok := s.store.Idempotency[keyID]; ok {
		if record.Digest != digest {
			s.mu.Unlock()
			return model.Sandbox{}, false, model.NewError(model.CodeConflict, "idempotency key reused with a different request")
		}
		current, found := s.store.Sandboxes[record.ResourceID]
		if !found || current.Owner != p {
			s.mu.Unlock()
			return model.Sandbox{}, false, model.NewError(model.CodeConflict, "idempotent sandbox is no longer available")
		}
		out := model.CloneSandbox(*current)
		s.mu.Unlock()
		return out, false, nil
	}
	template, ok := s.templates[req.TemplateID+"\x00"+req.TemplateVersion]
	if !ok {
		s.mu.Unlock()
		return model.Sandbox{}, false, model.NewError(model.CodeCapabilityUnsupported, "approved template version is unavailable")
	}
	if err := templateSatisfies(template, req.Requirements, caps); err != nil {
		s.mu.Unlock()
		return model.Sandbox{}, false, err
	}
	now := s.now().UTC()
	sandbox := &model.Sandbox{
		ID:               newID("sbx_"),
		State:            model.SandboxCreating,
		Revision:         1,
		TemplateID:       template.ID,
		TemplateVersion:  template.Version,
		CreatedAt:        now,
		Capabilities:     append([]string(nil), caps...),
		Limits:           template.Limits,
		Owner:            p,
		CreationToken:    randomToken(),
		TTLSeconds:       req.TTLSeconds,
		RequiredControls: template.Controls,
	}
	idempotency, err := scopedIdempotency(keyID, store.IdempotencyRecord{
		Digest: digest, ResourceKind: "sandbox", ResourceID: sandbox.ID,
	}, now)
	if err != nil {
		s.mu.Unlock()
		return model.Sandbox{}, false, err
	}
	if err := s.durableSave(ctx, store.Snapshot{
		Sandboxes:   []model.Sandbox{*sandbox},
		Idempotency: []store.Idempotency{idempotency},
	}); err != nil {
		s.mu.Unlock()
		return model.Sandbox{}, false, err
	}
	s.store.Sandboxes[sandbox.ID] = sandbox
	s.store.Idempotency[keyID] = store.IdempotencyRecord{Digest: digest, ResourceKind: "sandbox", ResourceID: sandbox.ID}
	out := model.CloneSandbox(*sandbox)
	s.mu.Unlock()

	s.wg.Add(1)
	go s.provision(sandbox.ID)
	return out, true, nil
}

func (s *Service) provision(sandboxID string) {
	defer s.wg.Done()
	s.mu.Lock()
	current, ok := s.store.Sandboxes[sandboxID]
	if !ok || current.State != model.SandboxCreating {
		s.mu.Unlock()
		return
	}
	req := provider.CreateRequest{
		SandboxID:       current.ID,
		CreationToken:   current.CreationToken,
		TemplateID:      current.TemplateID,
		TemplateVersion: current.TemplateVersion,
		Capabilities:    append([]string(nil), current.Capabilities...),
		Requirements:    current.RequiredControls,
	}
	token := current.CreationToken
	ttl := current.TTLSeconds
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	instance, err := s.provider.Create(ctx, provider.CreateRequest{
		SandboxID: req.SandboxID, CreationToken: token,
		TemplateID: req.TemplateID, TemplateVersion: req.TemplateVersion,
		Capabilities: req.Capabilities, Requirements: req.Requirements,
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok = s.store.Sandboxes[sandboxID]
	if !ok || current.State != model.SandboxCreating {
		return
	}
	updated := model.CloneSandbox(*current)
	updated.Revision++
	if err != nil {
		updated.State = model.SandboxCleanupUnknown
		updated.Error = model.NewError(model.CodeOutcomeUnknown, "sandbox creation outcome is unknown")
	} else if instance.Controls != req.Requirements {
		updated.State = model.SandboxCleanupUnknown
		updated.Error = model.NewError(model.CodeCapabilityUnsupported, "provider did not enforce the admitted controls")
	} else {
		now := s.now().UTC()
		expires := now.Add(time.Duration(ttl) * time.Second)
		updated.ProviderID = instance.ProviderID
		updated.Controls = &instance.Controls
		updated.ExpiresAt = &expires
		updated.State = model.SandboxReady
	}
	if err := s.durableSave(context.Background(), store.Snapshot{Sandboxes: []model.Sandbox{updated}}); err != nil {
		return
	}
	*current = updated
}

func (s *Service) GetSandbox(ctx context.Context, p model.Principal, sandboxID string) (model.Sandbox, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.sandboxForLocked(p, sandboxID)
	if err != nil {
		return model.Sandbox{}, err
	}
	if err := s.expireSandboxLocked(ctx, current); err != nil {
		return model.Sandbox{}, err
	}
	return model.CloneSandbox(*current), nil
}

func (s *Service) AttachSandbox(ctx context.Context, p model.Principal, sandboxID string) (model.Sandbox, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.sandboxForLocked(p, sandboxID)
	if err != nil {
		return model.Sandbox{}, err
	}
	if err := s.expireSandboxLocked(ctx, current); err != nil {
		return model.Sandbox{}, err
	}
	if current.State != model.SandboxReady {
		return model.Sandbox{}, model.NewError(model.CodeConflict, "sandbox is %s", current.State)
	}
	return model.CloneSandbox(*current), nil
}

func (s *Service) Close(ctx context.Context, p model.Principal, sandboxID, key string) (model.Sandbox, bool, error) {
	if key == "" {
		return model.Sandbox{}, false, model.NewError(model.CodeInvalidArgument, "idempotency key is required")
	}
	digest, err := digest(sandboxID)
	if err != nil {
		return model.Sandbox{}, false, err
	}
	keyID := idempotencyKey(p, "sandbox.close", key)

	s.mu.Lock()
	if record, ok := s.store.Idempotency[keyID]; ok {
		if record.Digest != digest {
			s.mu.Unlock()
			return model.Sandbox{}, false, model.NewError(model.CodeConflict, "idempotency key reused with a different request")
		}
		current, found := s.store.Sandboxes[record.ResourceID]
		if !found || current.Owner != p {
			s.mu.Unlock()
			return model.Sandbox{}, false, model.NewError(model.CodeConflict, "idempotent sandbox is no longer available")
		}
		out := model.CloneSandbox(*current)
		s.mu.Unlock()
		return out, out.State == model.SandboxClosed, nil
	}
	current, err := s.sandboxForLocked(p, sandboxID)
	if err != nil {
		s.mu.Unlock()
		return model.Sandbox{}, false, err
	}
	if err := s.expireSandboxLocked(ctx, current); err != nil {
		s.mu.Unlock()
		return model.Sandbox{}, false, err
	}
	record := store.IdempotencyRecord{Digest: digest, ResourceKind: "sandbox", ResourceID: current.ID}
	switch current.State {
	case model.SandboxClosed, model.SandboxClosing, model.SandboxCleanupUnknown:
		if err := s.persistIdempotencyLocked(ctx, keyID, record); err != nil {
			s.mu.Unlock()
			return model.Sandbox{}, false, err
		}
		s.store.Idempotency[keyID] = record
		out := model.CloneSandbox(*current)
		s.mu.Unlock()
		return out, out.State == model.SandboxClosed, nil
	case model.SandboxCreating:
		s.mu.Unlock()
		return model.Sandbox{}, false, model.NewError(model.CodeConflict, "sandbox is still being created")
	case model.SandboxReady, model.SandboxExpired:
		for _, op := range s.store.Operations {
			if op.SandboxID == sandboxID && op.State.Unresolved() {
				s.mu.Unlock()
				return model.Sandbox{}, false, model.NewError(model.CodeConflict, "sandbox has unresolved operations")
			}
		}
	default:
		s.mu.Unlock()
		return model.Sandbox{}, false, model.NewError(model.CodeConflict, "sandbox is %s", current.State)
	}
	updated := model.CloneSandbox(*current)
	updated.State = model.SandboxClosing
	updated.Revision++
	scoped, err := scopedIdempotency(keyID, record, s.now().UTC())
	if err != nil {
		s.mu.Unlock()
		return model.Sandbox{}, false, err
	}
	if err := s.durableSave(ctx, store.Snapshot{
		Sandboxes: []model.Sandbox{updated}, Idempotency: []store.Idempotency{scoped},
	}); err != nil {
		s.mu.Unlock()
		return model.Sandbox{}, false, err
	}
	*current = updated
	s.store.Idempotency[keyID] = record
	out := model.CloneSandbox(updated)
	s.mu.Unlock()

	s.wg.Add(1)
	go s.destroy(sandboxID)
	return out, false, nil
}

func (s *Service) destroy(sandboxID string) {
	defer s.wg.Done()
	s.mu.Lock()
	current, ok := s.store.Sandboxes[sandboxID]
	if !ok || current.State != model.SandboxClosing {
		s.mu.Unlock()
		return
	}
	req := provider.DestroyRequest{SandboxID: current.ID, ProviderID: current.ProviderID, DestroyToken: randomToken()}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := s.provider.Destroy(ctx, req)

	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok = s.store.Sandboxes[sandboxID]
	if !ok || current.State != model.SandboxClosing {
		return
	}
	updated := model.CloneSandbox(*current)
	updated.Revision++
	if err != nil {
		updated.State = model.SandboxCleanupUnknown
		updated.Error = model.NewError(model.CodeOutcomeUnknown, "sandbox destruction outcome is unknown")
	} else {
		now := s.now().UTC()
		updated.State = model.SandboxClosed
		updated.ClosedAt = &now
	}
	if err := s.durableSave(context.Background(), store.Snapshot{Sandboxes: []model.Sandbox{updated}}); err != nil {
		return
	}
	*current = updated
}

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

func (s *Service) sandboxForLocked(p model.Principal, sandboxID string) (*model.Sandbox, error) {
	current, ok := s.store.Sandboxes[sandboxID]
	if !ok || current.Owner != p {
		return nil, model.NewError(model.CodeNotFound, "sandbox not found")
	}
	return current, nil
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

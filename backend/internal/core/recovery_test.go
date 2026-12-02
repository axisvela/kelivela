package core

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/store"
	"github.com/axisvela/kelivela/backend/internal/testprovider"
)

type memoryBackend struct {
	mu       sync.Mutex
	snapshot store.Snapshot
	saves    []store.Snapshot
	loadErr  error
	saveErr  error
}

func (m *memoryBackend) Load(context.Context) (store.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loadErr != nil {
		return store.Snapshot{}, m.loadErr
	}
	return cloneSnapshot(m.snapshot), nil
}

func (m *memoryBackend) Save(_ context.Context, snapshot store.Snapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveErr != nil {
		return m.saveErr
	}
	m.saves = append(m.saves, cloneSnapshot(snapshot))
	for _, sandbox := range snapshot.Sandboxes {
		replaced := false
		for i := range m.snapshot.Sandboxes {
			if m.snapshot.Sandboxes[i].ID == sandbox.ID {
				m.snapshot.Sandboxes[i] = sandbox
				replaced = true
				break
			}
		}
		if !replaced {
			m.snapshot.Sandboxes = append(m.snapshot.Sandboxes, sandbox)
		}
	}
	for _, operation := range snapshot.Operations {
		replaced := false
		for i := range m.snapshot.Operations {
			if m.snapshot.Operations[i].ID == operation.ID {
				m.snapshot.Operations[i] = operation
				replaced = true
				break
			}
		}
		if !replaced {
			m.snapshot.Operations = append(m.snapshot.Operations, operation)
		}
	}
	for _, record := range snapshot.Idempotency {
		replaced := false
		for i := range m.snapshot.Idempotency {
			if m.snapshot.Idempotency[i].Tenant == record.Tenant &&
				m.snapshot.Idempotency[i].Subject == record.Subject &&
				m.snapshot.Idempotency[i].Action == record.Action &&
				m.snapshot.Idempotency[i].Key == record.Key {
				m.snapshot.Idempotency[i] = record
				replaced = true
				break
			}
		}
		if !replaced {
			m.snapshot.Idempotency = append(m.snapshot.Idempotency, record)
		}
	}
	return nil
}

func cloneSnapshot(snapshot store.Snapshot) store.Snapshot {
	out := store.Snapshot{
		Sandboxes:   make([]model.Sandbox, len(snapshot.Sandboxes)),
		Operations:  make([]model.Operation, len(snapshot.Operations)),
		Idempotency: append([]store.Idempotency(nil), snapshot.Idempotency...),
	}
	for i, sandbox := range snapshot.Sandboxes {
		out.Sandboxes[i] = model.CloneSandbox(sandbox)
	}
	for i, operation := range snapshot.Operations {
		out.Operations[i] = model.CloneOperation(operation)
	}
	return out
}

func TestRecoveryMarksTransientStateUnknown(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	ref := &testprovider.Reference{}
	backend := &memoryBackend{snapshot: store.Snapshot{
		Sandboxes: []model.Sandbox{
			{ID: "sbx_ready", State: model.SandboxReady, Revision: 1, Owner: principal, CreatedAt: now},
			{ID: "sbx_creating", State: model.SandboxCreating, Revision: 1, Owner: principal, CreatedAt: now},
			{ID: "sbx_closing", State: model.SandboxClosing, Revision: 1, Owner: principal, CreatedAt: now},
		},
		Operations: []model.Operation{
			{ID: "op_queued", SandboxID: "sbx_ready", State: model.OperationQueued, Revision: 1, Owner: principal, CreatedAt: now, UpdatedAt: now},
			{ID: "op_running", SandboxID: "sbx_ready", State: model.OperationRunning, Revision: 1, Owner: principal, CreatedAt: now, UpdatedAt: now},
			{ID: "op_done", SandboxID: "sbx_ready", State: model.OperationSucceeded, Revision: 2, Owner: principal, CreatedAt: now, UpdatedAt: now},
		},
	}}
	service, err := NewWithBackend(context.Background(), ref, []model.Template{{
		ID: "reference", Version: "1",
		Controls:     model.Controls{Network: "deny", Isolation: "none"},
		Capabilities: map[string]bool{"commands.execute": true},
		Limits:       model.Limits{MaxFileBytes: 1024, MaxOutputBytes: 1024, CommandTimeoutMS: 1000},
	}}, backend)
	if err != nil {
		t.Fatal(err)
	}
	creating, err := service.GetSandbox(context.Background(), principal, "sbx_creating")
	if err != nil {
		t.Fatal(err)
	}
	closing, err := service.GetSandbox(context.Background(), principal, "sbx_closing")
	if err != nil {
		t.Fatal(err)
	}
	if creating.State != model.SandboxCleanupUnknown || closing.State != model.SandboxCleanupUnknown {
		t.Fatalf("sandbox recovery = %s / %s", creating.State, closing.State)
	}
	queued, err := service.GetOperation(context.Background(), principal, "op_queued")
	if err != nil {
		t.Fatal(err)
	}
	running, err := service.GetOperation(context.Background(), principal, "op_running")
	if err != nil {
		t.Fatal(err)
	}
	done, err := service.GetOperation(context.Background(), principal, "op_done")
	if err != nil {
		t.Fatal(err)
	}
	if queued.State != model.OperationCanceled || queued.StopEvidence != "not_started" {
		t.Fatalf("queued recovery = %#v", queued)
	}
	if running.State != model.OperationOutcomeUnknown || running.Error == nil {
		t.Fatalf("running recovery = %#v", running)
	}
	if done.State != model.OperationSucceeded {
		t.Fatalf("terminal recovery = %#v", done)
	}
	if len(backend.saves) != 1 {
		t.Fatalf("recovery saves = %d, want 1", len(backend.saves))
	}
	if ref.Executions() != 0 || ref.Creates() != 0 || ref.Destroys() != 0 {
		t.Fatalf("recovery caused provider effects: %s", ref.String())
	}
}

func TestRecoveryLoadFailure(t *testing.T) {
	_, err := NewWithBackend(context.Background(), &testprovider.Reference{}, nil, &memoryBackend{loadErr: errors.New("db down")})
	if err == nil {
		t.Fatal("expected load failure")
	}
}

func (m *memoryBackend) setSaveErr(err error) {
	m.mu.Lock()
	m.saveErr = err
	m.mu.Unlock()
}

func TestProviderSucceededButTerminalWriteFailedRecoversUnknown(t *testing.T) {
	service, ref, backend := newDurableTest(t)
	gate := make(chan struct{})
	started := ref.GateExecution(gate)
	sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitSandbox(t, service, sandbox.ID)
	op, _, err := service.Submit(context.Background(), principal, sandbox.ID, "command", model.SubmitOperationRequest{
		Kind: "command", Argv: []string{"echo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	backend.setSaveErr(errors.New("db down"))
	close(gate)
	service.Wait()
	current, err := service.GetOperation(context.Background(), principal, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.State != model.OperationRunning {
		t.Fatalf("old service state = %s", current.State)
	}
	backend.setSaveErr(nil)
	recovered, err := NewWithBackend(context.Background(), ref, referenceTemplates(), backend)
	if err != nil {
		t.Fatal(err)
	}
	after, err := recovered.GetOperation(context.Background(), principal, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.State != model.OperationOutcomeUnknown || after.Error == nil {
		t.Fatalf("recovered = %#v", after)
	}
	if ref.Executions() != 1 {
		t.Fatalf("executions = %d, want 1", ref.Executions())
	}
}

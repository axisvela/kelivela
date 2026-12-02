package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/testprovider"
)

func newDurableTest(t *testing.T) (*Service, *testprovider.Reference, *memoryBackend) {
	t.Helper()
	ref := &testprovider.Reference{}
	backend := &memoryBackend{}
	service, err := NewWithBackend(context.Background(), ref, referenceTemplates(), backend)
	if err != nil {
		t.Fatal(err)
	}
	return service, ref, backend
}

func TestCreatePersistenceFailureDoesNotPublish(t *testing.T) {
	service, ref, backend := newDurableTest(t)
	backend.saveErr = errors.New("db down")
	_, created, err := service.Create(context.Background(), principal, "create", createRequest())
	if err == nil || created {
		t.Fatalf("create = created %v err %v", created, err)
	}
	if len(service.store.Sandboxes) != 0 || ref.Creates() != 0 {
		t.Fatalf("published sandbox after persistence failure: %d creates=%d", len(service.store.Sandboxes), ref.Creates())
	}
}

func TestSubmitPersistenceFailureDoesNotPublish(t *testing.T) {
	service, ref, backend := newDurableTest(t)
	sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitSandbox(t, service, sandbox.ID)
	backend.saveErr = errors.New("db down")
	_, created, err := service.Submit(context.Background(), principal, sandbox.ID, "command", model.SubmitOperationRequest{
		Kind: "command", Argv: []string{"echo"},
	})
	if err == nil || created {
		t.Fatalf("submit = created %v err %v", created, err)
	}
	if len(service.store.Operations) != 0 || ref.Executions() != 0 {
		t.Fatalf("published operation after persistence failure: %d executions=%d", len(service.store.Operations), ref.Executions())
	}
}

func TestClosePersistenceFailureLeavesReady(t *testing.T) {
	service, ref, backend := newDurableTest(t)
	sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitSandbox(t, service, sandbox.ID)
	backend.saveErr = errors.New("db down")
	if _, _, err := service.Close(context.Background(), principal, sandbox.ID, "close"); err == nil {
		t.Fatal("close succeeded despite persistence failure")
	}
	current, err := service.GetSandbox(context.Background(), principal, sandbox.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.State != model.SandboxReady || ref.Destroys() != 0 {
		t.Fatalf("close published after persistence failure: %s destroys=%d", current.State, ref.Destroys())
	}
}

func TestExpirePersistenceFailureLeavesReady(t *testing.T) {
	service, ref, backend := newDurableTest(t)
	now := time.Now().UTC()
	service.now = func() time.Time { return now }
	sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitSandbox(t, service, sandbox.ID)
	now = now.Add(61 * time.Second)
	backend.saveErr = errors.New("db down")
	if got := service.ExpireDue(); got != 0 {
		t.Fatalf("expired = %d, want 0", got)
	}
	service.mu.Lock()
	state := service.store.Sandboxes[sandbox.ID].State
	service.mu.Unlock()
	if state != model.SandboxReady || ref.Destroys() != 0 {
		t.Fatalf("expiry published after persistence failure: %s destroys=%d", state, ref.Destroys())
	}
}

func TestWorkerTerminalPersistenceFailureDoesNotPublishResult(t *testing.T) {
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
	backend.saveErr = errors.New("db down")
	close(gate)
	service.Wait()
	current, err := service.GetOperation(context.Background(), principal, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.State != model.OperationRunning {
		t.Fatalf("terminal result published after persistence failure: %s", current.State)
	}
}

func referenceTemplates() []model.Template {
	return []model.Template{{
		ID: "reference", Version: "1",
		Controls: model.Controls{Network: "deny", Isolation: "none"},
		Capabilities: map[string]bool{
			"files.read": true, "files.write": true, "files.versioned_write": true,
			"commands.execute": true, "operations.cancel": true,
		},
		Limits: model.Limits{MaxFileBytes: 4096, MaxOutputBytes: 4096, CommandTimeoutMS: 5000},
	}}
}

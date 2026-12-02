package core

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/axisvela/kelivela/internal/model"
	"github.com/axisvela/kelivela/internal/testprovider"
)

var principal = model.Principal{Tenant: "tenant", Subject: "alice"}

func newService(t *testing.T) (*Service, *testprovider.Reference) {
	t.Helper()
	ref := &testprovider.Reference{}
	service := New(ref, []model.Template{{
		ID: "reference", Version: "1",
		Controls: model.Controls{Network: "deny", Isolation: "none"},
		Capabilities: map[string]bool{
			"files.read": true, "files.write": true, "files.versioned_write": true,
			"commands.execute": true, "operations.cancel": true,
		},
		Limits: model.Limits{MaxFileBytes: 4096, MaxOutputBytes: 4096, CommandTimeoutMS: 5000},
	}})
	return service, ref
}

func createRequest() model.CreateSandboxRequest {
	return model.CreateSandboxRequest{
		TemplateID: "reference", TemplateVersion: "1", TTLSeconds: 60,
		Capabilities: []string{"commands.execute"},
		Requirements: model.Controls{Network: "deny", Isolation: "none"},
	}
}

func waitSandbox(t *testing.T, service *Service, id string) model.Sandbox {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		sandbox, err := service.GetSandbox(context.Background(), principal, id)
		if err != nil {
			t.Fatal(err)
		}
		if sandbox.State != model.SandboxCreating {
			return sandbox
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("sandbox did not settle")
	return model.Sandbox{}
}

func waitOperation(t *testing.T, service *Service, id string) model.Operation {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		op, err := service.GetOperation(context.Background(), principal, id)
		if err != nil {
			t.Fatal(err)
		}
		if op.State.Terminal() || op.State == model.OperationOutcomeUnknown {
			return op
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("operation did not settle")
	return model.Operation{}
}

func TestConcurrentCreateReplay(t *testing.T) {
	service, ref := newService(t)
	var wg sync.WaitGroup
	ids := make(chan string, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
			if err != nil {
				t.Error(err)
				return
			}
			ids <- sandbox.ID
		}()
	}
	wg.Wait()
	close(ids)
	var id string
	for current := range ids {
		if id == "" {
			id = current
		}
		if current != id {
			t.Fatalf("ids = %s and %s", id, current)
		}
	}
	service.Wait()
	if ref.Creates() != 1 {
		t.Fatalf("creates = %d, want 1", ref.Creates())
	}
}

func TestConcurrentSubmitReplay(t *testing.T) {
	service, ref := newService(t)
	sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitSandbox(t, service, sandbox.ID)
	var wg sync.WaitGroup
	ids := make(chan string, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			op, _, err := service.Submit(context.Background(), principal, sandbox.ID, "command", model.SubmitOperationRequest{
				Kind: "command", Argv: []string{"echo", "one"},
			})
			if err != nil {
				t.Error(err)
				return
			}
			ids <- op.ID
		}()
	}
	wg.Wait()
	close(ids)
	var id string
	for current := range ids {
		if id == "" {
			id = current
		}
		if current != id {
			t.Fatalf("ids = %s and %s", id, current)
		}
	}
	service.Wait()
	if ref.Executions() != 1 {
		t.Fatalf("executions = %d, want 1", ref.Executions())
	}
}

func TestCreateFailureIsCleanupUnknown(t *testing.T) {
	service, ref := newService(t)
	ref.SetCreateFailure(errors.New("provider unavailable"))
	sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	service.Wait()
	current := waitSandbox(t, service, sandbox.ID)
	if current.State != model.SandboxCleanupUnknown || current.Error == nil {
		t.Fatalf("sandbox = %#v", current)
	}
	if _, closed, err := service.Close(context.Background(), principal, sandbox.ID, "close"); err != nil || closed {
		t.Fatalf("cleanup-unknown close = closed %v err %v", closed, err)
	}
	if ref.Destroys() != 0 {
		t.Fatalf("destroy calls = %d, want 0", ref.Destroys())
	}
}

func TestUnknownOperationBlocksClose(t *testing.T) {
	service, ref := newService(t)
	ref.SetExecuteFailure(errors.New("connection lost"))
	sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitSandbox(t, service, sandbox.ID)
	op, _, err := service.Submit(context.Background(), principal, sandbox.ID, "command", model.SubmitOperationRequest{
		Kind: "command", Argv: []string{"unknown"},
	})
	if err != nil {
		t.Fatal(err)
	}
	service.Wait()
	current := waitOperation(t, service, op.ID)
	if current.State != model.OperationOutcomeUnknown {
		t.Fatalf("operation = %#v", current)
	}
	if _, _, err := service.Close(context.Background(), principal, sandbox.ID, "close"); err == nil {
		t.Fatal("close succeeded with unknown operation")
	}
	if ref.Destroys() != 0 {
		t.Fatalf("destroy calls = %d, want 0", ref.Destroys())
	}
}

func TestNonZeroExitFailsOperation(t *testing.T) {
	service, ref := newService(t)
	ref.SetExitCode(7)
	sandbox, _, err := service.Create(context.Background(), principal, "create", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitSandbox(t, service, sandbox.ID)
	op, _, err := service.Submit(context.Background(), principal, sandbox.ID, "command", model.SubmitOperationRequest{
		Kind: "command", Argv: []string{"false"},
	})
	if err != nil {
		t.Fatal(err)
	}
	service.Wait()
	done := waitOperation(t, service, op.ID)
	if done.State != model.OperationFailed || done.ExitCode == nil || *done.ExitCode != 7 || done.StopEvidence != "process_exit" {
		t.Fatalf("operation = %#v", done)
	}
}

func TestCloseIdempotencyBindsTarget(t *testing.T) {
	service, ref := newService(t)
	first, _, err := service.Create(context.Background(), principal, "first", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := service.Create(context.Background(), principal, "second", createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitSandbox(t, service, first.ID)
	waitSandbox(t, service, second.ID)
	if _, _, err := service.Close(context.Background(), principal, first.ID, "close"); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	if _, _, err := service.Close(context.Background(), principal, second.ID, "close"); err == nil {
		t.Fatal("close key reused for another sandbox")
	}
	if ref.Destroys() != 1 {
		t.Fatalf("destroy calls = %d, want 1", ref.Destroys())
	}
}

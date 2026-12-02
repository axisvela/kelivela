package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/axisvela/kelivela/backend/internal/core"
	"github.com/axisvela/kelivela/backend/internal/devprovider"
	"github.com/axisvela/kelivela/backend/internal/model"
)

type fixture struct {
	server   *httptest.Server
	provider *devprovider.Reference
	service  *core.Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ref := &devprovider.Reference{}
	service := core.New(ref, []model.Template{{
		ID:      "reference",
		Version: "1",
		Controls: model.Controls{
			Network: "deny", Isolation: "none",
		},
		Capabilities: map[string]bool{
			"files.read": true, "files.write": true,
			"files.versioned_write": true, "commands.execute": true,
			"operations.cancel": true,
		},
		Limits: model.Limits{MaxFileBytes: 4096, MaxOutputBytes: 4096, CommandTimeoutMS: 5000},
	}})
	server := httptest.NewServer(New(service, StaticAuth{
		"alice-token": {Tenant: "tenant", Subject: "alice"},
		"bob-token":   {Tenant: "tenant", Subject: "bob"},
	}))
	t.Cleanup(func() {
		server.Close()
		service.Wait()
	})
	return &fixture{server: server, provider: ref, service: service}
}

func request(t *testing.T, method, url, token, key string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return resp, data
}

func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return value
}

func createRequest() model.CreateSandboxRequest {
	return model.CreateSandboxRequest{
		TemplateID: "reference", TemplateVersion: "1", TTLSeconds: 60,
		Capabilities: []string{"commands.execute"},
		Requirements: model.Controls{Network: "deny", Isolation: "none"},
	}
}

func (f *fixture) create(t *testing.T, key string) model.Sandbox {
	t.Helper()
	resp, body := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes", "alice-token", key, createRequest())
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create status = %d body=%s", resp.StatusCode, body)
	}
	return decode[model.Sandbox](t, body)
}

func (f *fixture) waitSandbox(t *testing.T, id string) model.Sandbox {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, body := request(t, http.MethodGet, f.server.URL+"/sandbox/v1/sandboxes/"+id, "alice-token", "", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("get sandbox status = %d body=%s", resp.StatusCode, body)
		}
		sandbox := decode[model.Sandbox](t, body)
		switch sandbox.State {
		case model.SandboxReady, model.SandboxClosed, model.SandboxCleanupUnknown, model.SandboxFailed:
			return sandbox
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("sandbox did not settle")
	return model.Sandbox{}
}

func (f *fixture) waitOperation(t *testing.T, id string) model.Operation {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, body := request(t, http.MethodGet, f.server.URL+"/sandbox/v1/operations/"+id, "alice-token", "", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("get operation status = %d body=%s", resp.StatusCode, body)
		}
		op := decode[model.Operation](t, body)
		if op.State.Terminal() || op.State == model.OperationOutcomeUnknown {
			return op
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("operation did not settle")
	return model.Operation{}
}

func TestCreateReadyAndIdempotentReplay(t *testing.T) {
	f := newFixture(t)
	first := f.create(t, "create-1")
	if first.State != model.SandboxCreating || first.ExpiresAt != nil {
		t.Fatalf("first = %#v", first)
	}
	resp, body := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes", "alice-token", "create-1", createRequest())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replay status = %d body=%s", resp.StatusCode, body)
	}
	replay := decode[model.Sandbox](t, body)
	if replay.ID != first.ID {
		t.Fatalf("replay id = %s, want %s", replay.ID, first.ID)
	}
	ready := f.waitSandbox(t, first.ID)
	if ready.State != model.SandboxReady || ready.ExpiresAt == nil || ready.Controls == nil {
		t.Fatalf("ready = %#v", ready)
	}
}

func TestUnauthorizedAndOwnershipIsolation(t *testing.T) {
	f := newFixture(t)
	resp, _ := request(t, http.MethodGet, f.server.URL+"/sandbox/v1/sandboxes/sbx_x", "", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", resp.StatusCode)
	}
	sandbox := f.create(t, "create")
	f.waitSandbox(t, sandbox.ID)
	resp, _ = request(t, http.MethodGet, f.server.URL+"/sandbox/v1/sandboxes/"+sandbox.ID, "bob-token", "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("other owner status = %d", resp.StatusCode)
	}
}

func TestSubmitAndReadOnlyRejection(t *testing.T) {
	f := newFixture(t)
	sandbox := f.create(t, "create")
	f.waitSandbox(t, sandbox.ID)
	resp, body := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes/"+sandbox.ID+"/operations", "alice-token", "command", model.SubmitOperationRequest{
		Kind: "command", Argv: []string{"echo", "ok"},
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("submit status = %d body=%s", resp.StatusCode, body)
	}
	op := decode[model.Operation](t, body)
	done := f.waitOperation(t, op.ID)
	if done.State != model.OperationSucceeded || done.ExitCode == nil || *done.ExitCode != 0 || done.Stdout != "echo ok" {
		t.Fatalf("operation = %#v", done)
	}

	readOnly, _, err := f.service.Create(t.Context(), model.Principal{Tenant: "tenant", Subject: "alice"}, "read-only", model.CreateSandboxRequest{
		TemplateID: "reference", TemplateVersion: "1", TTLSeconds: 60,
		Capabilities: []string{"files.read"},
		Requirements: model.Controls{Network: "deny", Isolation: "none"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ready := f.waitSandbox(t, readOnly.ID)
	if ready.State != model.SandboxReady {
		t.Fatalf("read-only sandbox state = %s", ready.State)
	}
	resp, _ = request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes/"+readOnly.ID+"/operations", "alice-token", "denied", model.SubmitOperationRequest{Kind: "command", Argv: []string{"echo", "no"}})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read-only submit status = %d", resp.StatusCode)
	}
	if f.provider.Executions() != 1 {
		t.Fatalf("executions = %d, want 1", f.provider.Executions())
	}
}

func TestCrossSandboxIdempotencyConflict(t *testing.T) {
	f := newFixture(t)
	first := f.create(t, "first")
	second := f.create(t, "second")
	f.waitSandbox(t, first.ID)
	f.waitSandbox(t, second.ID)
	resp, body := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes/"+first.ID+"/operations", "alice-token", "shared", model.SubmitOperationRequest{Kind: "command", Argv: []string{"echo", "one"}})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("first submit status = %d body=%s", resp.StatusCode, body)
	}
	resp, body = request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes/"+second.ID+"/operations", "alice-token", "shared", model.SubmitOperationRequest{Kind: "command", Argv: []string{"echo", "one"}})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second submit status = %d body=%s", resp.StatusCode, body)
	}
}

func TestCloseRejectsUnresolvedThenCloses(t *testing.T) {
	f := newFixture(t)
	sandbox := f.create(t, "create")
	f.waitSandbox(t, sandbox.ID)
	gate := make(chan struct{})
	started := f.provider.GateExecution(gate)
	_, body := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes/"+sandbox.ID+"/operations", "alice-token", "command", model.SubmitOperationRequest{Kind: "command", Argv: []string{"sleep"}})
	op := decode[model.Operation](t, body)
	<-started
	resp, _ := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes/"+sandbox.ID+"/close", "alice-token", "close-1", nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("close unresolved status = %d", resp.StatusCode)
	}
	close(gate)
	f.waitOperation(t, op.ID)
	resp, body = request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes/"+sandbox.ID+"/close", "alice-token", "close-2", nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("close status = %d body=%s", resp.StatusCode, body)
	}
	closed := f.waitSandbox(t, sandbox.ID)
	if closed.State != model.SandboxClosed || closed.ClosedAt == nil {
		t.Fatalf("closed = %#v", closed)
	}
	if f.provider.Destroys() != 1 {
		t.Fatalf("destroys = %d, want 1", f.provider.Destroys())
	}
}

func TestInvalidRequests(t *testing.T) {
	f := newFixture(t)
	resp, _ := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes", "alice-token", "missing-key", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("nil body status = %d", resp.StatusCode)
	}
	resp, _ = request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes", "alice-token", "", createRequest())
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing key status = %d", resp.StatusCode)
	}
	bad := createRequest()
	bad.TemplateVersion = "latest"
	resp, _ = request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes", "alice-token", "bad-version", bad)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("mutable version status = %d", resp.StatusCode)
	}
}

func TestCancelCompletedOperationEndpoint(t *testing.T) {
	f := newFixture(t)
	sandbox := f.create(t, "create")
	f.waitSandbox(t, sandbox.ID)
	resp, body := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes/"+sandbox.ID+"/operations", "alice-token", "command", model.SubmitOperationRequest{Kind: "command", Argv: []string{"echo", "done"}})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("submit status = %d body=%s", resp.StatusCode, body)
	}
	op := decode[model.Operation](t, body)
	f.waitOperation(t, op.ID)
	resp, body = request(t, http.MethodPost, f.server.URL+"/sandbox/v1/operations/"+op.ID+"/cancel", "alice-token", "cancel-late", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel status = %d body=%s", resp.StatusCode, body)
	}
	canceled := decode[model.Operation](t, body)
	if canceled.State != model.OperationSucceeded {
		t.Fatalf("canceled = %#v", canceled)
	}
}

func (f *fixture) createWithCapabilities(t *testing.T, key string, capabilities []string) model.Sandbox {
	t.Helper()
	req := createRequest()
	req.Capabilities = capabilities
	resp, body := request(t, http.MethodPost, f.server.URL+"/sandbox/v1/sandboxes", "alice-token", key, req)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create status = %d body=%s", resp.StatusCode, body)
	}
	return decode[model.Sandbox](t, body)
}

func TestFileRoundTripAndVersionConflict(t *testing.T) {
	f := newFixture(t)
	sandbox := f.createWithCapabilities(t, "files", []string{"files.read", "files.write", "files.versioned_write"})
	f.waitSandbox(t, sandbox.ID)
	base := f.server.URL + "/sandbox/v1/sandboxes/" + sandbox.ID
	resp, body := request(t, http.MethodPut, base+"/files?path=note.txt", "alice-token", "", model.WriteFileRequest{ContentBase64: "aGVsbG8="})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("write status = %d body=%s", resp.StatusCode, body)
	}
	entry := decode[model.FileEntry](t, body)
	if entry.Version == "" {
		t.Fatal("missing file version")
	}
	resp, body = request(t, http.MethodGet, base+"/files?path=note.txt", "alice-token", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read status = %d body=%s", resp.StatusCode, body)
	}
	content := decode[model.FileContent](t, body)
	if content.ContentBase64 != "aGVsbG8=" {
		t.Fatalf("content = %#v", content)
	}
	resp, body = request(t, http.MethodGet, base+"/entries?path=", "alice-token", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d body=%s", resp.StatusCode, body)
	}
	list := decode[model.ListEntriesResponse](t, body)
	if len(list.Entries) != 1 || list.Entries[0].Path != "note.txt" {
		t.Fatalf("entries = %#v", list)
	}
	resp, _ = request(t, http.MethodPut, base+"/files?path=note.txt", "alice-token", "", model.WriteFileRequest{ContentBase64: "bmV3", ExpectedVersion: "wrong"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("version conflict status = %d", resp.StatusCode)
	}
	resp, _ = request(t, http.MethodPut, base+"/files?path=note.txt", "alice-token", "", model.WriteFileRequest{ContentBase64: "bmV3", ExpectedVersion: entry.Version})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("versioned write status = %d", resp.StatusCode)
	}
	resp, _ = request(t, http.MethodDelete, base+"/files?path=note.txt", "alice-token", "", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	resp, _ = request(t, http.MethodGet, base+"/files?path=note.txt", "alice-token", "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing read status = %d", resp.StatusCode)
	}
}

func TestFileReadOnlyAndPathEscape(t *testing.T) {
	f := newFixture(t)
	sandbox := f.createWithCapabilities(t, "files-read", []string{"files.read"})
	f.waitSandbox(t, sandbox.ID)
	base := f.server.URL + "/sandbox/v1/sandboxes/" + sandbox.ID
	resp, _ := request(t, http.MethodPut, base+"/files?path=note.txt", "alice-token", "", model.WriteFileRequest{ContentBase64: "eA=="})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read-only write status = %d", resp.StatusCode)
	}
	resp, _ = request(t, http.MethodGet, base+"/files?path=../escape", "alice-token", "", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("escape status = %d", resp.StatusCode)
	}
}

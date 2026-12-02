package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
)

func testPostgres(t *testing.T) *Postgres {
	t.Helper()
	dsn := os.Getenv("KELIVELA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("KELIVELA_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	migration, err := os.ReadFile("../../migrations/0001_init.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx, "TRUNCATE kelivela.idempotency, kelivela.operations, kelivela.sandboxes"); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestPostgresRoundTrip(t *testing.T) {
	store := testPostgres(t)
	ctx := context.Background()
	created := time.Date(2026, 12, 2, 1, 2, 3, 0, time.UTC)
	expires := created.Add(time.Hour)
	closed := created.Add(2 * time.Hour)
	exit := 0
	controls := model.Controls{Network: "deny", Isolation: "none"}
	problem := model.NewError(model.CodeExecutionFailed, "failed")
	sandbox := model.Sandbox{
		ID: "sbx_1", State: model.SandboxClosed, Revision: 4,
		TemplateID: "reference", TemplateVersion: "1",
		CreatedAt: created, ExpiresAt: &expires, ClosedAt: &closed,
		Capabilities: []string{"commands.execute"},
		Limits:       model.Limits{MaxFileBytes: 1024, MaxOutputBytes: 2048, CommandTimeoutMS: 3000},
		Controls:     &controls, RequiredControls: controls,
		Owner:      model.Principal{Tenant: "tenant", Subject: "subject"},
		ProviderID: "provider-1", CreationToken: "create-token", TTLSeconds: 60,
	}
	operation := model.Operation{
		ID: "op_1", SandboxID: sandbox.ID, Kind: "command", State: model.OperationFailed,
		Revision: 3, StopEvidence: "process_exit", ExitCode: &exit,
		Stdout: "out", Stderr: "err", Truncated: true, Error: problem,
		CreatedAt: created, UpdatedAt: closed, Owner: sandbox.Owner,
		ExecutionToken: "exec-token",
		Request: model.StoredCommandRequest{
			SandboxID: sandbox.ID, Argv: []string{"echo", ""}, Dir: "work",
			TimeoutMS: 1000, MaxOutputBytes: 1024,
		},
	}
	record := Idempotency{
		Tenant: "tenant", Subject: "subject", Action: "operation.submit", Key: "key",
		Digest: "digest", ResourceKind: "operation", ResourceID: operation.ID, CreatedAt: created,
	}
	if err := store.Save(ctx, Snapshot{
		Sandboxes: []model.Sandbox{sandbox}, Operations: []model.Operation{operation},
		Idempotency: []Idempotency{record},
	}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Sandboxes) != 1 || len(loaded.Operations) != 1 || len(loaded.Idempotency) != 1 {
		t.Fatalf("loaded counts = %#v", loaded)
	}
	gotSandbox := loaded.Sandboxes[0]
	if gotSandbox.ID != sandbox.ID || gotSandbox.Owner != sandbox.Owner || gotSandbox.State != sandbox.State ||
		gotSandbox.Controls == nil || *gotSandbox.Controls != controls || gotSandbox.RequiredControls != controls ||
		gotSandbox.CreationToken != sandbox.CreationToken {
		t.Fatalf("sandbox = %#v", gotSandbox)
	}
	gotOperation := loaded.Operations[0]
	if gotOperation.State != operation.State || gotOperation.Owner != operation.Owner ||
		gotOperation.Error == nil || gotOperation.Error.Code != problem.Code ||
		gotOperation.ExitCode == nil || *gotOperation.ExitCode != 0 ||
		len(gotOperation.Request.Argv) != 2 || gotOperation.Request.Argv[1] != "" {
		t.Fatalf("operation = %#v", gotOperation)
	}
	gotRecord := loaded.Idempotency[0]
	if gotRecord.Tenant != record.Tenant || gotRecord.Subject != record.Subject ||
		gotRecord.Action != record.Action || gotRecord.Key != record.Key ||
		gotRecord.Digest != record.Digest || gotRecord.ResourceKind != record.ResourceKind ||
		gotRecord.ResourceID != record.ResourceID || !gotRecord.CreatedAt.Equal(record.CreatedAt) {
		t.Fatalf("idempotency = %#v, want %#v", gotRecord, record)
	}

	gotSandbox.State = model.SandboxReady
	gotSandbox.Revision++
	gotSandbox.ClosedAt = nil
	gotOperation.State = model.OperationSucceeded
	gotOperation.Revision++
	gotOperation.Error = nil
	gotOperation.ExitCode = &exit
	if err := store.Save(ctx, Snapshot{
		Sandboxes: []model.Sandbox{gotSandbox}, Operations: []model.Operation{gotOperation},
	}); err != nil {
		t.Fatal(err)
	}
	updated, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Sandboxes[0].State != model.SandboxReady || updated.Sandboxes[0].ClosedAt != nil ||
		updated.Operations[0].State != model.OperationSucceeded || updated.Operations[0].Error != nil {
		t.Fatalf("updated = %#v", updated)
	}
}

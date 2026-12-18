package e2b

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

func responseFrame(t *testing.T, flags byte, payload any) []byte {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, 5+len(raw))
	frame[0] = flags
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(raw)))
	copy(frame[5:], raw)
	return frame
}

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	var file []byte
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/sandboxes":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"sandboxID": "e2b-1", "envdAccessToken": "token",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v2/sandboxes/e2b-1/connect":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"sandboxID": "e2b-1", "envdAccessToken": "token",
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/sandboxes/e2b-1":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/sandboxes/e2b-1":
			http.NotFound(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/process.Process/Start":
			_, _ = w.Write(responseFrame(t, 0, map[string]any{
				"event": map[string]any{"data": map[string]string{"stdout": "b2s="}},
			}))
			_, _ = w.Write(responseFrame(t, 2, map[string]any{
				"event": map[string]any{"end": map[string]any{"exitCode": 0, "exited": true}},
			}))
		case r.Method == http.MethodGet && r.URL.Path == "/files":
			_, _ = w.Write(file)
		case r.Method == http.MethodPost && r.URL.Path == "/files":
			data, _ := io.ReadAll(r.Body)
			file = data
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/filesystem.Filesystem/ListDir":
			_ = json.NewEncoder(w).Encode(map[string]any{"entries": []map[string]any{{
				"name": "note.txt", "path": "note.txt", "type": "FILE_TYPE_FILE", "size": len(file),
			}}})
		case r.Method == http.MethodPost && r.URL.Path == "/filesystem.Filesystem/Remove":
			file = nil
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
}

func testProvider(t *testing.T, server *httptest.Server) *Provider {
	t.Helper()
	p, err := New(Config{
		APIKey: "key", PlatformURL: server.URL, EnvdURL: server.URL,
		DefaultTemplate: "base", Controls: model.Controls{Network: "allow", Isolation: "vm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCreateExecuteFilesAndDestroy(t *testing.T) {
	server := testServer(t)
	defer server.Close()
	p := testProvider(t, server)
	instance, err := p.Create(context.Background(), provider.CreateRequest{
		SandboxID: "sbx", TTLSeconds: 60,
		Requirements: model.Controls{Network: "allow", Isolation: "vm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if instance.ProviderID != "e2b-1" || instance.Controls.Isolation != "vm" {
		t.Fatalf("instance = %#v", instance)
	}
	result, err := p.Execute(context.Background(), provider.ExecRequest{
		ProviderID: "e2b-1", Argv: []string{"echo", "ok"},
	})
	if err != nil || result.ExitCode != 0 || result.Stdout != "ok" {
		t.Fatalf("result = %#v err=%v", result, err)
	}
	if _, err := p.WriteFile(context.Background(), provider.WriteFileRequest{
		ProviderID: "e2b-1", Path: "note.txt", Data: []byte("hello"),
	}); err != nil {
		t.Fatal(err)
	}
	file, err := p.ReadFile(context.Background(), "e2b-1", "note.txt")
	if err != nil || string(file.Data) != "hello" {
		t.Fatalf("file = %#v err=%v", file, err)
	}
	entries, err := p.ListFiles(context.Background(), "e2b-1", "")
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %#v err=%v", entries, err)
	}
	if _, err := p.WriteFile(context.Background(), provider.WriteFileRequest{
		ProviderID: "e2b-1", Path: "note.txt", Data: []byte("x"), ExpectedVersion: "1",
	}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("versioned write error = %v", err)
	}
	if _, err := p.Stop(context.Background(), provider.StopRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := p.Destroy(context.Background(), provider.DestroyRequest{ProviderID: "e2b-1"}); err != nil {
		t.Fatal(err)
	}
}

func TestCreateRejectsUnsupportedControls(t *testing.T) {
	server := testServer(t)
	defer server.Close()
	p := testProvider(t, server)
	_, err := p.Create(context.Background(), provider.CreateRequest{
		Requirements: model.Controls{Network: "deny", Isolation: "vm"},
	})
	if !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("error = %v", err)
	}
}

func TestNewValidatesAPIKey(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected api key error")
	}
}

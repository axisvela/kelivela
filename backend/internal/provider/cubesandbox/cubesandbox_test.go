package cubesandbox

import (
	"context"
	"errors"
	"testing"
	"time"

	cubesandboxsdk "github.com/tencentcloud/CubeSandbox/sdk/go"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

type fakeClient struct {
	sandbox *fakeSandbox
}

func (c *fakeClient) Create(context.Context, cubesandboxsdk.CreateOptions) (sdkSandbox, error) {
	return c.sandbox, nil
}

func (c *fakeClient) Connect(context.Context, string) (sdkSandbox, error) {
	return c.sandbox, nil
}

type fakeSandbox struct {
	files  map[string][]byte
	killed bool
}

func (s *fakeSandbox) ID() string { return "cube-1" }

func (s *fakeSandbox) Run(context.Context, string, string, map[string]string, time.Duration) (*cubesandboxsdk.CommandResult, error) {
	return &cubesandboxsdk.CommandResult{ExitCode: 0, Stdout: "ok"}, nil
}

func (s *fakeSandbox) List(context.Context, string) ([]cubesandboxsdk.FileEntry, error) {
	out := make([]cubesandboxsdk.FileEntry, 0, len(s.files))
	for name, data := range s.files {
		out = append(out, cubesandboxsdk.FileEntry{Path: name, Name: name, Size: int64(len(data))})
	}
	return out, nil
}

func (s *fakeSandbox) Read(_ context.Context, target string) ([]byte, error) {
	data, ok := s.files[target]
	if !ok {
		return nil, provider.ErrNotFound
	}
	return data, nil
}

func (s *fakeSandbox) Write(_ context.Context, target string, data []byte) error {
	if s.files == nil {
		s.files = map[string][]byte{}
	}
	s.files[target] = append([]byte(nil), data...)
	return nil
}

func (s *fakeSandbox) Remove(_ context.Context, target string) error {
	delete(s.files, target)
	return nil
}

func (s *fakeSandbox) Kill(context.Context) error {
	s.killed = true
	return nil
}

func testProvider() (*Provider, *fakeSandbox) {
	sandbox := &fakeSandbox{}
	return &Provider{
		client: &fakeClient{sandbox: sandbox},
		cfg: Config{
			TemplateID: "template",
			Controls:   model.Controls{Network: "allow", Isolation: "container"},
		},
	}, sandbox
}

func TestCreateExecuteFilesAndDestroy(t *testing.T) {
	p, sandbox := testProvider()
	instance, err := p.Create(context.Background(), provider.CreateRequest{
		SandboxID: "sbx", CreationToken: "token", TTLSeconds: 60,
		Requirements: model.Controls{Network: "allow", Isolation: "container"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if instance.ProviderID != "cube-1" || instance.Controls.Isolation != "container" {
		t.Fatalf("instance = %#v", instance)
	}
	result, err := p.Execute(context.Background(), provider.ExecRequest{ProviderID: "cube-1", Argv: []string{"echo", "ok"}})
	if err != nil || result.Stdout != "ok" {
		t.Fatalf("result = %#v err=%v", result, err)
	}
	if _, err := p.WriteFile(context.Background(), provider.WriteFileRequest{ProviderID: "cube-1", Path: "note.txt", Data: []byte("hello")}); err != nil {
		t.Fatal(err)
	}
	file, err := p.ReadFile(context.Background(), "cube-1", "note.txt")
	if err != nil || string(file.Data) != "hello" {
		t.Fatalf("file = %#v err=%v", file, err)
	}
	entries, err := p.ListFiles(context.Background(), "cube-1", "")
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %#v err=%v", entries, err)
	}
	if _, err := p.WriteFile(context.Background(), provider.WriteFileRequest{
		ProviderID: "cube-1", Path: "note.txt", Data: []byte("x"), ExpectedVersion: "1",
	}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("versioned write error = %v", err)
	}
	if _, err := p.Stop(context.Background(), provider.StopRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := p.Destroy(context.Background(), provider.DestroyRequest{ProviderID: "cube-1"}); err != nil {
		t.Fatal(err)
	}
	if !sandbox.killed {
		t.Fatal("sandbox not killed")
	}
}

func TestCreateRejectsUnsupportedControls(t *testing.T) {
	p, _ := testProvider()
	_, err := p.Create(context.Background(), provider.CreateRequest{
		Requirements: model.Controls{Network: "deny", Isolation: "container"},
	})
	if !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("error = %v", err)
	}
}

func TestNewValidatesConfig(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected api url error")
	}
	if _, err := New(Config{APIURL: "https://example.com"}); err == nil {
		t.Fatal("expected template id error")
	}
}

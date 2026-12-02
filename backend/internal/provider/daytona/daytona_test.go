package daytona

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/daytona/clients/sdk-go/pkg/types"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

type fakeClient struct {
	sandbox *fakeSandbox
}

func (c *fakeClient) Create(context.Context, any) (sdkSandbox, error) {
	return c.sandbox, nil
}

func (c *fakeClient) Get(context.Context, string) (sdkSandbox, error) {
	return c.sandbox, nil
}

type fakeSandbox struct {
	files   map[string][]byte
	deleted bool
}

func (s *fakeSandbox) ID() string { return "daytona-1" }

func (s *fakeSandbox) ExecuteCommand(context.Context, string, string, map[string]string, time.Duration) (*types.ExecuteResponse, error) {
	return &types.ExecuteResponse{ExitCode: 0, Result: "ok"}, nil
}

func (s *fakeSandbox) UploadFile(_ context.Context, source io.Reader, target string) error {
	if s.files == nil {
		s.files = map[string][]byte{}
	}
	data, err := io.ReadAll(source)
	if err != nil {
		return err
	}
	s.files[target] = data
	return nil
}

func (s *fakeSandbox) DownloadFile(_ context.Context, target string) ([]byte, error) {
	data, ok := s.files[target]
	if !ok {
		return nil, provider.ErrNotFound
	}
	return data, nil
}

func (s *fakeSandbox) ListFiles(context.Context, string) ([]*types.FileInfo, error) {
	out := make([]*types.FileInfo, 0, len(s.files))
	for name, data := range s.files {
		out = append(out, &types.FileInfo{Path: name, Name: name, Size: int64(len(data))})
	}
	return out, nil
}

func (s *fakeSandbox) DeleteFile(_ context.Context, target string, recursive bool) error {
	delete(s.files, target)
	return nil
}

func (s *fakeSandbox) Delete(context.Context) error {
	s.deleted = true
	return nil
}

func testProvider() (*Provider, *fakeSandbox) {
	sandbox := &fakeSandbox{}
	return &Provider{
		client: &fakeClient{sandbox: sandbox},
		cfg: Config{
			DefaultImage: "image",
			Controls:     model.Controls{Network: "allow", Isolation: "container"},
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
	if instance.ProviderID != "daytona-1" || instance.Controls.Isolation != "container" {
		t.Fatalf("instance = %#v", instance)
	}
	result, err := p.Execute(context.Background(), provider.ExecRequest{ProviderID: "daytona-1", Argv: []string{"echo", "ok"}})
	if err != nil || result.Stdout != "ok" {
		t.Fatalf("result = %#v err=%v", result, err)
	}
	if _, err := p.WriteFile(context.Background(), provider.WriteFileRequest{ProviderID: "daytona-1", Path: "note.txt", Data: []byte("hello")}); err != nil {
		t.Fatal(err)
	}
	file, err := p.ReadFile(context.Background(), "daytona-1", "note.txt")
	if err != nil || string(file.Data) != "hello" {
		t.Fatalf("file = %#v err=%v", file, err)
	}
	entries, err := p.ListFiles(context.Background(), "daytona-1", "")
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %#v err=%v", entries, err)
	}
	if _, err := p.WriteFile(context.Background(), provider.WriteFileRequest{
		ProviderID: "daytona-1", Path: "note.txt", Data: []byte("x"), ExpectedVersion: "1",
	}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("versioned write error = %v", err)
	}
	if _, err := p.Stop(context.Background(), provider.StopRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := p.Destroy(context.Background(), provider.DestroyRequest{ProviderID: "daytona-1"}); err != nil {
		t.Fatal(err)
	}
	if !sandbox.deleted {
		t.Fatal("sandbox not deleted")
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
		t.Fatal("expected api key error")
	}
	if _, err := New(Config{APIKey: "key"}); err == nil {
		t.Fatal("expected image error")
	}
}

func TestShellJoinQuotesArguments(t *testing.T) {
	if got := shellJoin([]string{"echo", "a b", "it's"}); got != "'echo' 'a b' 'it'\\''s'" {
		t.Fatalf("shellJoin = %q", got)
	}
}

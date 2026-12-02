package opensandbox

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	opensandboxsdk "github.com/alibaba/OpenSandbox/sdks/sandbox/go"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

type fakeClient struct {
	sandbox *fakeSandbox
}

func (c *fakeClient) Create(context.Context, opensandboxsdk.SandboxCreateOptions) (sdkSandbox, error) {
	return c.sandbox, nil
}

func (c *fakeClient) Connect(context.Context, string) (sdkSandbox, error) {
	return c.sandbox, nil
}

type fakeSandbox struct {
	files  map[string][]byte
	killed bool
}

func (s *fakeSandbox) ID() string { return "box-1" }

func (s *fakeSandbox) RunCommand(_ context.Context, req opensandboxsdk.RunCommandRequest) (*opensandboxsdk.Execution, error) {
	exit := 0
	return &opensandboxsdk.Execution{
		Stdout:   []opensandboxsdk.OutputMessage{{Text: req.Command}},
		Complete: &opensandboxsdk.ExecutionComplete{},
		ExitCode: &exit,
	}, nil
}

func (s *fakeSandbox) ListDirectory(context.Context, string) ([]opensandboxsdk.FileInfo, error) {
	out := make([]opensandboxsdk.FileInfo, 0, len(s.files))
	for name, data := range s.files {
		out = append(out, opensandboxsdk.FileInfo{Path: name, Type: "file", Size: int64(len(data))})
	}
	return out, nil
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

func (s *fakeSandbox) DownloadFile(_ context.Context, target string) (io.ReadCloser, error) {
	data, ok := s.files[target]
	if !ok {
		return nil, provider.ErrNotFound
	}
	return io.NopCloser(strings.NewReader(string(data))), nil
}

func (s *fakeSandbox) DeleteDirectory(_ context.Context, target string) error {
	for name := range s.files {
		if strings.HasPrefix(name, target+"/") {
			delete(s.files, name)
		}
	}
	return nil
}

func (s *fakeSandbox) DeleteFiles(_ context.Context, targets []string) error {
	for _, target := range targets {
		delete(s.files, target)
	}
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
			DefaultImage: "image:test",
			Controls:     model.Controls{Network: "allow", Isolation: "container"},
		},
	}, sandbox
}

func TestCreateAndExecute(t *testing.T) {
	p, sandbox := testProvider()
	instance, err := p.Create(context.Background(), provider.CreateRequest{
		SandboxID: "sbx", CreationToken: "token", TTLSeconds: 60,
		Requirements: model.Controls{Network: "allow", Isolation: "container"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if instance.ProviderID != "box-1" || instance.Controls.Network != "allow" {
		t.Fatalf("instance = %#v", instance)
	}
	result, err := p.Execute(context.Background(), provider.ExecRequest{
		ProviderID: "box-1", Argv: []string{"echo", "ok"}, Timeout: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || result.Stdout != "'echo' 'ok'" {
		t.Fatalf("result = %#v", result)
	}
	if _, err := p.Stop(context.Background(), provider.StopRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := p.Destroy(context.Background(), provider.DestroyRequest{ProviderID: "box-1"}); err != nil {
		t.Fatal(err)
	}
	if !sandbox.killed {
		t.Fatal("sandbox was not killed")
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

func TestFiles(t *testing.T) {
	p, _ := testProvider()
	if _, err := p.WriteFile(context.Background(), provider.WriteFileRequest{
		ProviderID: "box-1", Path: "note.txt", Data: []byte("hello"),
	}); err != nil {
		t.Fatal(err)
	}
	file, err := p.ReadFile(context.Background(), "box-1", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(file.Data) != "hello" {
		t.Fatalf("file = %#v", file)
	}
	entries, err := p.ListFiles(context.Background(), "box-1", "")
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %#v err=%v", entries, err)
	}
	if _, err := p.WriteFile(context.Background(), provider.WriteFileRequest{
		ProviderID: "box-1", Path: "note.txt", Data: []byte("x"), ExpectedVersion: "1",
	}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("versioned write error = %v", err)
	}
	deleted, err := p.DeleteFile(context.Background(), "box-1", "note.txt", false)
	if err != nil || !deleted {
		t.Fatalf("deleted = %v err=%v", deleted, err)
	}
}

func TestNewValidatesConfig(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected domain error")
	}
	if _, err := New(Config{Domain: "example.com"}); err == nil {
		t.Fatal("expected image error")
	}
}

package opensandbox

import (
	"context"
	"io"
	"path"

	opensandboxsdk "github.com/alibaba/OpenSandbox/sdks/sandbox/go"
)

type sdkClient interface {
	Create(ctx context.Context, options opensandboxsdk.SandboxCreateOptions) (sdkSandbox, error)
	Connect(ctx context.Context, id string) (sdkSandbox, error)
}

type sdkSandbox interface {
	ID() string
	RunCommand(ctx context.Context, request opensandboxsdk.RunCommandRequest) (*opensandboxsdk.Execution, error)
	ListDirectory(ctx context.Context, target string) ([]opensandboxsdk.FileInfo, error)
	UploadFile(ctx context.Context, source io.Reader, target string) error
	DownloadFile(ctx context.Context, target string) (io.ReadCloser, error)
	DeleteDirectory(ctx context.Context, target string) error
	DeleteFiles(ctx context.Context, targets []string) error
	Kill(ctx context.Context) error
}

type realClient struct {
	config opensandboxsdk.ConnectionConfig
}

func (c *realClient) Create(ctx context.Context, options opensandboxsdk.SandboxCreateOptions) (sdkSandbox, error) {
	sandbox, err := opensandboxsdk.CreateSandbox(ctx, c.config, options)
	if err != nil {
		return nil, err
	}
	return realSandbox{sandbox: sandbox}, nil
}

func (c *realClient) Connect(ctx context.Context, id string) (sdkSandbox, error) {
	sandbox, err := opensandboxsdk.ConnectSandbox(ctx, c.config, id)
	if err != nil {
		return nil, err
	}
	return realSandbox{sandbox: sandbox}, nil
}

type realSandbox struct {
	sandbox *opensandboxsdk.Sandbox
}

func (s realSandbox) ID() string { return s.sandbox.ID() }

func (s realSandbox) RunCommand(ctx context.Context, request opensandboxsdk.RunCommandRequest) (*opensandboxsdk.Execution, error) {
	return runBounded(ctx, s.sandbox, request)
}

func (s realSandbox) ListDirectory(ctx context.Context, target string) ([]opensandboxsdk.FileInfo, error) {
	return s.sandbox.ListDirectory(ctx, target)
}

func (s realSandbox) UploadFile(ctx context.Context, source io.Reader, target string) error {
	return s.sandbox.UploadFile(ctx, source, opensandboxsdk.UploadFileOptions{
		FileName: path.Base(target),
		Metadata: opensandboxsdk.FileMetadata{Path: target},
	})
}

func (s realSandbox) DownloadFile(ctx context.Context, target string) (io.ReadCloser, error) {
	return s.sandbox.DownloadFile(ctx, target, "", opensandboxsdk.DownloadFileOptions{})
}

func (s realSandbox) DeleteDirectory(ctx context.Context, target string) error {
	return s.sandbox.DeleteDirectory(ctx, target)
}

func (s realSandbox) DeleteFiles(ctx context.Context, targets []string) error {
	return s.sandbox.DeleteFiles(ctx, targets)
}

func (s realSandbox) Kill(ctx context.Context) error {
	return s.sandbox.Kill(ctx)
}

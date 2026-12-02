package daytona

import (
	"context"
	"io"
	"time"

	daytonasdk "github.com/daytona/clients/sdk-go/pkg/daytona"
	"github.com/daytona/clients/sdk-go/pkg/options"
	"github.com/daytona/clients/sdk-go/pkg/types"
)

type sdkClient interface {
	Create(ctx context.Context, params any) (sdkSandbox, error)
	Get(ctx context.Context, id string) (sdkSandbox, error)
}

type sdkSandbox interface {
	ID() string
	ExecuteCommand(ctx context.Context, command, cwd string, env map[string]string, timeout time.Duration) (*types.ExecuteResponse, error)
	UploadFile(ctx context.Context, source io.Reader, target string) error
	DownloadFile(ctx context.Context, target string) ([]byte, error)
	ListFiles(ctx context.Context, target string) ([]*types.FileInfo, error)
	DeleteFile(ctx context.Context, target string, recursive bool) error
	Delete(ctx context.Context) error
}

type realClient struct {
	client *daytonasdk.Client
}

func (c *realClient) Create(ctx context.Context, params any) (sdkSandbox, error) {
	sandbox, err := c.client.Create(ctx, params, options.WithWaitForStart(true))
	if err != nil {
		return nil, err
	}
	return realSandbox{sandbox: sandbox}, nil
}

func (c *realClient) Get(ctx context.Context, id string) (sdkSandbox, error) {
	sandbox, err := c.client.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return realSandbox{sandbox: sandbox}, nil
}

type realSandbox struct {
	sandbox *daytonasdk.Sandbox
}

func (s realSandbox) ID() string { return s.sandbox.ID }

func (s realSandbox) ExecuteCommand(ctx context.Context, command, cwd string, env map[string]string, timeout time.Duration) (*types.ExecuteResponse, error) {
	var opts []func(*options.ExecuteCommand)
	if cwd != "" {
		opts = append(opts, options.WithCwd(cwd))
	}
	if len(env) > 0 {
		opts = append(opts, options.WithCommandEnv(env))
	}
	if timeout > 0 {
		opts = append(opts, options.WithExecuteTimeout(timeout))
	}
	return s.sandbox.Process.ExecuteCommand(ctx, command, opts...)
}

func (s realSandbox) UploadFile(ctx context.Context, source io.Reader, target string) error {
	return s.sandbox.FileSystem.UploadFileStream(ctx, source, target)
}

func (s realSandbox) DownloadFile(ctx context.Context, target string) ([]byte, error) {
	return s.sandbox.FileSystem.DownloadFile(ctx, target, nil)
}

func (s realSandbox) ListFiles(ctx context.Context, target string) ([]*types.FileInfo, error) {
	return s.sandbox.FileSystem.ListFiles(ctx, target, options.WithDepth(1))
}

func (s realSandbox) DeleteFile(ctx context.Context, target string, recursive bool) error {
	return s.sandbox.FileSystem.DeleteFile(ctx, target, recursive)
}

func (s realSandbox) Delete(ctx context.Context) error {
	return s.sandbox.Delete(ctx)
}

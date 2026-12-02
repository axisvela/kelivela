package cubesandbox

import (
	"context"
	"time"

	cubesandboxsdk "github.com/tencentcloud/CubeSandbox/sdk/go"
)

type sdkClient interface {
	Create(ctx context.Context, options cubesandboxsdk.CreateOptions) (sdkSandbox, error)
	Connect(ctx context.Context, id string) (sdkSandbox, error)
}

type sdkSandbox interface {
	ID() string
	Run(ctx context.Context, command, cwd string, env map[string]string, timeout time.Duration) (*cubesandboxsdk.CommandResult, error)
	List(ctx context.Context, path string) ([]cubesandboxsdk.FileEntry, error)
	Read(ctx context.Context, path string) ([]byte, error)
	Write(ctx context.Context, path string, data []byte) error
	Remove(ctx context.Context, path string) error
	Kill(ctx context.Context) error
}

type realClient struct {
	client *cubesandboxsdk.Client
}

func (c *realClient) Create(ctx context.Context, options cubesandboxsdk.CreateOptions) (sdkSandbox, error) {
	sandbox, err := c.client.Create(ctx, options)
	if err != nil {
		return nil, err
	}
	return realSandbox{sandbox: sandbox}, nil
}

func (c *realClient) Connect(ctx context.Context, id string) (sdkSandbox, error) {
	sandbox, err := c.client.Connect(ctx, id)
	if err != nil {
		return nil, err
	}
	return realSandbox{sandbox: sandbox}, nil
}

type realSandbox struct {
	sandbox *cubesandboxsdk.Sandbox
}

func (s realSandbox) ID() string { return s.sandbox.SandboxID }

func (s realSandbox) Run(ctx context.Context, command, cwd string, env map[string]string, timeout time.Duration) (*cubesandboxsdk.CommandResult, error) {
	return s.sandbox.Commands().Run(ctx, command, cubesandboxsdk.CommandOptions{Cwd: cwd, Envs: env, Timeout: timeout})
}

func (s realSandbox) List(ctx context.Context, target string) ([]cubesandboxsdk.FileEntry, error) {
	return s.sandbox.Files().List(ctx, target)
}

func (s realSandbox) Read(ctx context.Context, target string) ([]byte, error) {
	text, err := s.sandbox.Files().Read(ctx, target)
	if err != nil {
		return nil, err
	}
	return []byte(text), nil
}

func (s realSandbox) Write(ctx context.Context, target string, data []byte) error {
	return s.sandbox.Files().Write(ctx, target, data)
}

func (s realSandbox) Remove(ctx context.Context, target string) error {
	return s.sandbox.Files().Remove(ctx, target)
}

func (s realSandbox) Kill(ctx context.Context) error {
	return s.sandbox.Kill(ctx)
}

package provider

import (
	"context"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
)

type CreateRequest struct {
	SandboxID       string
	CreationToken   string
	TemplateID      string
	TemplateVersion string
	Capabilities    []string
	Requirements    model.Controls
	TTLSeconds      int64
}

type Instance struct {
	ProviderID string
	Controls   model.Controls
}

type ExecRequest struct {
	SandboxID      string
	ProviderID     string
	OperationID    string
	ExecutionToken string
	Argv           []string
	Dir            string
	Timeout        time.Duration
	MaxOutputBytes int64
}

type ExecResult struct {
	ExitCode  int
	Stdout    string
	Stderr    string
	Truncated bool
}

type StopRequest struct {
	SandboxID      string
	ProviderID     string
	OperationID    string
	ExecutionToken string
	StopToken      string
}

type StopResult struct {
	Confirmed bool
	Evidence  string
}

type DestroyRequest struct {
	SandboxID    string
	ProviderID   string
	DestroyToken string
}

type Lifecycle interface {
	Create(ctx context.Context, req CreateRequest) (Instance, error)
	Destroy(ctx context.Context, req DestroyRequest) error
}

type Executor interface {
	Execute(ctx context.Context, req ExecRequest) (ExecResult, error)
	Stop(ctx context.Context, req StopRequest) (StopResult, error)
}

type Provider interface {
	Lifecycle
	Executor
}

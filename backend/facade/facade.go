package facade

import (
	"context"

	"github.com/axisvela/kelivela/backend/internal/core"
	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

type Principal = model.Principal
type Controls = model.Controls
type Limits = model.Limits
type Template = model.Template
type Sandbox = model.Sandbox
type Operation = model.Operation
type CreateRequest = model.CreateSandboxRequest
type SubmitRequest = model.SubmitOperationRequest
type Info = model.Info
type Error = model.Error
type ErrorCode = model.ErrorCode
type Provider = provider.Provider
type Executor = provider.Executor
type Lifecycle = provider.Lifecycle
type CreateRequestProvider = provider.CreateRequest
type Instance = provider.Instance
type ExecRequest = provider.ExecRequest
type ExecResult = provider.ExecResult
type StopRequest = provider.StopRequest
type StopResult = provider.StopResult
type DestroyRequest = provider.DestroyRequest

const (
	ProtocolVersion           = model.ProtocolVersion
	CodeInvalidArgument       = model.CodeInvalidArgument
	CodeUnauthenticated       = model.CodeUnauthenticated
	CodePermissionDenied      = model.CodePermissionDenied
	CodeNotFound              = model.CodeNotFound
	CodeConflict              = model.CodeConflict
	CodeCapabilityUnsupported = model.CodeCapabilityUnsupported
	CodeResourceExhausted     = model.CodeResourceExhausted
	CodeUnavailable           = model.CodeUnavailable
	CodeDeadlineExceeded      = model.CodeDeadlineExceeded
	CodeOutcomeUnknown        = model.CodeOutcomeUnknown
	CodeExecutionFailed       = model.CodeExecutionFailed
)

type Service struct {
	inner *core.Service
}

func New(p Provider, templates []Template) *Service {
	return &Service{inner: core.New(p, templates)}
}

func (s *Service) Info() Info {
	return s.inner.Info()
}

func (s *Service) Create(ctx context.Context, p Principal, key string, req CreateRequest) (Sandbox, bool, error) {
	return s.inner.Create(ctx, p, key, req)
}

func (s *Service) GetSandbox(ctx context.Context, p Principal, sandboxID string) (Sandbox, error) {
	return s.inner.GetSandbox(ctx, p, sandboxID)
}

func (s *Service) AttachSandbox(ctx context.Context, p Principal, sandboxID string) (Sandbox, error) {
	return s.inner.AttachSandbox(ctx, p, sandboxID)
}

func (s *Service) Close(ctx context.Context, p Principal, sandboxID, key string) (Sandbox, bool, error) {
	return s.inner.Close(ctx, p, sandboxID, key)
}

func (s *Service) Submit(ctx context.Context, p Principal, sandboxID, key string, req SubmitRequest) (Operation, bool, error) {
	return s.inner.Submit(ctx, p, sandboxID, key, req)
}

func (s *Service) GetOperation(ctx context.Context, p Principal, operationID string) (Operation, error) {
	return s.inner.GetOperation(ctx, p, operationID)
}

func (s *Service) Wait() {
	s.inner.Wait()
}

package model

import "time"

const ProtocolVersion = "0.1.0"

type Principal struct {
	Tenant  string
	Subject string
}

type Controls struct {
	Network   string `json:"network"`
	Isolation string `json:"isolation"`
}

type Limits struct {
	MaxFileBytes     int64 `json:"maxFileBytes"`
	MaxOutputBytes   int64 `json:"maxOutputBytes"`
	CommandTimeoutMS int64 `json:"commandTimeoutMs"`
}

type Template struct {
	ID           string
	Version      string
	Controls     Controls
	Capabilities map[string]bool
	Limits       Limits
}

type SandboxState string

const (
	SandboxCreating       SandboxState = "creating"
	SandboxReady          SandboxState = "ready"
	SandboxClosing        SandboxState = "closing"
	SandboxClosed         SandboxState = "closed"
	SandboxExpired        SandboxState = "expired"
	SandboxFailed         SandboxState = "failed"
	SandboxCleanupUnknown SandboxState = "cleanup_unknown"
)

type OperationState string

const (
	OperationQueued          OperationState = "queued"
	OperationRunning         OperationState = "running"
	OperationCancelRequested OperationState = "cancel_requested"
	OperationSucceeded       OperationState = "succeeded"
	OperationFailed          OperationState = "failed"
	OperationCanceled        OperationState = "canceled"
	OperationOutcomeUnknown  OperationState = "outcome_unknown"
)

func (s OperationState) Terminal() bool {
	switch s {
	case OperationSucceeded, OperationFailed, OperationCanceled:
		return true
	default:
		return false
	}
}

func (s OperationState) Unresolved() bool {
	return !s.Terminal()
}

func (s SandboxState) Usable() bool {
	return s == SandboxReady
}

type Sandbox struct {
	ID               string       `json:"id"`
	State            SandboxState `json:"state"`
	Revision         int64        `json:"revision"`
	TemplateID       string       `json:"templateId"`
	TemplateVersion  string       `json:"templateVersion"`
	CreatedAt        time.Time    `json:"createdAt"`
	ExpiresAt        *time.Time   `json:"expiresAt,omitempty"`
	ClosedAt         *time.Time   `json:"closedAt,omitempty"`
	Capabilities     []string     `json:"capabilities"`
	Limits           Limits       `json:"limits"`
	Controls         *Controls    `json:"controls,omitempty"`
	Error            *Error       `json:"error,omitempty"`
	Owner            Principal    `json:"-"`
	ProviderID       string       `json:"-"`
	CreationToken    string       `json:"-"`
	TTLSeconds       int64        `json:"-"`
	RequiredControls Controls     `json:"-"`
}

type Operation struct {
	ID             string               `json:"id"`
	SandboxID      string               `json:"sandboxId"`
	Kind           string               `json:"kind"`
	State          OperationState       `json:"state"`
	Revision       int64                `json:"revision"`
	StopEvidence   string               `json:"stopEvidence,omitempty"`
	ExitCode       *int                 `json:"exitCode,omitempty"`
	Stdout         string               `json:"stdout,omitempty"`
	Stderr         string               `json:"stderr,omitempty"`
	Truncated      bool                 `json:"truncated,omitempty"`
	Error          *Error               `json:"error,omitempty"`
	CreatedAt      time.Time            `json:"createdAt"`
	UpdatedAt      time.Time            `json:"updatedAt"`
	Owner          Principal            `json:"-"`
	ExecutionToken string               `json:"-"`
	Request        StoredCommandRequest `json:"-"`
}

type CreateSandboxRequest struct {
	TemplateID      string   `json:"templateId"`
	TemplateVersion string   `json:"templateVersion"`
	TTLSeconds      int64    `json:"ttlSeconds"`
	Capabilities    []string `json:"capabilities"`
	Requirements    Controls `json:"requirements"`
}

type SubmitOperationRequest struct {
	Kind           string   `json:"kind"`
	Argv           []string `json:"argv"`
	Dir            string   `json:"dir,omitempty"`
	TimeoutMS      int64    `json:"timeoutMs,omitempty"`
	MaxOutputBytes int64    `json:"maxOutputBytes,omitempty"`
}

type Info struct {
	ProtocolVersion string   `json:"protocolVersion"`
	Capabilities    []string `json:"capabilities"`
}

func CloneSandbox(in Sandbox) Sandbox {
	out := in
	out.Capabilities = append([]string(nil), in.Capabilities...)
	if in.ExpiresAt != nil {
		value := *in.ExpiresAt
		out.ExpiresAt = &value
	}
	if in.ClosedAt != nil {
		value := *in.ClosedAt
		out.ClosedAt = &value
	}
	if in.Controls != nil {
		value := *in.Controls
		out.Controls = &value
	}
	if in.Error != nil {
		value := *in.Error
		out.Error = &value
	}
	return out
}

func CloneOperation(in Operation) Operation {
	out := in
	if in.ExitCode != nil {
		value := *in.ExitCode
		out.ExitCode = &value
	}
	if in.Error != nil {
		value := *in.Error
		out.Error = &value
	}
	return out
}

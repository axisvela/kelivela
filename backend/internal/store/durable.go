package store

import (
	"context"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
)

type Idempotency struct {
	Tenant       string
	Subject      string
	Action       string
	Key          string
	Digest       string
	ResourceKind string
	ResourceID   string
	CreatedAt    time.Time
}

type Snapshot struct {
	Sandboxes   []model.Sandbox
	Operations  []model.Operation
	Idempotency []Idempotency
}

type Backend interface {
	Load(ctx context.Context) (Snapshot, error)
	Save(ctx context.Context, snapshot Snapshot) error
}

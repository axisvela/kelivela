package store

import (
	"github.com/axisvela/kelivela/backend/internal/model"
)

type IdempotencyRecord struct {
	Digest       string
	ResourceKind string
	ResourceID   string
}

type Memory struct {
	Sandboxes   map[string]*model.Sandbox
	Operations  map[string]*model.Operation
	Idempotency map[string]IdempotencyRecord
}

func NewMemory() *Memory {
	return &Memory{
		Sandboxes:   map[string]*model.Sandbox{},
		Operations:  map[string]*model.Operation{},
		Idempotency: map[string]IdempotencyRecord{},
	}
}

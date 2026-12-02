package facade_test

import (
	"context"
	"testing"

	"github.com/axisvela/kelivela/backend/facade"
	"github.com/axisvela/kelivela/backend/internal/testprovider"
)

func TestFacadeSmoke(t *testing.T) {
	ref := &testprovider.Reference{}
	service := facade.New(ref, []facade.Template{{
		ID:       "reference",
		Version:  "1",
		Controls: facade.Controls{Network: "deny", Isolation: "none"},
		Capabilities: map[string]bool{
			"commands.execute": true,
		},
		Limits: facade.Limits{MaxFileBytes: 1024, MaxOutputBytes: 1024, CommandTimeoutMS: 1000},
	}})
	principal := facade.Principal{Tenant: "tenant", Subject: "subject"}
	sandbox, _, err := service.Create(context.Background(), principal, "create", facade.CreateRequest{
		TemplateID: "reference", TemplateVersion: "1", TTLSeconds: 60,
		Capabilities: []string{"commands.execute"},
		Requirements: facade.Controls{Network: "deny", Isolation: "none"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sandbox.ID == "" {
		t.Fatal("empty facade sandbox id")
	}
	service.Wait()
}

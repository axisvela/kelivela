package config

import (
	"testing"

	"github.com/axisvela/kelivela/backend/internal/model"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func validEnv() map[string]string {
	return map[string]string{
		"KELIVELA_DATABASE_URL": "postgres://example/db",
		"KELIVELA_PROVIDER":     "reference",
		"KELIVELA_DEV":          "1",
		"KELIVELA_AUTH_TOKENS":  "token-a=tenant:alice",
	}
}

func TestLoadValidDevConfig(t *testing.T) {
	cfg, err := Load(env(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != defaultListenAddr || cfg.Provider != "reference" || !cfg.Dev {
		t.Fatalf("config = %#v", cfg)
	}
	if cfg.Auth["token-a"] != (model.Principal{Tenant: "tenant", Subject: "alice"}) {
		t.Fatalf("auth = %#v", cfg.Auth)
	}
}

func TestLoadRejectsMissingDatabase(t *testing.T) {
	values := validEnv()
	delete(values, "KELIVELA_DATABASE_URL")
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected missing database error")
	}
}

func TestLoadRejectsReferenceOutsideDev(t *testing.T) {
	values := validEnv()
	delete(values, "KELIVELA_DEV")
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected dev guard error")
	}
}

func TestLoadRejectsUnknownProvider(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "unknown"
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected provider error")
	}
}

func TestLoadRejectsMissingAuth(t *testing.T) {
	values := validEnv()
	delete(values, "KELIVELA_AUTH_TOKENS")
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected auth error")
	}
}

func TestLoadRejectsMalformedAuth(t *testing.T) {
	values := validEnv()
	values["KELIVELA_AUTH_TOKENS"] = "token-without-structure"
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected auth parse error")
	}
}

func TestLoadMultipleTokens(t *testing.T) {
	values := validEnv()
	values["KELIVELA_AUTH_TOKENS"] = "a=tenant:alice,b=tenant:bob"
	cfg, err := Load(env(values))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Auth) != 2 || cfg.Auth["b"].Subject != "bob" {
		t.Fatalf("auth = %#v", cfg.Auth)
	}
}

func TestLoadOpenSandboxProvider(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "opensandbox"
	values["KELIVELA_OPENSANDBOX_DOMAIN"] = "sandbox.example.com"
	values["KELIVELA_OPENSANDBOX_IMAGE"] = "python:3"
	delete(values, "KELIVELA_DEV")
	cfg, err := Load(env(values))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OpenSandboxProtocol != "https" || cfg.OpenSandboxImage != "python:3" {
		t.Fatalf("config = %#v", cfg)
	}
}

func TestLoadOpenSandboxRequiresDomainAndImage(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "opensandbox"
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected missing domain/image error")
	}
}

func TestLoadCubeSandboxProvider(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "cubesandbox"
	values["KELIVELA_CUBESANDBOX_API_URL"] = "https://cube.example.com"
	values["KELIVELA_CUBESANDBOX_TEMPLATE_ID"] = "template"
	delete(values, "KELIVELA_DEV")
	cfg, err := Load(env(values))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CubeSandboxTemplateID != "template" {
		t.Fatalf("config = %#v", cfg)
	}
}

func TestLoadCubeSandboxRequiresURLAndTemplate(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "cubesandbox"
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected missing cube settings error")
	}
}

func TestLoadDaytonaProvider(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "daytona"
	values["KELIVELA_DAYTONA_API_KEY"] = "key"
	values["KELIVELA_DAYTONA_IMAGE"] = "image"
	delete(values, "KELIVELA_DEV")
	cfg, err := Load(env(values))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DaytonaImage != "image" {
		t.Fatalf("config = %#v", cfg)
	}
}

func TestLoadDaytonaRequiresKeyAndImage(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "daytona"
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected missing daytona settings error")
	}
}

func TestLoadE2BProvider(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "e2b"
	values["KELIVELA_E2B_API_KEY"] = "key"
	delete(values, "KELIVELA_DEV")
	cfg, err := Load(env(values))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.E2BAPIKey != "key" {
		t.Fatalf("config = %#v", cfg)
	}
}

func TestLoadE2BRequiresAPIKey(t *testing.T) {
	values := validEnv()
	values["KELIVELA_PROVIDER"] = "e2b"
	if _, err := Load(env(values)); err == nil {
		t.Fatal("expected missing e2b key error")
	}
}

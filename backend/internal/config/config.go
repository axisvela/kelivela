package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/axisvela/kelivela/backend/internal/model"
)

const defaultListenAddr = "127.0.0.1:8080"

type Config struct {
	ListenAddr  string
	DatabaseURL string
	Provider    string
	Dev         bool
	Auth        map[string]model.Principal

	OpenSandboxDomain      string
	OpenSandboxProtocol    string
	OpenSandboxAPIKey      string
	OpenSandboxAuthHeader  string
	OpenSandboxImage       string
	OpenSandboxServerProxy bool

	CubeSandboxAPIURL     string
	CubeSandboxAPIKey     string
	CubeSandboxTemplateID string

	DaytonaAPIKey       string
	DaytonaAPIURL       string
	DaytonaTarget       string
	DaytonaOrganization string
	DaytonaImage        string
}

func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		ListenAddr:  strings.TrimSpace(getenv("KELIVELA_LISTEN_ADDR")),
		DatabaseURL: strings.TrimSpace(getenv("KELIVELA_DATABASE_URL")),
		Provider:    strings.TrimSpace(getenv("KELIVELA_PROVIDER")),
		Dev:         getenv("KELIVELA_DEV") == "1",

		OpenSandboxDomain:      strings.TrimSpace(getenv("KELIVELA_OPENSANDBOX_DOMAIN")),
		OpenSandboxProtocol:    strings.TrimSpace(getenv("KELIVELA_OPENSANDBOX_PROTOCOL")),
		OpenSandboxAPIKey:      strings.TrimSpace(getenv("KELIVELA_OPENSANDBOX_API_KEY")),
		OpenSandboxAuthHeader:  strings.TrimSpace(getenv("KELIVELA_OPENSANDBOX_AUTH_HEADER")),
		OpenSandboxImage:       strings.TrimSpace(getenv("KELIVELA_OPENSANDBOX_IMAGE")),
		OpenSandboxServerProxy: getenv("KELIVELA_OPENSANDBOX_SERVER_PROXY") == "1",

		CubeSandboxAPIURL:     strings.TrimSpace(getenv("KELIVELA_CUBESANDBOX_API_URL")),
		CubeSandboxAPIKey:     strings.TrimSpace(getenv("KELIVELA_CUBESANDBOX_API_KEY")),
		CubeSandboxTemplateID: strings.TrimSpace(getenv("KELIVELA_CUBESANDBOX_TEMPLATE_ID")),

		DaytonaAPIKey:       strings.TrimSpace(getenv("KELIVELA_DAYTONA_API_KEY")),
		DaytonaAPIURL:       strings.TrimSpace(getenv("KELIVELA_DAYTONA_API_URL")),
		DaytonaTarget:       strings.TrimSpace(getenv("KELIVELA_DAYTONA_TARGET")),
		DaytonaOrganization: strings.TrimSpace(getenv("KELIVELA_DAYTONA_ORGANIZATION")),
		DaytonaImage:        strings.TrimSpace(getenv("KELIVELA_DAYTONA_IMAGE")),
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = defaultListenAddr
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("KELIVELA_DATABASE_URL is required")
	}
	if cfg.Provider == "" {
		return Config{}, errors.New("KELIVELA_PROVIDER is required")
	}
	switch cfg.Provider {
	case "reference":
		if !cfg.Dev {
			return Config{}, errors.New("reference provider requires KELIVELA_DEV=1")
		}
	case "daytona":
		if cfg.DaytonaAPIKey == "" {
			return Config{}, errors.New("KELIVELA_DAYTONA_API_KEY is required")
		}
		if cfg.DaytonaImage == "" {
			return Config{}, errors.New("KELIVELA_DAYTONA_IMAGE is required")
		}
	case "cubesandbox":
		if cfg.CubeSandboxAPIURL == "" {
			return Config{}, errors.New("KELIVELA_CUBESANDBOX_API_URL is required")
		}
		if cfg.CubeSandboxTemplateID == "" {
			return Config{}, errors.New("KELIVELA_CUBESANDBOX_TEMPLATE_ID is required")
		}
	case "opensandbox":
		if cfg.OpenSandboxDomain == "" {
			return Config{}, errors.New("KELIVELA_OPENSANDBOX_DOMAIN is required")
		}
		if cfg.OpenSandboxImage == "" {
			return Config{}, errors.New("KELIVELA_OPENSANDBOX_IMAGE is required")
		}
		if cfg.OpenSandboxProtocol == "" {
			cfg.OpenSandboxProtocol = "https"
		}
	default:
		return Config{}, fmt.Errorf("unsupported provider %q", cfg.Provider)
	}
	auth, err := parseAuth(getenv("KELIVELA_AUTH_TOKENS"))
	if err != nil {
		return Config{}, err
	}
	cfg.Auth = auth
	return cfg, nil
}

func parseAuth(raw string) (map[string]model.Principal, error) {
	entries := strings.Split(raw, ",")
	out := make(map[string]model.Principal, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		token, identity, ok := strings.Cut(entry, "=")
		if !ok || strings.TrimSpace(token) == "" {
			return nil, errors.New("invalid auth token entry")
		}
		tenant, subject, ok := strings.Cut(identity, ":")
		tenant, subject = strings.TrimSpace(tenant), strings.TrimSpace(subject)
		if !ok || tenant == "" || subject == "" {
			return nil, errors.New("auth identity must be tenant:subject")
		}
		if _, exists := out[token]; exists {
			return nil, errors.New("duplicate auth token")
		}
		out[token] = model.Principal{Tenant: tenant, Subject: subject}
	}
	if len(out) == 0 {
		return nil, errors.New("KELIVELA_AUTH_TOKENS is required")
	}
	return out, nil
}

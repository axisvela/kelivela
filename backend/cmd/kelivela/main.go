package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/axisvela/kelivela/backend/internal/api"
	"github.com/axisvela/kelivela/backend/internal/config"
	"github.com/axisvela/kelivela/backend/internal/core"
	"github.com/axisvela/kelivela/backend/internal/devprovider"
	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
	"github.com/axisvela/kelivela/backend/internal/provider/cubesandbox"
	"github.com/axisvela/kelivela/backend/internal/provider/daytona"
	"github.com/axisvela/kelivela/backend/internal/provider/e2b"
	"github.com/axisvela/kelivela/backend/internal/provider/opensandbox"
	"github.com/axisvela/kelivela/backend/internal/store"
	"github.com/axisvela/kelivela/backend/migrations"
)

const version = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: kelivela version|migrate|serve")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println("kelivela " + version)
	case "migrate":
		if err := migrate(); err != nil {
			log.Print(err)
			os.Exit(1)
		}
	case "serve":
		if err := serve(); err != nil {
			log.Print(err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: kelivela version|migrate|serve")
		os.Exit(2)
	}
}

func migrate() error {
	dsn := strings.TrimSpace(os.Getenv("KELIVELA_DATABASE_URL"))
	if dsn == "" {
		return errors.New("KELIVELA_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return store.Apply(ctx, dsn, migrations.Init)
}

func serve() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := store.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer database.Close()

	var backend provider.Provider
	var templates []model.Template
	switch cfg.Provider {
	case "reference":
		reference := &devprovider.Reference{}
		backend = reference
		templates = []model.Template{{
			ID: "reference", Version: "1",
			Controls: model.Controls{Network: "deny", Isolation: "none"},
			Capabilities: map[string]bool{
				"files.read": true, "files.write": true, "files.versioned_write": true,
				"commands.execute": true, "operations.cancel": true,
			},
			Limits: model.Limits{MaxFileBytes: 4 << 20, MaxOutputBytes: 1 << 20, CommandTimeoutMS: 30000},
		}}
	case "e2b":
		adapter, err := e2b.New(e2b.Config{
			APIKey: cfg.E2BAPIKey, PlatformURL: cfg.E2BPlatformURL, EnvdURL: cfg.E2BEnvdURL,
			DefaultTemplate: cfg.E2BTemplate, EnvdPort: cfg.E2BEnvdPort,
			Controls: model.Controls{Network: "allow", Isolation: "vm"},
		})
		if err != nil {
			return err
		}
		backend = adapter
		templates = []model.Template{{
			ID: "e2b", Version: "1",
			Controls: model.Controls{Network: "allow", Isolation: "vm"},
			Capabilities: map[string]bool{
				"files.read": true, "files.write": true, "commands.execute": true,
			},
			Limits: model.Limits{MaxFileBytes: 4 << 20, MaxOutputBytes: 1 << 20, CommandTimeoutMS: 30000},
		}}
	case "opensandbox":
		adapter, err := opensandbox.New(opensandbox.Config{
			Domain: cfg.OpenSandboxDomain, Protocol: cfg.OpenSandboxProtocol,
			APIKey: cfg.OpenSandboxAPIKey, AuthHeader: cfg.OpenSandboxAuthHeader,
			UseServerProxy: cfg.OpenSandboxServerProxy, DefaultImage: cfg.OpenSandboxImage,
			Controls: model.Controls{Network: "allow", Isolation: "container"},
		})
		if err != nil {
			return err
		}
		backend = adapter
		templates = []model.Template{{
			ID: "opensandbox", Version: "1",
			Controls: model.Controls{Network: "allow", Isolation: "container"},
			Capabilities: map[string]bool{
				"files.read": true, "files.write": true, "commands.execute": true,
			},
			Limits: model.Limits{MaxFileBytes: 4 << 20, MaxOutputBytes: 1 << 20, CommandTimeoutMS: 30000},
		}}
	case "daytona":
		adapter, err := daytona.New(daytona.Config{
			APIKey: cfg.DaytonaAPIKey, APIURL: cfg.DaytonaAPIURL, Target: cfg.DaytonaTarget,
			Organization: cfg.DaytonaOrganization, DefaultImage: cfg.DaytonaImage,
			Controls: model.Controls{Network: "allow", Isolation: "container"},
		})
		if err != nil {
			return err
		}
		backend = adapter
		templates = []model.Template{{
			ID: "daytona", Version: "1",
			Controls: model.Controls{Network: "allow", Isolation: "container"},
			Capabilities: map[string]bool{
				"files.read": true, "files.write": true, "commands.execute": true,
			},
			Limits: model.Limits{MaxFileBytes: 4 << 20, MaxOutputBytes: 1 << 20, CommandTimeoutMS: 30000},
		}}
	case "cubesandbox":
		adapter, err := cubesandbox.New(cubesandbox.Config{
			APIURL: cfg.CubeSandboxAPIURL, APIKey: cfg.CubeSandboxAPIKey,
			TemplateID: cfg.CubeSandboxTemplateID,
			Controls:   model.Controls{Network: "allow", Isolation: "container"},
		})
		if err != nil {
			return err
		}
		backend = adapter
		templates = []model.Template{{
			ID: "cubesandbox", Version: "1",
			Controls: model.Controls{Network: "allow", Isolation: "container"},
			Capabilities: map[string]bool{
				"files.read": true, "files.write": true, "commands.execute": true,
			},
			Limits: model.Limits{MaxFileBytes: 4 << 20, MaxOutputBytes: 1 << 20, CommandTimeoutMS: 30000},
		}}
	default:
		return errors.New("provider adapter is not configured")
	}

	service, err := core.NewWithBackend(ctx, backend, templates, database)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           api.New(service, api.StaticAuth(cfg.Auth)),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go service.RunExpiry(ctx, 30*time.Second)
	errorsCh := make(chan error, 1)
	go func() { errorsCh <- server.ListenAndServe() }()
	log.Printf("kelivela listening on %s", cfg.ListenAddr)
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		service.Wait()
		return nil
	case err := <-errorsCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

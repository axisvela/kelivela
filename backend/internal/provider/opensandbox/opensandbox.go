package opensandbox

import (
	"context"
	"errors"
	"io"
	"path"
	"strings"
	"time"

	opensandboxsdk "github.com/alibaba/OpenSandbox/sdks/sandbox/go"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

type Config struct {
	Domain         string
	Protocol       string
	APIKey         string
	AuthHeader     string
	UseServerProxy bool
	Timeout        time.Duration
	DefaultImage   string
	Controls       model.Controls
}

type Provider struct {
	client sdkClient
	cfg    Config
}

func New(cfg Config) (*Provider, error) {
	if cfg.Domain == "" {
		return nil, errors.New("opensandbox: domain is required")
	}
	if cfg.DefaultImage == "" {
		return nil, errors.New("opensandbox: image is required")
	}
	if cfg.Protocol == "" {
		cfg.Protocol = "https"
	}
	if cfg.Controls.Network == "" {
		cfg.Controls = model.Controls{Network: "allow", Isolation: "container"}
	}
	client := &realClient{config: opensandboxsdk.ConnectionConfig{
		Domain: cfg.Domain, Protocol: cfg.Protocol, APIKey: cfg.APIKey,
		AuthHeader: cfg.AuthHeader, UseServerProxy: cfg.UseServerProxy,
		RequestTimeout: cfg.Timeout,
	}}
	return &Provider{client: client, cfg: cfg}, nil
}

func (p *Provider) Create(ctx context.Context, req provider.CreateRequest) (provider.Instance, error) {
	if req.Requirements.Network == "deny" && p.cfg.Controls.Network != "deny" {
		return provider.Instance{}, provider.ErrNotSupported
	}
	if req.Requirements.Isolation != "none" && req.Requirements.Isolation != p.cfg.Controls.Isolation {
		return provider.Instance{}, provider.ErrNotSupported
	}
	options := opensandboxsdk.SandboxCreateOptions{
		Image: p.cfg.DefaultImage,
		Metadata: map[string]string{
			"kelivela-sandbox":        req.SandboxID,
			"kelivela-creation-token": req.CreationToken,
		},
	}
	if req.TTLSeconds > 0 {
		seconds := int(req.TTLSeconds)
		options.TimeoutSeconds = &seconds
	}
	sandbox, err := p.client.Create(ctx, options)
	if err != nil {
		return provider.Instance{}, err
	}
	return provider.Instance{ProviderID: sandbox.ID(), Controls: p.cfg.Controls}, nil
}

func (p *Provider) Destroy(ctx context.Context, req provider.DestroyRequest) error {
	sandbox, err := p.client.Connect(ctx, req.ProviderID)
	if err != nil {
		if notFound(err) {
			return nil
		}
		return err
	}
	return sandbox.Kill(ctx)
}

func (p *Provider) Execute(ctx context.Context, req provider.ExecRequest) (provider.ExecResult, error) {
	sandbox, err := p.sandbox(ctx, req.ProviderID)
	if err != nil {
		return provider.ExecResult{}, err
	}
	result, err := sandbox.RunCommand(ctx, opensandboxsdk.RunCommandRequest{
		Command: shellJoin(req.Argv),
		Cwd:     req.Dir,
		Timeout: req.Timeout.Milliseconds(),
	})
	if err != nil {
		return provider.ExecResult{}, err
	}
	if result == nil || result.Complete == nil || result.ExitCode == nil {
		return provider.ExecResult{}, errors.New("opensandbox: incomplete command result")
	}
	if result.Error != nil {
		return provider.ExecResult{}, errors.New("opensandbox: command execution failed")
	}
	return provider.ExecResult{
		ExitCode: *result.ExitCode,
		Stdout:   messages(result.Stdout),
		Stderr:   messages(result.Stderr),
	}, nil
}

func (p *Provider) Stop(context.Context, provider.StopRequest) (provider.StopResult, error) {
	return provider.StopResult{Confirmed: false}, nil
}

func (p *Provider) ReadFile(ctx context.Context, providerID, target string) (model.FileData, error) {
	sandbox, err := p.sandbox(ctx, providerID)
	if err != nil {
		return model.FileData{}, err
	}
	reader, err := sandbox.DownloadFile(ctx, target)
	if err != nil {
		return model.FileData{}, mapFileError(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return model.FileData{}, err
	}
	return model.FileData{Path: target, Name: path.Base(target), Data: data}, nil
}

func (p *Provider) WriteFile(ctx context.Context, req provider.WriteFileRequest) (model.FileEntry, error) {
	if req.ExpectedVersion != "" {
		return model.FileEntry{}, provider.ErrNotSupported
	}
	sandbox, err := p.sandbox(ctx, req.ProviderID)
	if err != nil {
		return model.FileEntry{}, err
	}
	if err := sandbox.UploadFile(ctx, strings.NewReader(string(req.Data)), req.Path); err != nil {
		return model.FileEntry{}, mapFileError(err)
	}
	return model.FileEntry{Path: req.Path, Name: path.Base(req.Path), Size: int64(len(req.Data))}, nil
}

func (p *Provider) ListFiles(ctx context.Context, providerID, root string) ([]model.FileEntry, error) {
	sandbox, err := p.sandbox(ctx, providerID)
	if err != nil {
		return nil, err
	}
	entries, err := sandbox.ListDirectory(ctx, root)
	if err != nil {
		return nil, mapFileError(err)
	}
	out := make([]model.FileEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, model.FileEntry{
			Path: entry.Path, Name: path.Base(entry.Path), IsDir: strings.Contains(strings.ToLower(entry.Type), "dir"),
			Size: entry.Size,
		})
	}
	return out, nil
}

func (p *Provider) DeleteFile(ctx context.Context, providerID, target string, recursive bool) (bool, error) {
	sandbox, err := p.sandbox(ctx, providerID)
	if err != nil {
		return false, err
	}
	if recursive {
		if err := sandbox.DeleteDirectory(ctx, target); err == nil {
			return true, nil
		}
	}
	if err := sandbox.DeleteFiles(ctx, []string{target}); err != nil {
		return false, mapFileError(err)
	}
	return true, nil
}

func (p *Provider) sandbox(ctx context.Context, providerID string) (sdkSandbox, error) {
	sandbox, err := p.client.Connect(ctx, providerID)
	if err != nil {
		if notFound(err) {
			return nil, provider.ErrNotFound
		}
		return nil, err
	}
	return sandbox, nil
}

func messages(values []opensandboxsdk.OutputMessage) string {
	var builder strings.Builder
	for _, value := range values {
		builder.WriteString(value.Text)
	}
	return builder.String()
}

func shellJoin(args []string) string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		out = append(out, "'"+strings.ReplaceAll(arg, "'", `'\''`)+"'")
	}
	return strings.Join(out, " ")
}

func mapFileError(err error) error {
	if notFound(err) {
		return provider.ErrNotFound
	}
	return err
}

func notFound(err error) bool {
	if err == nil {
		return false
	}
	var api *opensandboxsdk.APIError
	if errors.As(err, &api) && api.StatusCode == 404 {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "not found") || strings.Contains(text, "404")
}

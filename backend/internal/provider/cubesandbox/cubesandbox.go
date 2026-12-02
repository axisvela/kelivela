package cubesandbox

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"

	cubesandboxsdk "github.com/tencentcloud/CubeSandbox/sdk/go"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

const maxOutputBytes = 16 << 20

type Config struct {
	APIURL         string
	APIKey         string
	TemplateID     string
	MCPTemplateID  string
	ProxyNodeIP    string
	ProxyPortHTTP  int
	ProxyScheme    string
	SandboxDomain  string
	Timeout        time.Duration
	RequestTimeout time.Duration
	Controls       model.Controls
}

type Provider struct {
	client sdkClient
	cfg    Config
}

func New(cfg Config) (*Provider, error) {
	if cfg.APIURL == "" {
		return nil, errors.New("cubesandbox: api url is required")
	}
	if cfg.TemplateID == "" {
		return nil, errors.New("cubesandbox: template id is required")
	}
	if cfg.Controls.Network == "" {
		cfg.Controls = model.Controls{Network: "allow", Isolation: "container"}
	}
	client := cubesandboxsdk.NewClient(cubesandboxsdk.Config{
		APIURL: cfg.APIURL, APIKey: cfg.APIKey, TemplateID: cfg.TemplateID,
		MCPTemplateID: cfg.MCPTemplateID, ProxyNodeIP: cfg.ProxyNodeIP,
		ProxyPortHTTP: cfg.ProxyPortHTTP, ProxyScheme: cfg.ProxyScheme,
		SandboxDomain: cfg.SandboxDomain, Timeout: cfg.Timeout, RequestTimeout: cfg.RequestTimeout,
	})
	return &Provider{client: &realClient{client: client}, cfg: cfg}, nil
}

func (p *Provider) Create(ctx context.Context, req provider.CreateRequest) (provider.Instance, error) {
	if req.Requirements.Network == "deny" && p.cfg.Controls.Network != "deny" {
		return provider.Instance{}, provider.ErrNotSupported
	}
	if req.Requirements.Isolation != "none" && req.Requirements.Isolation != p.cfg.Controls.Isolation {
		return provider.Instance{}, provider.ErrNotSupported
	}
	options := cubesandboxsdk.CreateOptions{
		TemplateID: p.cfg.TemplateID,
		Metadata: map[string]string{
			"kelivela-sandbox":        req.SandboxID,
			"kelivela-creation-token": req.CreationToken,
		},
	}
	if req.TTLSeconds > 0 {
		timeout := time.Duration(req.TTLSeconds) * time.Second
		options.Timeout = &timeout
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
	result, err := sandbox.Run(ctx, shellJoin(req.Argv), req.Dir, nil, req.Timeout)
	if err != nil {
		return provider.ExecResult{}, err
	}
	if len(result.Stdout)+len(result.Stderr) > maxOutputBytes {
		return provider.ExecResult{}, errors.New("cubesandbox: command output exceeds byte budget")
	}
	return provider.ExecResult{ExitCode: result.ExitCode, Stdout: result.Stdout, Stderr: result.Stderr}, nil
}

func (p *Provider) Stop(context.Context, provider.StopRequest) (provider.StopResult, error) {
	return provider.StopResult{Confirmed: false}, nil
}

func (p *Provider) ReadFile(ctx context.Context, providerID, target string) (model.FileData, error) {
	sandbox, err := p.sandbox(ctx, providerID)
	if err != nil {
		return model.FileData{}, err
	}
	data, err := sandbox.Read(ctx, target)
	if err != nil {
		return model.FileData{}, mapFileError(err)
	}
	if len(data) > maxOutputBytes {
		return model.FileData{}, errors.New("cubesandbox: download exceeds byte budget")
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
	if err := sandbox.Write(ctx, req.Path, req.Data); err != nil {
		return model.FileEntry{}, mapFileError(err)
	}
	return model.FileEntry{Path: req.Path, Name: path.Base(req.Path), Size: int64(len(req.Data))}, nil
}

func (p *Provider) ListFiles(ctx context.Context, providerID, root string) ([]model.FileEntry, error) {
	sandbox, err := p.sandbox(ctx, providerID)
	if err != nil {
		return nil, err
	}
	entries, err := sandbox.List(ctx, root)
	if err != nil {
		return nil, mapFileError(err)
	}
	out := make([]model.FileEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, model.FileEntry{
			Path: entry.Path, Name: entry.Name, IsDir: entry.IsDir(), Size: entry.Size,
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
		entries, err := sandbox.List(ctx, target)
		if err == nil {
			for _, entry := range entries {
				if _, err := p.DeleteFile(ctx, providerID, entry.Path, entry.IsDir()); err != nil && !errors.Is(err, provider.ErrNotFound) {
					return false, err
				}
			}
		}
	}
	if err := sandbox.Remove(ctx, target); err != nil {
		if notFound(err) {
			return false, provider.ErrNotFound
		}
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
	var missing *cubesandboxsdk.NotFoundError
	if errors.As(err, &missing) {
		return true
	}
	var api *cubesandboxsdk.APIError
	if errors.As(err, &api) && api.StatusCode == 404 {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "not found") || strings.Contains(text, "does not exist")
}

package daytona

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"
	"time"

	daytonasdk "github.com/daytona/clients/sdk-go/pkg/daytona"
	"github.com/daytona/clients/sdk-go/pkg/types"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

const maxOutputBytes = 16 << 20

type Config struct {
	APIKey       string
	APIURL       string
	Target       string
	Organization string
	DefaultImage string
	Timeout      time.Duration
	Controls     model.Controls
}

type Provider struct {
	client sdkClient
	cfg    Config
}

func New(cfg Config) (*Provider, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("daytona: api key is required")
	}
	if cfg.DefaultImage == "" {
		return nil, errors.New("daytona: image is required")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Minute
	}
	if cfg.Controls.Network == "" {
		cfg.Controls = model.Controls{Network: "allow", Isolation: "container"}
	}
	client, err := daytonasdk.NewClientWithConfig(&types.DaytonaConfig{
		APIKey: cfg.APIKey, APIUrl: cfg.APIURL, Target: cfg.Target, OrganizationID: cfg.Organization,
	})
	if err != nil {
		return nil, err
	}
	return &Provider{client: &realClient{client: client}, cfg: cfg}, nil
}

func (p *Provider) Create(ctx context.Context, req provider.CreateRequest) (provider.Instance, error) {
	if req.Requirements.Network == "deny" && p.cfg.Controls.Network != "deny" {
		return provider.Instance{}, provider.ErrNotSupported
	}
	if req.Requirements.Isolation != "none" && req.Requirements.Isolation != p.cfg.Controls.Isolation {
		return provider.Instance{}, provider.ErrNotSupported
	}
	params := types.ImageParams{
		SandboxBaseParams: types.SandboxBaseParams{
			Labels: map[string]string{
				"kelivela-sandbox":        req.SandboxID,
				"kelivela-creation-token": req.CreationToken,
			},
		},
		Image: p.cfg.DefaultImage,
	}
	if req.TTLSeconds > 0 {
		minutes := int((time.Duration(req.TTLSeconds)*time.Second + time.Minute - 1) / time.Minute)
		if minutes < 1 {
			minutes = 1
		}
		params.TtlMinutes = &minutes
	}
	sandbox, err := p.client.Create(ctx, params)
	if err != nil {
		return provider.Instance{}, err
	}
	return provider.Instance{ProviderID: sandbox.ID(), Controls: p.cfg.Controls}, nil
}

func (p *Provider) Destroy(ctx context.Context, req provider.DestroyRequest) error {
	sandbox, err := p.client.Get(ctx, req.ProviderID)
	if err != nil {
		if notFound(err) {
			return nil
		}
		return err
	}
	return sandbox.Delete(ctx)
}

func (p *Provider) Execute(ctx context.Context, req provider.ExecRequest) (provider.ExecResult, error) {
	sandbox, err := p.sandbox(ctx, req.ProviderID)
	if err != nil {
		return provider.ExecResult{}, err
	}
	response, err := sandbox.ExecuteCommand(ctx, shellJoin(req.Argv), req.Dir, nil, req.Timeout)
	if err != nil {
		return provider.ExecResult{}, err
	}
	if len(response.Result) > maxOutputBytes {
		return provider.ExecResult{}, errors.New("daytona: command output exceeds byte budget")
	}
	return provider.ExecResult{ExitCode: response.ExitCode, Stdout: response.Result}, nil
}

func (p *Provider) Stop(context.Context, provider.StopRequest) (provider.StopResult, error) {
	return provider.StopResult{Confirmed: false}, nil
}

func (p *Provider) ReadFile(ctx context.Context, providerID, target string) (model.FileData, error) {
	sandbox, err := p.sandbox(ctx, providerID)
	if err != nil {
		return model.FileData{}, err
	}
	data, err := sandbox.DownloadFile(ctx, target)
	if err != nil {
		return model.FileData{}, mapFileError(err)
	}
	if len(data) > maxOutputBytes {
		return model.FileData{}, errors.New("daytona: download exceeds byte budget")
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
	entries, err := sandbox.ListFiles(ctx, root)
	if err != nil {
		return nil, mapFileError(err)
	}
	out := make([]model.FileEntry, 0, len(entries))
	for _, entry := range entries {
		if entry == nil {
			continue
		}
		out = append(out, model.FileEntry{
			Path: entry.Path, Name: entry.Name, IsDir: entry.IsDirectory, Size: entry.Size,
		})
	}
	return out, nil
}

func (p *Provider) DeleteFile(ctx context.Context, providerID, target string, recursive bool) (bool, error) {
	sandbox, err := p.sandbox(ctx, providerID)
	if err != nil {
		return false, err
	}
	if err := sandbox.DeleteFile(ctx, target, recursive); err != nil {
		if notFound(err) {
			return false, provider.ErrNotFound
		}
		return false, mapFileError(err)
	}
	return true, nil
}

func (p *Provider) sandbox(ctx context.Context, providerID string) (sdkSandbox, error) {
	sandbox, err := p.client.Get(ctx, providerID)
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
	text := strings.ToLower(err.Error())
	return errors.Is(err, os.ErrNotExist) || strings.Contains(text, "not found") || strings.Contains(text, "404")
}

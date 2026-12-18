package e2b

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

const (
	defaultPlatformURL = "https://api.e2b.app"
	defaultEnvdURL     = "https://sandbox.e2b.app"
	defaultTemplate    = "base"
	defaultEnvdPort    = 49983
	defaultTimeout     = 300 * time.Second
	maxProcessFrame    = 4 << 20
	maxProcessOutput   = 16 << 20
	maxDownloadBytes   = 64 << 20
)

type Config struct {
	APIKey          string
	PlatformURL     string
	EnvdURL         string
	HTTP            *http.Client
	DefaultTemplate string
	EnvdPort        int
	Timeout         time.Duration
	Controls        model.Controls
}

type Provider struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) (*Provider, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("e2b: api key is required")
	}
	if cfg.PlatformURL == "" {
		cfg.PlatformURL = defaultPlatformURL
	}
	if cfg.EnvdURL == "" {
		cfg.EnvdURL = defaultEnvdURL
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 120 * time.Second}
	}
	if cfg.DefaultTemplate == "" {
		cfg.DefaultTemplate = defaultTemplate
	}
	if cfg.EnvdPort <= 0 {
		cfg.EnvdPort = defaultEnvdPort
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.Controls.Network == "" {
		cfg.Controls = model.Controls{Network: "allow", Isolation: "vm"}
	}
	cfg.HTTP = sameOriginHTTP(cfg.HTTP)
	return &Provider{cfg: cfg, http: cfg.HTTP}, nil
}

func (p *Provider) Create(ctx context.Context, req provider.CreateRequest) (provider.Instance, error) {
	if req.Requirements.Network == "deny" && p.cfg.Controls.Network != "deny" {
		return provider.Instance{}, provider.ErrNotSupported
	}
	if req.Requirements.Isolation != "none" && req.Requirements.Isolation != p.cfg.Controls.Isolation {
		return provider.Instance{}, provider.ErrNotSupported
	}
	timeout := p.cfg.Timeout
	if req.TTLSeconds > 0 {
		timeout = time.Duration(req.TTLSeconds) * time.Second
	}
	body := map[string]any{"templateID": p.cfg.DefaultTemplate, "timeout": int(timeout.Seconds())}
	var response sandboxInfo
	if err := p.platform(ctx, http.MethodPost, "/v2/sandboxes", body, &response); err != nil {
		return provider.Instance{}, err
	}
	if response.SandboxID == "" {
		return provider.Instance{}, errors.New("e2b: create response is missing sandboxID")
	}
	return provider.Instance{ProviderID: response.SandboxID, Controls: p.cfg.Controls}, nil
}

func (p *Provider) Destroy(ctx context.Context, req provider.DestroyRequest) error {
	endpoint := "/sandboxes/" + url.PathEscape(req.ProviderID)
	err := p.platform(ctx, http.MethodDelete, endpoint, nil, nil)
	if !errors.Is(err, provider.ErrNotFound) {
		return err
	}
	if err := p.platform(ctx, http.MethodGet, endpoint, nil, nil); err == nil {
		return errors.New("e2b: destroy reported not found but sandbox still exists")
	} else if !errors.Is(err, provider.ErrNotFound) {
		return fmt.Errorf("e2b: confirm sandbox deletion: %w", err)
	}
	return nil
}

func (p *Provider) Execute(ctx context.Context, req provider.ExecRequest) (provider.ExecResult, error) {
	token, err := p.connect(ctx, req.ProviderID)
	if err != nil {
		return provider.ExecResult{}, err
	}
	payload := map[string]any{
		"process": map[string]any{
			"cmd": req.Argv[0], "args": req.Argv[1:], "envs": map[string]string{}, "cwd": req.Dir,
		},
		"stdin": false,
	}
	frame, err := connectFrame(payload)
	if err != nil {
		return provider.ExecResult{}, err
	}
	headers := p.envdHeaders(req.ProviderID, token)
	headers.Set("Content-Type", "application/connect+json")
	headers.Set("Connect-Protocol-Version", "1")
	if req.Timeout > 0 {
		headers.Set("Connect-Timeout-Ms", strconv.FormatInt(req.Timeout.Milliseconds(), 10))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.EnvdURL+"/process.Process/Start", bytes.NewReader(frame))
	if err != nil {
		return provider.ExecResult{}, err
	}
	request.Header = headers
	response, err := p.http.Do(request)
	if err != nil {
		return provider.ExecResult{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		payload, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return provider.ExecResult{}, fmt.Errorf("e2b: process start: %s: %s", response.Status, strings.TrimSpace(string(payload)))
	}
	return decodeProcess(response.Body)
}

func (p *Provider) Stop(context.Context, provider.StopRequest) (provider.StopResult, error) {
	return provider.StopResult{Confirmed: false}, nil
}

func (p *Provider) ReadFile(ctx context.Context, providerID, target string) (model.FileData, error) {
	token, err := p.connect(ctx, providerID)
	if err != nil {
		return model.FileData{}, err
	}
	query := url.Values{"path": []string{target}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.EnvdURL+"/files?"+query.Encode(), nil)
	if err != nil {
		return model.FileData{}, err
	}
	request.Header = p.envdHeaders(providerID, token)
	response, err := p.http.Do(request)
	if err != nil {
		return model.FileData{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return model.FileData{}, provider.ErrNotFound
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return model.FileData{}, fmt.Errorf("e2b: download: %s", response.Status)
	}
	data, err := readBounded(response.Body, maxDownloadBytes)
	if err != nil {
		return model.FileData{}, err
	}
	return model.FileData{Path: target, Name: path.Base(target), Data: data}, nil
}

func (p *Provider) WriteFile(ctx context.Context, req provider.WriteFileRequest) (model.FileEntry, error) {
	if req.ExpectedVersion != "" {
		return model.FileEntry{}, provider.ErrNotSupported
	}
	token, err := p.connect(ctx, req.ProviderID)
	if err != nil {
		return model.FileEntry{}, err
	}
	query := url.Values{"path": []string{req.Path}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.EnvdURL+"/files?"+query.Encode(), bytes.NewReader(req.Data))
	if err != nil {
		return model.FileEntry{}, err
	}
	request.Header = p.envdHeaders(req.ProviderID, token)
	request.Header.Set("Content-Type", "application/octet-stream")
	response, err := p.http.Do(request)
	if err != nil {
		return model.FileEntry{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return model.FileEntry{}, fmt.Errorf("e2b: upload: %s", response.Status)
	}
	return model.FileEntry{Path: req.Path, Name: path.Base(req.Path), Size: int64(len(req.Data))}, nil
}

func (p *Provider) ListFiles(ctx context.Context, providerID, root string) ([]model.FileEntry, error) {
	token, err := p.connect(ctx, providerID)
	if err != nil {
		return nil, err
	}
	return p.listEntries(ctx, providerID, token, root)
}

func (p *Provider) DeleteFile(ctx context.Context, providerID, target string, recursive bool) (bool, error) {
	token, err := p.connect(ctx, providerID)
	if err != nil {
		return false, err
	}
	if recursive {
		entries, err := p.listEntries(ctx, providerID, token, target)
		if err != nil && errors.Is(err, errUnsafeListing) {
			return false, err
		}
		if err == nil {
			for _, entry := range entries {
				if _, err := p.deleteWithToken(ctx, providerID, token, entry.Path, entry.IsDir); err != nil && !errors.Is(err, provider.ErrNotFound) {
					return false, err
				}
			}
		}
	}
	return p.deleteWithToken(ctx, providerID, token, target, false)
}

func (p *Provider) deleteWithToken(ctx context.Context, providerID, token, target string, recursive bool) (bool, error) {
	if recursive {
		entries, err := p.listEntries(ctx, providerID, token, target)
		if err != nil && errors.Is(err, errUnsafeListing) {
			return false, err
		}
		if err == nil {
			for _, entry := range entries {
				if _, err := p.deleteWithToken(ctx, providerID, token, entry.Path, entry.IsDir); err != nil && !errors.Is(err, provider.ErrNotFound) {
					return false, err
				}
			}
		}
	}
	if err := p.envdJSON(ctx, providerID, token, "/filesystem.Filesystem/Remove", map[string]any{"path": target}, nil); err != nil {
		if errors.Is(err, provider.ErrNotFound) {
			return false, provider.ErrNotFound
		}
		return false, err
	}
	return true, nil
}

func (p *Provider) listEntries(ctx context.Context, providerID, token, target string) ([]model.FileEntry, error) {
	root, err := normalizeListRoot(target)
	if err != nil {
		return nil, err
	}
	lookup := root
	if lookup == "" {
		lookup = "."
	}
	var response struct {
		Entries []entryInfo `json:"entries"`
	}
	if err := p.envdJSON(ctx, providerID, token, "/filesystem.Filesystem/ListDir", map[string]any{"path": lookup, "depth": 1}, &response); err != nil {
		return nil, err
	}
	if len(response.Entries) > 1000 {
		return nil, provider.ErrNotSupported
	}
	return normalizeListEntries(root, response.Entries)
}

func (p *Provider) connect(ctx context.Context, providerID string) (string, error) {
	var response sandboxInfo
	body := map[string]any{"timeout": int(p.cfg.Timeout.Seconds())}
	if err := p.platform(ctx, http.MethodPost, "/v2/sandboxes/"+url.PathEscape(providerID)+"/connect", body, &response); err != nil {
		return "", err
	}
	if response.EnvdAccessToken == "" {
		return "", errors.New("e2b: connect response is missing envdAccessToken")
	}
	return response.EnvdAccessToken, nil
}

type sandboxInfo struct {
	SandboxID       string `json:"sandboxID"`
	EnvdAccessToken string `json:"envdAccessToken"`
}

func (p *Provider) platform(ctx context.Context, method, endpoint string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, p.cfg.PlatformURL+endpoint, reader)
	if err != nil {
		return err
	}
	request.Header.Set("X-API-Key", p.cfg.APIKey)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := p.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	if response.StatusCode == http.StatusNotFound {
		return provider.ErrNotFound
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("e2b: %s: %s", response.Status, strings.TrimSpace(string(payload)))
	}
	if out == nil || len(payload) == 0 {
		return nil
	}
	return json.Unmarshal(payload, out)
}

func (p *Provider) envdJSON(ctx context.Context, providerID, token, endpoint string, body, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.EnvdURL+endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	request.Header = p.envdHeaders(providerID, token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Connect-Protocol-Version", "1")
	response, err := p.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	if response.StatusCode == http.StatusNotFound {
		return provider.ErrNotFound
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("e2b: %s: %s", response.Status, strings.TrimSpace(string(payload)))
	}
	if out == nil || len(payload) == 0 {
		return nil
	}
	return json.Unmarshal(payload, out)
}

func (p *Provider) envdHeaders(providerID, token string) http.Header {
	headers := http.Header{}
	headers.Set("E2b-Sandbox-Id", providerID)
	headers.Set("E2b-Sandbox-Port", strconv.Itoa(p.cfg.EnvdPort))
	headers.Set("X-Access-Token", token)
	return headers
}

func sameOriginHTTP(client *http.Client) *http.Client {
	copy := *client
	previous := client.CheckRedirect
	copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if previous != nil {
			if err := previous(req, via); err != nil {
				return err
			}
		}
		if len(via) >= 10 {
			return errors.New("e2b: too many redirects")
		}
		if len(via) > 0 {
			last := via[len(via)-1]
			if req.URL.Scheme != last.URL.Scheme || req.URL.Host != last.URL.Host {
				return errors.New("e2b: cross-origin redirect refused")
			}
		}
		return nil
	}
	return &copy
}

func readBounded(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("e2b: download exceeds byte budget")
	}
	return data, nil
}

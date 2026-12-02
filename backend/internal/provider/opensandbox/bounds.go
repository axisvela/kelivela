package opensandbox

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	opensandboxsdk "github.com/alibaba/OpenSandbox/sdks/sandbox/go"
)

const (
	maxDownloadBytes = 16 << 20
	maxCommandOutput = 16 << 20
	maxRedirects     = 5
)

func boundedHTTPClient() *http.Client {
	transport := opensandboxsdk.DefaultTransport()
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("opensandbox: too many redirects")
			}
			if len(via) > 0 && req.URL.Host != via[0].URL.Host {
				return errors.New("opensandbox: cross-origin redirect refused")
			}
			return nil
		},
	}
}

func readBounded(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("opensandbox: download exceeds byte budget")
	}
	return data, nil
}

func runBounded(ctx context.Context, box *opensandboxsdk.Sandbox, request opensandboxsdk.RunCommandRequest) (*opensandboxsdk.Execution, error) {
	var stdout, stderr strings.Builder
	appendOutput := func(builder *strings.Builder, message opensandboxsdk.OutputMessage) error {
		if builder.Len()+len(message.Text) > maxCommandOutput {
			return errors.New("opensandbox: command output exceeds byte budget")
		}
		builder.WriteString(message.Text)
		return nil
	}
	execution, err := box.RunCommandWithOpts(ctx, request, &opensandboxsdk.ExecutionHandlers{
		OnStdout: func(message opensandboxsdk.OutputMessage) error { return appendOutput(&stdout, message) },
		OnStderr: func(message opensandboxsdk.OutputMessage) error { return appendOutput(&stderr, message) },
	})
	if err != nil {
		return nil, err
	}
	if execution == nil {
		return nil, errors.New("opensandbox: missing execution result")
	}
	execution.Stdout = []opensandboxsdk.OutputMessage{{Text: stdout.String()}}
	execution.Stderr = []opensandboxsdk.OutputMessage{{Text: stderr.String()}}
	return execution, nil
}

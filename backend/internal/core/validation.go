package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"sort"
	"strings"

	"github.com/axisvela/kelivela/backend/internal/model"
)

var supportedCapabilities = map[string]bool{
	"files.read":            true,
	"files.write":           true,
	"files.versioned_write": true,
	"commands.execute":      true,
	"operations.cancel":     true,
}

func normalizeCapabilities(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, model.NewError(model.CodeInvalidArgument, "capabilities are required")
	}
	seen := map[string]bool{}
	out := append([]string(nil), values...)
	for _, value := range out {
		if !supportedCapabilities[value] {
			return nil, model.NewError(model.CodeCapabilityUnsupported, "capability %q is not supported", value)
		}
		if seen[value] {
			return nil, model.NewError(model.CodeInvalidArgument, "duplicate capability %q", value)
		}
		seen[value] = true
	}
	if seen["files.versioned_write"] && (!seen["files.read"] || !seen["files.write"]) {
		return nil, model.NewError(model.CodeInvalidArgument, "versioned write requires file read and write")
	}
	if seen["operations.cancel"] && !seen["commands.execute"] {
		return nil, model.NewError(model.CodeInvalidArgument, "cancel requires command execution")
	}
	sort.Strings(out)
	return out, nil
}

func validateControls(c model.Controls) error {
	switch c.Network {
	case "deny", "allow":
	default:
		return model.NewError(model.CodeInvalidArgument, "unsupported network requirement")
	}
	switch c.Isolation {
	case "none", "process", "container", "vm":
	default:
		return model.NewError(model.CodeInvalidArgument, "unsupported isolation requirement")
	}
	return nil
}

func templateSatisfies(t model.Template, req model.Controls, caps []string) error {
	if req.Network == "deny" && t.Controls.Network != "deny" {
		return model.NewError(model.CodeCapabilityUnsupported, "template cannot enforce denied network")
	}
	if req.Isolation != "none" && t.Controls.Isolation != req.Isolation {
		return model.NewError(model.CodeCapabilityUnsupported, "template isolation does not satisfy the request")
	}
	for _, capability := range caps {
		if !t.Capabilities[capability] {
			return model.NewError(model.CodeCapabilityUnsupported, "template does not provide %q", capability)
		}
	}
	return nil
}

func validateTemplateReference(id, version string) error {
	if id == "" || version == "" {
		return model.NewError(model.CodeInvalidArgument, "template id and version are required")
	}
	if version == "latest" || version == "default" {
		return model.NewError(model.CodeInvalidArgument, "mutable template aliases are not allowed")
	}
	return nil
}

func validateCreate(req model.CreateSandboxRequest) ([]string, error) {
	if err := validateTemplateReference(req.TemplateID, req.TemplateVersion); err != nil {
		return nil, err
	}
	if req.TTLSeconds < 1 || req.TTLSeconds > 86400 {
		return nil, model.NewError(model.CodeInvalidArgument, "ttlSeconds is out of range")
	}
	if err := validateControls(req.Requirements); err != nil {
		return nil, err
	}
	return normalizeCapabilities(req.Capabilities)
}

func validateCommand(req model.SubmitOperationRequest) error {
	if req.Kind != "command" {
		return model.NewError(model.CodeInvalidArgument, "kind must be command")
	}
	if len(req.Argv) == 0 {
		return model.NewError(model.CodeInvalidArgument, "argv is required")
	}
	if req.Argv[0] == "" {
		return model.NewError(model.CodeInvalidArgument, "argv[0] must not be empty")
	}
	for _, arg := range req.Argv {
		if strings.ContainsRune(arg, 0) {
			return model.NewError(model.CodeInvalidArgument, "argv must not contain NUL")
		}
	}
	if req.TimeoutMS < 0 || req.MaxOutputBytes < 0 {
		return model.NewError(model.CodeInvalidArgument, "command limits must not be negative")
	}
	return validateDirectory(req.Dir)
}

func validateDirectory(dir string) error {
	if dir == "" {
		return nil
	}
	return validateRelativePath(dir, true)
}

func validateFilePath(target string) error {
	if target == "" {
		return model.NewError(model.CodeInvalidArgument, "file path is required")
	}
	return validateRelativePath(target, false)
}

func validateRelativePath(target string, allowRoot bool) error {
	if strings.ContainsAny(target, "\\\x00") {
		return model.NewError(model.CodeInvalidArgument, "path must be POSIX-relative")
	}
	if strings.HasPrefix(target, "/") || (len(target) >= 2 && target[1] == ':') {
		return model.NewError(model.CodeInvalidArgument, "absolute paths are not allowed")
	}
	clean := path.Clean(target)
	if clean == "." {
		if allowRoot {
			return nil
		}
		return model.NewError(model.CodeInvalidArgument, "path is required")
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return model.NewError(model.CodeInvalidArgument, "path escapes the sandbox root")
	}
	return nil
}

func digest(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", model.NewError(model.CodeInvalidArgument, "cannot normalize request")
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func idempotencyKey(p model.Principal, action, key string) string {
	return p.Tenant + "\x00" + p.Subject + "\x00" + action + "\x00" + key
}

func sameErrorCode(err error, code model.ErrorCode) bool {
	actual, ok := model.ErrorCodeOf(err)
	return ok && actual == code
}

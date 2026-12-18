package e2b

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/axisvela/kelivela/backend/internal/model"
)

var errUnsafeListing = errors.New("e2b: unsafe directory listing")

func normalizeListRoot(root string) (string, error) {
	if root == "" || root == "." {
		return "", nil
	}
	if strings.ContainsAny(root, "\\\x00") || strings.HasPrefix(root, "/") || (len(root) >= 2 && root[1] == ':') {
		return "", fmt.Errorf("%w: invalid directory path", errUnsafeListing)
	}
	clean := path.Clean(root)
	if clean == "." {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: directory escapes the sandbox root", errUnsafeListing)
	}
	return clean, nil
}

func normalizeListEntries(root string, items []entryInfo) ([]model.FileEntry, error) {
	cleanRoot, err := normalizeListRoot(root)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(items))
	out := make([]model.FileEntry, 0, len(items))
	for _, item := range items {
		name := item.Name
		if strings.ContainsAny(name, "/\\\x00") {
			return nil, fmt.Errorf("%w: invalid entry name", errUnsafeListing)
		}
		if name == "" && item.Path != "" && !strings.ContainsAny(item.Path, "\\\x00") {
			name = path.Base(path.Clean(item.Path))
		}
		if name == "" || name == "." || name == ".." {
			return nil, fmt.Errorf("%w: invalid entry name", errUnsafeListing)
		}
		child := name
		if cleanRoot != "" {
			child = path.Join(cleanRoot, name)
		}
		if item.Path != "" {
			if strings.ContainsAny(item.Path, "\\\x00") {
				return nil, fmt.Errorf("%w: invalid entry path", errUnsafeListing)
			}
			cleaned := path.Clean(item.Path)
			switch {
			case strings.HasPrefix(item.Path, "/"):
				if !strings.HasSuffix(cleaned, "/"+child) {
					return nil, fmt.Errorf("%w: listing entry is not an immediate child", errUnsafeListing)
				}
			case cleaned == child:
			default:
				return nil, fmt.Errorf("%w: listing entry is not an immediate child", errUnsafeListing)
			}
		}
		if seen[child] {
			return nil, fmt.Errorf("%w: duplicate listing entry", errUnsafeListing)
		}
		seen[child] = true
		out = append(out, model.FileEntry{
			Path: child, Name: name, IsDir: item.IsDir(), Size: item.SizeValue(),
		})
	}
	return out, nil
}

package devprovider

import (
	"context"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

type storedFile struct {
	data    []byte
	version uint64
}

func (r *Reference) ReadFile(_ context.Context, providerID, target string) (model.FileData, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files := r.files[providerID]
	if files == nil {
		return model.FileData{}, provider.ErrNotFound
	}
	file, ok := files[target]
	if !ok {
		return model.FileData{}, provider.ErrNotFound
	}
	return model.FileData{
		Path: target, Name: path.Base(target),
		Data: append([]byte(nil), file.data...), Version: strconv.FormatUint(file.version, 10),
	}, nil
}

func (r *Reference) WriteFile(_ context.Context, req provider.WriteFileRequest) (model.FileEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files := r.files[req.ProviderID]
	if files == nil {
		return model.FileEntry{}, provider.ErrNotFound
	}
	if req.ExpectedVersion != "" {
		current, ok := files[req.Path]
		if !ok || strconv.FormatUint(current.version, 10) != req.ExpectedVersion {
			return model.FileEntry{}, provider.ErrConflict
		}
	}
	r.versions[req.ProviderID]++
	version := r.versions[req.ProviderID]
	files[req.Path] = storedFile{data: append([]byte(nil), req.Data...), version: version}
	return model.FileEntry{
		Path: req.Path, Name: path.Base(req.Path), Size: int64(len(req.Data)),
		Version: strconv.FormatUint(version, 10),
	}, nil
}

func (r *Reference) ListFiles(_ context.Context, providerID, root string) ([]model.FileEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files := r.files[providerID]
	if files == nil {
		return nil, provider.ErrNotFound
	}
	prefix := ""
	if root != "" {
		prefix = root + "/"
	}
	seen := map[string]model.FileEntry{}
	for name, file := range files {
		if root != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		rest := name
		if root != "" {
			rest = strings.TrimPrefix(name, prefix)
		}
		if rest == "" {
			continue
		}
		parts := strings.SplitN(rest, "/", 2)
		child := parts[0]
		if root != "" {
			child = path.Join(root, child)
		}
		if len(parts) == 1 {
			seen[child] = model.FileEntry{
				Path: child, Name: parts[0], Size: int64(len(file.data)),
				Version: strconv.FormatUint(file.version, 10),
			}
		} else {
			seen[child] = model.FileEntry{Path: child, Name: parts[0], IsDir: true}
		}
	}
	out := make([]model.FileEntry, 0, len(seen))
	for _, entry := range seen {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func (r *Reference) DeleteFile(_ context.Context, providerID, target string, recursive bool) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files := r.files[providerID]
	if files == nil {
		return false, provider.ErrNotFound
	}
	if _, ok := files[target]; ok {
		delete(files, target)
		return true, nil
	}
	prefix := target + "/"
	found := false
	for name := range files {
		if strings.HasPrefix(name, prefix) {
			found = true
			break
		}
	}
	if !found {
		return false, provider.ErrNotFound
	}
	if !recursive {
		return false, provider.ErrConflict
	}
	for name := range files {
		if strings.HasPrefix(name, prefix) {
			delete(files, name)
		}
	}
	return true, nil
}

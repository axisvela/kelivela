package e2b

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/axisvela/kelivela/backend/internal/provider"
)

func e2bFeedbackProvider(t *testing.T, handler http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return testProvider(t, server)
}

func TestDestroyUsesKillEndpointAndConfirmsStillExists(t *testing.T) {
	var sawInfo bool
	p := e2bFeedbackProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete && r.URL.Path == "/sandboxes/e2b-1":
			http.NotFound(w, r)
		case r.Method == http.MethodGet && r.URL.Path == "/sandboxes/e2b-1":
			sawInfo = true
			_ = json.NewEncoder(w).Encode(map[string]string{"sandboxID": "e2b-1"})
		default:
			http.NotFound(w, r)
		}
	})
	err := p.Destroy(context.Background(), provider.DestroyRequest{ProviderID: "e2b-1"})
	if err == nil || !strings.Contains(err.Error(), "still exists") {
		t.Fatalf("destroy error = %v, want still exists", err)
	}
	if !sawInfo {
		t.Fatal("destroy did not confirm sandbox absence")
	}
}

func TestDestroyAcceptsConfirmedNotFound(t *testing.T) {
	p := e2bFeedbackProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodDelete || r.Method == http.MethodGet) && r.URL.Path == "/sandboxes/e2b-1" {
			http.NotFound(w, r)
			return
		}
		http.NotFound(w, r)
	})
	if err := p.Destroy(context.Background(), provider.DestroyRequest{ProviderID: "e2b-1"}); err != nil {
		t.Fatal(err)
	}
}

func TestListEntriesNormalizesAbsoluteChildPaths(t *testing.T) {
	var listed string
	p := e2bFeedbackProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/sandboxes/e2b-1/connect":
			_ = json.NewEncoder(w).Encode(map[string]string{"sandboxID": "e2b-1", "envdAccessToken": "token"})
		case r.Method == http.MethodPost && r.URL.Path == "/filesystem.Filesystem/ListDir":
			var request struct {
				Path string `json:"path"`
			}
			_ = json.NewDecoder(r.Body).Decode(&request)
			listed = request.Path
			if request.Path == "." {
				_ = json.NewEncoder(w).Encode(map[string]any{"entries": []map[string]any{
					{"name": "praxo-conformance", "path": "/home/user/praxo-conformance", "type": "FILE_TYPE_DIRECTORY"},
				}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"entries": []map[string]any{
				{"name": "file.txt", "path": "/home/user/praxo-conformance/file.txt", "type": "FILE_TYPE_FILE", "size": "12"},
				{"name": "nested", "path": "/home/user/praxo-conformance/nested", "type": "FILE_TYPE_DIRECTORY"},
			}})
		default:
			http.NotFound(w, r)
		}
	})
	entries, err := p.ListFiles(context.Background(), "e2b-1", "praxo-conformance")
	if err != nil {
		t.Fatal(err)
	}
	if listed != "praxo-conformance" {
		t.Fatalf("listed path = %q", listed)
	}
	if len(entries) != 2 || entries[0].Path != "praxo-conformance/file.txt" || entries[0].Name != "file.txt" || entries[0].Size != 12 || entries[1].Path != "praxo-conformance/nested" || !entries[1].IsDir {
		t.Fatalf("entries = %#v", entries)
	}
	entries, err = p.ListFiles(context.Background(), "e2b-1", "")
	if err != nil {
		t.Fatal(err)
	}
	if listed != "." {
		t.Fatalf("root listed path = %q", listed)
	}
	if len(entries) != 1 || entries[0].Path != "praxo-conformance" || !entries[0].IsDir {
		t.Fatalf("root entries = %#v", entries)
	}
}

func TestListEntriesRejectsUnsafeChildren(t *testing.T) {
	cases := []struct {
		name    string
		entries []entryInfo
	}{
		{name: "outside absolute", entries: []entryInfo{{Name: "file.txt", Path: "/home/user/other/file.txt"}}},
		{name: "outside relative", entries: []entryInfo{{Name: "file.txt", Path: "other/file.txt"}}},
		{name: "parent traversal", entries: []entryInfo{{Name: "..", Path: "../outside"}}},
		{name: "nested child", entries: []entryInfo{{Name: "file.txt", Path: "root/sub/file.txt"}}},
		{name: "duplicate", entries: []entryInfo{
			{Name: "file.txt", Path: "/home/user/root/file.txt"},
			{Name: "file.txt", Path: "root/file.txt"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := normalizeListEntries("root", tc.entries)
			if !errors.Is(err, errUnsafeListing) {
				t.Fatalf("error = %v, want unsafe listing", err)
			}
		})
	}
}

func TestDeleteFileUnsafeListingDoesNotRemove(t *testing.T) {
	removed := 0
	p := e2bFeedbackProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/sandboxes/e2b-1/connect":
			_ = json.NewEncoder(w).Encode(map[string]string{"sandboxID": "e2b-1", "envdAccessToken": "token"})
		case r.Method == http.MethodPost && r.URL.Path == "/filesystem.Filesystem/ListDir":
			_ = json.NewEncoder(w).Encode(map[string]any{"entries": []map[string]any{
				{"name": "outside", "path": "/home/user/outside", "type": "FILE_TYPE_FILE"},
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/filesystem.Filesystem/Remove":
			removed++
		default:
			http.NotFound(w, r)
		}
	})
	deleted, err := p.DeleteFile(context.Background(), "e2b-1", "root", true)
	if !errors.Is(err, errUnsafeListing) || deleted || removed != 0 {
		t.Fatalf("deleted=%v err=%v removed=%d", deleted, err, removed)
	}
}

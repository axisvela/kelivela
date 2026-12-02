package model

type FileEntry struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	Version string `json:"version,omitempty"`
}

type FileContent struct {
	Path          string `json:"path"`
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	Version       string `json:"version,omitempty"`
	ContentBase64 string `json:"contentBase64"`
}

type WriteFileRequest struct {
	ContentBase64   string `json:"contentBase64"`
	ExpectedVersion string `json:"expectedVersion,omitempty"`
}

type ListEntriesResponse struct {
	Entries []FileEntry `json:"entries"`
}

type FileData struct {
	Path    string
	Name    string
	Data    []byte
	Version string
}

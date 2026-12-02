package e2b

import (
	"encoding/json"
	"strconv"
)

type entryInfo struct {
	Name         string          `json:"name"`
	Path         string          `json:"path"`
	Type         string          `json:"type"`
	Size         json.RawMessage `json:"size"`
	ModifiedTime string          `json:"modifiedTime"`
}

func (e entryInfo) IsDir() bool {
	return e.Type == "FILE_TYPE_DIRECTORY" || e.Type == "directory"
}

func (e entryInfo) SizeValue() int64 {
	if len(e.Size) == 0 {
		return 0
	}
	var number json.Number
	if err := json.Unmarshal(e.Size, &number); err == nil {
		value, _ := number.Int64()
		return value
	}
	var text string
	if err := json.Unmarshal(e.Size, &text); err == nil {
		value, _ := strconv.ParseInt(text, 10, 64)
		return value
	}
	return 0
}

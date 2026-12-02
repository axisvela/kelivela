package e2b

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/axisvela/kelivela/backend/internal/provider"
)

func connectFrame(payload any) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	frame := make([]byte, 5+len(raw))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(raw)))
	copy(frame[5:], raw)
	return frame, nil
}

func decodeProcess(reader io.Reader) (provider.ExecResult, error) {
	result := provider.ExecResult{}
	ended := false
	var total int64
	var stdout, stderr strings.Builder
	for {
		header := make([]byte, 5)
		if _, err := io.ReadFull(reader, header); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return provider.ExecResult{}, err
		}
		flags := header[0]
		length := int64(binary.BigEndian.Uint32(header[1:5]))
		if length > maxProcessFrame || total+length > maxProcessOutput {
			return provider.ExecResult{}, errors.New("e2b: process output exceeds byte budget")
		}
		total += length
		payload := make([]byte, length)
		if _, err := io.ReadFull(reader, payload); err != nil {
			return provider.ExecResult{}, err
		}
		var message struct {
			Event *struct {
				Data *struct {
					Stdout string `json:"stdout"`
					Stderr string `json:"stderr"`
				} `json:"data"`
				End *struct {
					ExitCode int     `json:"exitCode"`
					Exited   bool    `json:"exited"`
					Error    *string `json:"error"`
				} `json:"end"`
			} `json:"event"`
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &message); err != nil {
			return provider.ExecResult{}, err
		}
		if message.Error != nil {
			return provider.ExecResult{}, fmt.Errorf("e2b: process error")
		}
		if message.Event != nil {
			if message.Event.Data != nil {
				text, err := decodeText(message.Event.Data.Stdout)
				if err != nil || stdout.Len()+len(text) > maxProcessOutput {
					return provider.ExecResult{}, errors.New("e2b: stdout exceeds byte budget")
				}
				stdout.WriteString(text)
				text, err = decodeText(message.Event.Data.Stderr)
				if err != nil || stderr.Len()+len(text) > maxProcessOutput {
					return provider.ExecResult{}, errors.New("e2b: stderr exceeds byte budget")
				}
				stderr.WriteString(text)
			}
			if message.Event.End != nil {
				ended = true
				result.ExitCode = message.Event.End.ExitCode
				if message.Event.End.Error != nil {
					return provider.ExecResult{}, errors.New("e2b: process failed")
				}
			}
		}
		if flags&2 != 0 {
			break
		}
	}
	if !ended {
		return provider.ExecResult{}, errors.New("e2b: process stream ended without a result")
	}
	result.Stdout = stdout.String()
	result.Stderr = stderr.String()
	return result, nil
}

func decodeText(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

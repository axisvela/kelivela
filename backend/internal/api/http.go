package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"sync/atomic"

	"github.com/axisvela/kelivela/backend/internal/core"
	"github.com/axisvela/kelivela/backend/internal/model"
)

const maxRequestBytes = 8 << 20

var resourceID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

type Server struct {
	service *core.Service
	auth    Authenticator
	nextID  atomic.Uint64
}

func New(service *core.Service, auth Authenticator) http.Handler {
	if auth == nil {
		auth = rejectAll{}
	}
	server := &Server{service: service, auth: auth}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sandbox/v1/info", server.wrap(false, server.info))
	mux.HandleFunc("POST /sandbox/v1/sandboxes", server.wrap(true, server.createSandbox))
	mux.HandleFunc("GET /sandbox/v1/sandboxes/{sandboxId}", server.wrap(true, server.getSandbox))
	mux.HandleFunc("POST /sandbox/v1/sandboxes/{sandboxId}/attach", server.wrap(true, server.attachSandbox))
	mux.HandleFunc("POST /sandbox/v1/sandboxes/{sandboxId}/close", server.wrap(true, server.closeSandbox))
	mux.HandleFunc("POST /sandbox/v1/sandboxes/{sandboxId}/operations", server.wrap(true, server.submitOperation))
	mux.HandleFunc("GET /sandbox/v1/sandboxes/{sandboxId}/files", server.wrap(true, server.readFile))
	mux.HandleFunc("PUT /sandbox/v1/sandboxes/{sandboxId}/files", server.wrap(true, server.writeFile))
	mux.HandleFunc("DELETE /sandbox/v1/sandboxes/{sandboxId}/files", server.wrap(true, server.deleteFile))
	mux.HandleFunc("GET /sandbox/v1/sandboxes/{sandboxId}/entries", server.wrap(true, server.listEntries))
	mux.HandleFunc("GET /sandbox/v1/operations/{operationId}", server.wrap(true, server.getOperation))
	mux.HandleFunc("POST /sandbox/v1/operations/{operationId}/cancel", server.wrap(true, server.cancelOperation))
	return mux
}

type rejectAll struct{}

func (rejectAll) Authenticate(*http.Request) (model.Principal, error) {
	return model.Principal{}, errUnauthenticated
}

type requestContext struct {
	requestID string
	principal model.Principal
}

type handlerFunc func(http.ResponseWriter, *http.Request, requestContext)

func (s *Server) wrap(authenticated bool, fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := requestContext{requestID: fmt.Sprintf("req-%d", s.nextID.Add(1))}
		w.Header().Set("X-Request-Id", ctx.requestID)
		if authenticated {
			principal, err := s.auth.Authenticate(r)
			if err != nil {
				writeError(w, ctx.requestID, model.NewError(model.CodeUnauthenticated, "authentication failed"))
				return
			}
			ctx.principal = principal
		}
		fn(w, r, ctx)
	}
}

func (s *Server) info(w http.ResponseWriter, _ *http.Request, _ requestContext) {
	writeJSON(w, http.StatusOK, s.service.Info())
}

func (s *Server) createSandbox(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	key := r.Header.Get("Idempotency-Key")
	var req model.CreateSandboxRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	sandbox, created, err := s.service.Create(r.Context(), ctx.principal, key, req)
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusAccepted
	}
	w.Header().Set("Location", "/sandbox/v1/sandboxes/"+sandbox.ID)
	writeJSON(w, status, sandbox)
}

func (s *Server) getSandbox(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("sandboxId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	sandbox, err := s.service.GetSandbox(r.Context(), ctx.principal, id)
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	writeJSON(w, http.StatusOK, sandbox)
}

func (s *Server) attachSandbox(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("sandboxId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	sandbox, err := s.service.AttachSandbox(r.Context(), ctx.principal, id)
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	writeJSON(w, http.StatusOK, sandbox)
}

func (s *Server) closeSandbox(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("sandboxId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	sandbox, closed, err := s.service.Close(r.Context(), ctx.principal, id, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	status := http.StatusAccepted
	if closed {
		status = http.StatusOK
	}
	w.Header().Set("Location", "/sandbox/v1/sandboxes/"+sandbox.ID)
	writeJSON(w, status, sandbox)
}

func (s *Server) submitOperation(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("sandboxId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	var req model.SubmitOperationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	op, _, err := s.service.Submit(r.Context(), ctx.principal, id, r.Header.Get("Idempotency-Key"), req)
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	w.Header().Set("Location", "/sandbox/v1/operations/"+op.ID)
	writeJSON(w, http.StatusAccepted, op)
}

func (s *Server) getOperation(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("operationId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	op, err := s.service.GetOperation(r.Context(), ctx.principal, id)
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	writeJSON(w, http.StatusOK, op)
}

func (s *Server) cancelOperation(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("operationId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	op, err := s.service.Cancel(r.Context(), ctx.principal, id, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	writeJSON(w, http.StatusOK, op)
}

func (s *Server) readFile(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("sandboxId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	content, err := s.service.ReadFile(r.Context(), ctx.principal, id, r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	writeJSON(w, http.StatusOK, content)
}

func (s *Server) writeFile(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("sandboxId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	var req model.WriteFileRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	data, err := base64.StdEncoding.Strict().DecodeString(req.ContentBase64)
	if err != nil {
		writeError(w, ctx.requestID, model.NewError(model.CodeInvalidArgument, "contentBase64 is invalid"))
		return
	}
	entry, err := s.service.WriteFile(r.Context(), ctx.principal, id, r.URL.Query().Get("path"), data, req.ExpectedVersion)
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) listEntries(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("sandboxId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	entries, err := s.service.ListFiles(r.Context(), ctx.principal, id, r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	if entries == nil {
		entries = []model.FileEntry{}
	}
	writeJSON(w, http.StatusOK, model.ListEntriesResponse{Entries: entries})
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request, ctx requestContext) {
	id, err := pathID(r.PathValue("sandboxId"))
	if err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	recursive, _ := strconv.ParseBool(r.URL.Query().Get("recursive"))
	if err := s.service.DeleteFile(r.Context(), ctx.principal, id, r.URL.Query().Get("path"), recursive); err != nil {
		writeError(w, ctx.requestID, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func pathID(value string) (string, error) {
	if !resourceID.MatchString(value) {
		return "", model.NewError(model.CodeInvalidArgument, "invalid resource identifier")
	}
	return value, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return model.NewError(model.CodeResourceExhausted, "request body exceeds the transport limit")
		}
		return model.NewError(model.CodeInvalidArgument, "invalid JSON request")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return model.NewError(model.CodeInvalidArgument, "request must contain one JSON value")
	}
	return nil
}

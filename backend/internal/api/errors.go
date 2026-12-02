package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/axisvela/kelivela/backend/internal/model"
)

type errorBody struct {
	Code      model.ErrorCode `json:"code"`
	Message   string          `json:"message"`
	RequestID string          `json:"requestId"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

func statusFor(code model.ErrorCode) int {
	switch code {
	case model.CodeInvalidArgument:
		return http.StatusBadRequest
	case model.CodeUnauthenticated:
		return http.StatusUnauthorized
	case model.CodePermissionDenied:
		return http.StatusForbidden
	case model.CodeNotFound:
		return http.StatusNotFound
	case model.CodeConflict:
		return http.StatusConflict
	case model.CodeCapabilityUnsupported:
		return http.StatusUnprocessableEntity
	case model.CodeResourceExhausted:
		return http.StatusRequestEntityTooLarge
	case model.CodeUnavailable, model.CodeOutcomeUnknown:
		return http.StatusServiceUnavailable
	case model.CodeDeadlineExceeded:
		return http.StatusGatewayTimeout
	default:
		return http.StatusInternalServerError
	}
}

func writeError(w http.ResponseWriter, requestID string, err error) {
	var serviceErr *model.Error
	if !errors.As(err, &serviceErr) {
		serviceErr = model.NewError(model.CodeUnavailable, "internal error")
	}
	status := statusFor(serviceErr.Code)
	writeJSON(w, status, errorEnvelope{Error: errorBody{
		Code: serviceErr.Code, Message: serviceErr.Message, RequestID: requestID,
	}})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

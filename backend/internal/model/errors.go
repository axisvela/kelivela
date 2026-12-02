package model

import (
	"errors"
	"fmt"
)

type ErrorCode string

const (
	CodeInvalidArgument       ErrorCode = "INVALID_ARGUMENT"
	CodeUnauthenticated       ErrorCode = "UNAUTHENTICATED"
	CodePermissionDenied      ErrorCode = "PERMISSION_DENIED"
	CodeNotFound              ErrorCode = "NOT_FOUND"
	CodeConflict              ErrorCode = "CONFLICT"
	CodeCapabilityUnsupported ErrorCode = "CAPABILITY_UNSUPPORTED"
	CodeResourceExhausted     ErrorCode = "RESOURCE_EXHAUSTED"
	CodeUnavailable           ErrorCode = "UNAVAILABLE"
	CodeDeadlineExceeded      ErrorCode = "DEADLINE_EXCEEDED"
	CodeOutcomeUnknown        ErrorCode = "OUTCOME_UNKNOWN"
	CodeExecutionFailed       ErrorCode = "EXECUTION_FAILED"
)

type Error struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("kelivela: %s: %s", e.Code, e.Message)
}

func NewError(code ErrorCode, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func ErrorCodeOf(err error) (ErrorCode, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target.Code, true
	}
	return "", false
}

func IsClientError(err error) bool {
	code, ok := ErrorCodeOf(err)
	if !ok {
		return false
	}
	switch code {
	case CodeInvalidArgument, CodeUnauthenticated, CodePermissionDenied,
		CodeNotFound, CodeConflict, CodeCapabilityUnsupported,
		CodeResourceExhausted, CodeDeadlineExceeded:
		return true
	default:
		return false
	}
}

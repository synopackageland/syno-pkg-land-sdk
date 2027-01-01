// Package fault classifies errors for the SDK's request and job loggers.
package fault

import (
	"context"
	"errors"
)

// Mark overrides the classification of err.
func Mark(err error, unexpected bool) error {
	if err == nil {
		return nil
	}
	return &marked{err, unexpected}
}

type marked struct {
	error
	unexpected bool
}

func (e *marked) Unwrap() error { return e.error }

func IsUnexpected(err error) bool {
	if err == nil {
		return false
	}
	var mark *marked
	if errors.As(err, &mark) {
		return mark.unexpected
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var classified interface{ UnexpectedFailure() bool }
	return !errors.As(err, &classified) || classified.UnexpectedFailure()
}

func UnexpectedCode(code string) bool {
	switch code {
	case "internal", "auth_unavailable", "unavailable", "service_unavailable", "app_unavailable",
		"request_timeout", "bad_response", "storage_error", "audit_unavailable":
		return true
	}
	return false
}

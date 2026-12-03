// Package dsmverify classifies temporary failures of read-only DSM checks.
package dsmverify

import (
	"context"
	"errors"
	"io"
	"net"
	"os/exec"
	"syscall"
)

var ErrBridgeUnavailable = errors.New("DSM native verification bridge returned no decision")

type failure struct {
	stage string
	cause error
}

func (e *failure) Error() string { return e.cause.Error() }
func (e *failure) Unwrap() error { return e.cause }

func At(stage string, err error) error {
	if err == nil || Stage(err, "") != "" {
		return err
	}
	return &failure{stage: stage, cause: err}
}

func Stage(err error, fallback string) string {
	var f *failure
	if errors.As(err, &f) {
		return f.stage
	}
	return fallback
}

// Class returns a fixed, credential-free retry class. Unknown failures stay
// final: error strings, command output and authorization answers are not codes.
func Class(err error) string {
	switch {
	case err == nil, errors.Is(err, context.Canceled):
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, ErrBridgeUnavailable):
		return "bridge_unavailable"
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ECONNABORTED), errors.Is(err, syscall.EPIPE):
		return "connection"
	case errors.Is(err, syscall.EAGAIN), errors.Is(err, syscall.EBUSY), errors.Is(err, syscall.ENOMEM), errors.Is(err, syscall.EMFILE), errors.Is(err, syscall.ENFILE), errors.Is(err, syscall.EINTR):
		return "busy"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, exec.ErrWaitDelay):
		return "truncated"
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "timeout"
	}
	return ""
}

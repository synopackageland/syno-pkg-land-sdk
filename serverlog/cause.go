package serverlog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"syscall"
)

// Cause attaches a safe cause to err for the failure line: a token of 1 to 40
// characters from [a-z0-9_.-] that names a class, never a value, for example
// "db.locked", "upstream.timeout" or "quota.full". An invalid cause is
// replaced by "app". err keeps its message, code and Unwrap chain.
func Cause(err error, cause string) error {
	if err == nil {
		return nil
	}
	if !validCause(cause) {
		cause = "app"
	}
	return &causedError{err, cause}
}

type causedError struct {
	err   error
	cause string
}

func (e *causedError) Error() string { return e.err.Error() }
func (e *causedError) Unwrap() error { return e.err }

func validCause(s string) bool {
	if len(s) == 0 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

// CauseOf returns the cause written for err: the one Cause attached, else a
// class read from the error's type, never from its text: "deadline",
// "canceled", an errno name such as "enospc" or "econnrefused", "not_exist",
// "permission", "net_timeout", "net", "fs", "json", "sql_no_rows", "eof";
// else "error". It returns "" for nil.
func CauseOf(err error) string {
	if err == nil {
		return ""
	}
	var c *causedError
	if errors.As(err, &c) {
		return c.cause
	}
	var p *panicError
	if errors.As(err, &p) {
		return "panic"
	}
	var errno syscall.Errno
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &errno):
		if name := errnoName(errno); name != "" {
			return name
		}
		return "errno"
	case errors.Is(err, fs.ErrNotExist):
		return "not_exist"
	case errors.Is(err, fs.ErrPermission):
		return "permission"
	case errors.Is(err, sql.ErrNoRows):
		return "sql_no_rows"
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return "net_timeout"
		}
		return "net"
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return "fs"
	}
	var syntax *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &typeErr) {
		return "json"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "eof"
	}
	return "error"
}

func errnoName(e syscall.Errno) string {
	switch e {
	case syscall.ENOSPC:
		return "enospc"
	case syscall.EACCES:
		return "eacces"
	case syscall.EPERM:
		return "eperm"
	case syscall.ENOENT:
		return "enoent"
	case syscall.EIO:
		return "eio"
	case syscall.EROFS:
		return "erofs"
	case syscall.EEXIST:
		return "eexist"
	case syscall.ENOTDIR:
		return "enotdir"
	case syscall.EISDIR:
		return "eisdir"
	case syscall.EMFILE:
		return "emfile"
	case syscall.ENFILE:
		return "enfile"
	case syscall.EPIPE:
		return "epipe"
	case syscall.ECONNREFUSED:
		return "econnrefused"
	case syscall.ECONNRESET:
		return "econnreset"
	case syscall.ETIMEDOUT:
		return "etimedout"
	case syscall.EAGAIN:
		return "eagain"
	}
	return ""
}

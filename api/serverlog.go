package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
)

// DefaultSlowRequest is the slow limit of WithServerLog unless SlowAfter or
// SlowRoute sets another.
const DefaultSlowRequest = 3 * time.Second

type serverLogOptions struct {
	slow   time.Duration
	routes map[string]time.Duration
}

// ServerLogOption configures WithServerLog.
type ServerLogOption func(*serverLogOptions)

// SlowAfter sets the App's slow limit: a successful request that takes longer
// writes one WARN line. A limit that is not positive panics at startup.
func SlowAfter(d time.Duration) ServerLogOption {
	if d <= 0 {
		panic("api.SlowAfter must be positive")
	}
	return func(o *serverLogOptions) { o.slow = d }
}

// SlowRoute sets the slow limit of one method; d <= 0 means the method is
// never slow (a long poll or a stream). HTTP transfers (HandleStream,
// HandleHTTP) and requests that call serverlog.NoSlow are never slow.
func SlowRoute(method string, d time.Duration) ServerLogOption {
	return func(o *serverLogOptions) {
		if o.routes == nil {
			o.routes = map[string]time.Duration{}
		}
		o.routes[method] = d
	}
}

// WithServerLog writes the App's one server log line per request that fails
// unexpectedly (ERROR) or is slow (WARN), and nothing for success or an
// expected refusal. Wrap the App's Server with it, inside
// WithRequestDeadline, the same way as WithObserver (the two share one
// record). Without it the Server still writes the ERROR line of a failure,
// with its error number; WithServerLog adds the slow line, the limits and the
// time spent before the Server.
func WithServerLog(next http.Handler, opts ...ServerLogOption) http.Handler {
	o := serverLogOptions{slow: DefaultSlowRequest}
	for _, opt := range opts {
		opt(&o)
	}
	return &serverLogHandler{next: next, opts: o}
}

type serverLogHandler struct {
	next http.Handler
	opts serverLogOptions
}

func (h *serverLogHandler) Unwrap() http.Handler { return h.next }
func (h *serverLogHandler) IntegrationRoute(r *http.Request) string {
	return IntegrationRouteMethod(h.next, r)
}
func (h *serverLogHandler) HTTPRoute(r *http.Request) string { return HTTPRouteMethod(h.next, r) }
func (h *serverLogHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.next.ServeHTTP(w, r) // contract: implementation follows
}

// Unexpected marks err as an unexpected failure: the response carries an
// error number and the server log gets its line, whatever the code.
func Unexpected(err error) error {
	if err == nil {
		return nil
	}
	return &markedError{err, true}
}

// Expected marks err as an expected refusal: no number, no line, whatever
// the code (for example an App's own "internal"-looking code for a state the
// user can fix).
func Expected(err error) error {
	if err == nil {
		return nil
	}
	return &markedError{err, false}
}

type markedError struct {
	err        error
	unexpected bool
}

func (e *markedError) Error() string { return e.err.Error() }
func (e *markedError) Unwrap() error { return e.err }

// IsUnexpected is the one place that decides whether a failure is
// unexpected. A mark from Unexpected or Expected decides first. Otherwise an
// error that is not an *Error (reported as "internal") is unexpected, and an
// *Error is unexpected only for the codes internal, auth_unavailable,
// unavailable, service_unavailable, app_unavailable, request_timeout,
// bad_response, storage_error and audit_unavailable. Every other code — no
// permission, wrong input, sign in again, cancelled by the caller, not found,
// an App's own refusal — is expected.
func IsUnexpected(err error) bool {
	if err == nil {
		return false
	}
	var marked *markedError
	if errors.As(err, &marked) {
		return marked.unexpected
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		return true
	}
	return unexpectedCode(apiErr.Code)
}

func unexpectedCode(code string) bool {
	switch code {
	case "internal", "auth_unavailable", "unavailable", "service_unavailable", "app_unavailable",
		"request_timeout", "bad_response", "storage_error", "audit_unavailable":
		return true
	}
	return false
}

// Relay turns an error envelope another process of the App answered (its
// daemon, AI service or a peer it trusts) into the error this process
// returns: code, message, details and the error number stay as they were,
// and this process writes no second line for it — the process that failed
// wrote it. ref must have the format of serverlog.Ref (ParseRef); another
// value is dropped. Never relay an envelope the browser sent.
func Relay(code, message string, details any, ref string) error {
	e := &Error{Code: code, Message: message}
	var err error = e
	if details != nil {
		err = WithDetails(e, details)
	}
	r, _ := serverlog.ParseRef(ref)
	return &relayedError{err: err, ref: r}
}

type relayedError struct {
	err error
	ref serverlog.Ref
}

func (e *relayedError) Error() string { return e.err.Error() }
func (e *relayedError) Unwrap() error { return e.err }

// LogDetailRoutes are the SDK's administrator routes for the App's detail
// categories: log.detail.status reads the state and log.detail.set switches
// categories on for 30 minutes or all off. Register them with the App's
// other routes; their permission (administrators) comes from the SDK policy,
// and each also checks the caller is an administrator.
func LogDetailRoutes(d *serverlog.Details) []Route {
	return []Route{
		Handle(LogDetailStatusMethod, func(ctx context.Context, caller Caller, params json.RawMessage) (any, error) {
			if err := RequireAdmin(caller); err != nil {
				return nil, err
			}
			return d.Status(), nil
		}),
		Handle(LogDetailSetMethod, func(ctx context.Context, caller Caller, params json.RawMessage) (any, error) {
			if err := RequireAdmin(caller); err != nil {
				return nil, err
			}
			var req LogDetailSet
			if err := decodeStrict(params, &req); err != nil || req.Categories == nil {
				return nil, BadRequest(`params must be {"categories": [...]}`)
			}
			return d.Set(ctx, caller.User(), req.Categories)
		}),
	}
}

// Route names of LogDetailRoutes.
const (
	LogDetailStatusMethod = "log.detail.status"
	LogDetailSetMethod    = "log.detail.set"
)

// LogDetailSet is the params of log.detail.set: the categories to switch on
// for 30 minutes; [] switches all off now. The result of both routes is
// serverlog.Status.
type LogDetailSet struct {
	Categories []string `json:"categories"`
}

func decodeStrict(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

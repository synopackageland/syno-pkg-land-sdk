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
	w, r, seen, owner := observe(w, r)
	seen.mu.Lock()
	if seen.slow == nil {
		seen.slow = &h.opts
	}
	seen.mu.Unlock()
	if owner {
		// Deferred, so a handler that aborts (http.ErrAbortHandler) keeps a
		// line it noted; the panic goes on.
		defer seen.finish()
	}
	h.next.ServeHTTP(w, r)
}

// finish writes the request's one line, if any: the failure noted, else a
// slow line when WithServerLog set limits. The owner calls it once.
func (seen *observation) finish() {
	t := seen.log.Finish(time.Now())
	seen.mu.Lock()
	failure, slow, transfer := seen.failure, seen.slow, seen.transfer
	op, code := seen.method, seen.code
	if seen.inBatch && op == "" {
		op = "batch"
	}
	status := seen.response.status
	seen.mu.Unlock()
	if status == 0 {
		status = http.StatusOK
	}
	switch {
	case failure != nil:
		f := *failure
		f.Status = status
		seen.log.WriteFailure(f, t)
	case slow != nil && code == "" && !transfer && !t.NoSlow:
		limit := slow.slow
		if d, ok := slow.routes[op]; ok {
			limit = d
		}
		if limit > 0 && t.Duration > limit {
			seen.log.WriteSlow(op, limit, status, t)
		}
	}
	serverlog.FlushDetails()
}

// noteError records an error the SDK answers with and returns the number the
// response carries: the one place that applies IsUnexpected to a response.
// Without a record (a writer outside every SDK handler) an unexpected
// failure writes its line at once.
func noteError(w http.ResponseWriter, err error) (*Error, serverlog.Ref) {
	e := asError(err)
	seen := observationIn(w)
	var relayed *relayedError
	if errors.As(err, &relayed) {
		if seen != nil {
			seen.mu.Lock()
			seen.code = e.Code
			if relayed.ref != "" {
				seen.ref = relayed.ref
			}
			seen.mu.Unlock()
			if relayed.ref != "" {
				seen.log.Adopt(relayed.ref)
			}
		}
		return e, relayed.ref
	}
	if !IsUnexpected(err) {
		if seen != nil {
			noteCode(w, e.Code)
		}
		return e, ""
	}
	if seen == nil {
		return e, serverlog.Failed(context.Background(), "", e.Code, causeOf(err, ""))
	}
	seen.mu.Lock()
	op, cause := seen.method, causeOf(err, seen.cause)
	seen.mu.Unlock()
	ref := seen.log.FailureRef(op, e.Code, cause)
	seen.mu.Lock()
	seen.code, seen.ref = e.Code, ref
	if seen.failure == nil {
		seen.failure = &serverlog.Failure{Op: op, Code: e.Code, Cause: cause, At: serverlog.AtOf(err)}
	}
	seen.mu.Unlock()
	return e, ref
}

// noteStartedFailure records a transfer that failed after its response
// started: the browser saw no error, the line says started=true. A browser
// that went away (a write to it failed) is normal and writes nothing.
func noteStartedFailure(w *transferResponse, ctx context.Context, err error) {
	if w.clientGone || errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) || !IsUnexpected(err) {
		return
	}
	e := asError(err)
	seen := observationIn(w)
	if seen == nil {
		serverlog.FailedWith(ctx, "", e.Code, err)
		return
	}
	seen.mu.Lock()
	defer seen.mu.Unlock()
	if seen.failure == nil {
		seen.failure = &serverlog.Failure{Op: seen.method, Code: e.Code, Cause: causeOf(err, seen.cause), Started: true, At: serverlog.AtOf(err)}
	}
}

// noteCause keeps a cause for the failure the request may answer next, for
// example the class of a sign-in service error.
func noteCause(r *http.Request, cause string) {
	if seen := observationOf(r); seen != nil {
		seen.mu.Lock()
		seen.cause = cause
		seen.mu.Unlock()
	}
}

// noteTransfer marks an HTTP transfer, which is never slow.
func noteTransfer(r *http.Request) {
	if seen := observationOf(r); seen != nil {
		seen.mu.Lock()
		seen.transfer = true
		seen.mu.Unlock()
	}
}

// noteBatchFailures gives every unexpected failure of a batch the request's
// number and records one line for them: the first failed method, and how
// many more failed.
func noteBatchFailures(w http.ResponseWriter, calls []BatchCall, out []BatchResult) {
	seen := observationIn(w)
	first, more := -1, 0
	for i, result := range out {
		if result.Error == nil || result.Error.fault == faultRelayed || !result.Error.unexpected() {
			continue
		}
		if first < 0 {
			first = i
		} else {
			more++
		}
	}
	if first < 0 {
		return
	}
	e := out[first].Error
	var ref serverlog.Ref
	if seen == nil {
		ref = serverlog.Failed(context.Background(), calls[first].Method, e.Code, e.cause)
	} else {
		ref = seen.log.FailureRef(calls[first].Method, e.Code, e.cause)
		seen.mu.Lock()
		seen.ref = ref
		if seen.failure == nil {
			seen.failure = &serverlog.Failure{Op: calls[first].Method, Code: e.Code, Cause: e.cause, More: more, At: e.at}
		}
		seen.mu.Unlock()
	}
	for i, result := range out {
		if result.Error != nil && result.Error.fault != faultRelayed && result.Error.unexpected() {
			// A copy: the App may return a shared *BatchError.
			copied := *result.Error
			copied.Ref = string(ref)
			out[i].Error = &copied
		}
	}
}

// causeOf is the cause written for err: one attached with serverlog.Cause,
// else noted, else the class of an error that is not an *Error.
func causeOf(err error, noted string) string {
	c := serverlog.CauseOf(err)
	var apiErr *Error
	if c == "error" && errors.As(err, &apiErr) {
		c = ""
	}
	if c == "" || c == "error" && noted != "" {
		return noted
	}
	return c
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
			status, err := d.Set(ctx, caller.User(), req.Categories)
			switch {
			case errors.Is(err, serverlog.ErrAudit):
				return nil, serverlog.Cause(&Error{"audit_unavailable", "the change could not be recorded in the audit log, so it was not applied"}, "audit")
			case errors.Is(err, serverlog.ErrUnknownCategory):
				return nil, BadRequest("unknown detail category")
			case err != nil:
				return nil, err
			}
			return status, nil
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

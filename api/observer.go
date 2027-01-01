package api

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/secret"
	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
)

// Outcome is what the SDK decided about one request to the App's server, as
// WithObserver reports it after the response: also for requests the SDK
// refused before any App route ran.
type Outcome struct {
	// Method is the App method the request named; "" for a batch or for a
	// request that named none.
	Method string
	// Batch lists the methods of a batch request, in order.
	Batch []string
	// User is the DSM account an authenticator verified, also when an entry
	// rule or the route's permission then refused it; "" without a session.
	User string
	// Admin is true only when the request was admitted as an administrator.
	Admin bool
	// Code is the error code of the SDK's or the route's refusal; "" when the
	// request succeeded or a raw handler answered it itself.
	Code string
	// Status is the HTTP status written; 200 when nothing set one.
	Status int
	// Duration runs from the request's IngressTime to the end of the response.
	Duration time.Duration
	// OnBehalf is the administrator's OnBehalfHeader attribution the SDK
	// accepted for the request (for a batch, the one its calls carried); nil
	// for other callers and requests without one.
	OnBehalf *OnBehalf
	// Ref is the error number the response carried (see serverlog.Ref); ""
	// when the request did not fail unexpectedly.
	Ref string
}

type observation struct {
	mu       sync.Mutex
	method   string
	batch    []string
	inBatch  bool
	user     string
	admin    bool
	code     string
	onBehalf *OnBehalf

	// The server log record of the request (see serverlog.go).
	log      *serverlog.Request
	response *observedResponse
	record   serverlog.Request // log points here
	writer   observedResponse  // response points here
	slow     *serverLogOptions
	ref      serverlog.Ref
	failure  *serverlog.Failure
	cause    string // a cause noted before the failure is written
	transfer bool   // an HTTP transfer: never slow
}

type observationKey struct{}

// observedResponse lets the SDK's error writers record their code. Unwrap,
// Flush and Hijack keep streaming and upgrade handlers working.
type observedResponse struct {
	http.ResponseWriter
	seen   *observation
	status int
}

func (w *observedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *observedResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *observedResponse) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}
func (w *observedResponse) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }
func (w *observedResponse) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// WithObserver reports each request's Outcome to observe after next has
// answered it. Wrap the App's Server with it (inside WithRequestDeadline, the
// same way), for example to audit refused sign-ins. observe runs after the
// response and cannot change it; a panic in observe is logged and dropped.
// The callback receives detached metadata without bodies, queries, forms or
// credential header values; other headers are unchanged. Use Outcome for the
// verified identity and method.
func WithObserver(next http.Handler, observe func(*http.Request, Outcome)) http.Handler {
	return &observerHandler{next: next, observe: observe}
}

type observerHandler struct {
	next    http.Handler
	observe func(*http.Request, Outcome)
}

func (h *observerHandler) Unwrap() http.Handler { return h.next }
func (h *observerHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w, r, seen, owner := observe(w, r)
	if owner {
		// Deferred, so a handler that aborts (http.ErrAbortHandler) keeps a
		// line it noted; the panic goes on.
		defer seen.finish()
	}
	h.next.ServeHTTP(w, r)
	if h.observe == nil {
		return
	}
	seen.mu.Lock()
	o := Outcome{Method: seen.method, Batch: append([]string(nil), seen.batch...), User: seen.user, Admin: seen.admin, Code: seen.code, Status: seen.response.status, Duration: time.Since(IngressTime(r.Context())), OnBehalf: seen.onBehalf, Ref: string(seen.ref)}
	seen.mu.Unlock()
	if o.Status == 0 {
		o.Status = http.StatusOK
	}
	if o.Duration <= 0 {
		o.Duration = time.Nanosecond
	}
	defer func() {
		if p := recover(); p != nil {
			serverlog.FailedWith(r.Context(), o.Method, "observer", serverlog.PanicError(p))
		}
	}()
	h.observe(secret.RequestMetadata(r), o)
}

// observe joins the request's record, or starts it when this is the
// outermost SDK handler (owner), which then writes the line at the end.
func observe(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, *http.Request, *observation, bool) {
	r = arrived(r)
	if seen := observationOf(r); seen != nil {
		if observationIn(w) != seen {
			// A writer in between hides the record's writer; record through
			// this one too.
			w = &observedResponse{ResponseWriter: w, seen: seen}
		}
		return w, r, seen, false
	}
	// One allocation holds the record, its log state and its writer.
	seen := &observation{}
	seen.log, seen.response = &seen.record, &seen.writer
	ctx := seen.log.Start(r.Context(), IngressTime(r.Context()))
	r = r.WithContext(context.WithValue(ctx, observationKey{}, seen))
	seen.writer = observedResponse{ResponseWriter: w, seen: seen}
	return seen.response, r, seen, true
}

// IntegrationRoute and HTTPRoute let SDK middleware look through the observer.
func (h *observerHandler) IntegrationRoute(r *http.Request) string {
	return IntegrationRouteMethod(h.next, r)
}
func (h *observerHandler) HTTPRoute(r *http.Request) string { return HTTPRouteMethod(h.next, r) }

func observationOf(r *http.Request) *observation {
	if r == nil {
		return nil
	}
	seen, _ := r.Context().Value(observationKey{}).(*observation)
	return seen
}

// ObserveIdentity records the account an Authenticator verified for the
// request's Outcome, before an entry rule may refuse it. Authenticators that
// refuse a verified account call it, as dsm.EntryGate does. It grants nothing:
// admission is still only what Authenticate returns. Without WithObserver it
// does nothing.
func ObserveIdentity(r *http.Request, id Identity) {
	if seen := observationOf(r); seen != nil && id.User != "" {
		seen.mu.Lock()
		seen.user = id.User
		seen.mu.Unlock()
	}
}

func noteMethod(r *http.Request, method string) {
	if seen := observationOf(r); seen != nil {
		seen.mu.Lock()
		defer seen.mu.Unlock()
		if seen.inBatch {
			if len(seen.batch) < MaxBatchMethods {
				seen.batch = append(seen.batch, method)
			}
			return
		}
		seen.method = method
	}
}

func noteBatch(r *http.Request) {
	if seen := observationOf(r); seen != nil {
		seen.mu.Lock()
		seen.inBatch, seen.method = true, ""
		seen.mu.Unlock()
	}
}

func noteCaller(r *http.Request, id Identity) {
	if seen := observationOf(r); seen != nil {
		seen.mu.Lock()
		seen.user, seen.admin = id.User, id.Admin
		seen.mu.Unlock()
	}
}

func noteOnBehalf(r *http.Request, o *OnBehalf) {
	if seen := observationOf(r); seen != nil && o != nil {
		copied := *o
		seen.mu.Lock()
		seen.onBehalf = &copied
		seen.mu.Unlock()
	}
}

// noteCode finds the observer through any SDK response wrappers.
func noteCode(w http.ResponseWriter, code string) {
	if seen := observationIn(w); seen != nil {
		seen.mu.Lock()
		seen.code = code
		seen.mu.Unlock()
	}
}

// observationIn finds the request's record through SDK response wrappers.
func observationIn(w http.ResponseWriter) *observation {
	for range 16 {
		if o, ok := w.(*observedResponse); ok {
			return o.seen
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil
		}
		w = u.Unwrap()
	}
	return nil
}

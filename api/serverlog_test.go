package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
)

// capture sends the server log to a buffer for one test, with no folding
// carried over from another test.
func capture(t *testing.T) *bytes.Buffer {
	t.Helper()
	serverlog.Flush()
	var buf bytes.Buffer
	serverlog.SetOutput(&buf)
	t.Cleanup(func() { serverlog.Flush(); serverlog.SetOutput(nil) })
	return &buf
}

func lines(buf *bytes.Buffer) []string {
	out := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(out) == 1 && out[0] == "" {
		return nil
	}
	return out
}

func refOf(t *testing.T, body []byte) string {
	t.Helper()
	var env struct {
		Error *struct {
			Code string `json:"code"`
			Ref  string `json:"ref"`
		} `json:"error"`
		Data struct {
			Results []struct {
				Error *struct {
					Code string `json:"code"`
					Ref  string `json:"ref"`
				} `json:"error"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("not JSON: %s", body)
	}
	if env.Error != nil {
		return env.Error.Ref
	}
	for _, r := range env.Data.Results {
		if r.Error != nil && r.Error.Ref != "" {
			return r.Error.Ref
		}
	}
	return ""
}

func admin() *fakeAuth { return &fakeAuth{user: "admin", admin: true} }

func failing(err error) Route {
	return Handle("demo.fail", func(context.Context, Caller, json.RawMessage) (any, error) { return nil, err })
}

func TestServerLogFailureWritesOneLineWithTheResponseNumber(t *testing.T) {
	buf := capture(t)
	h := WithServerLog(newTestServer(t, admin(), failing(errors.New("disk full at /volume1/secret"))))
	rec, _ := post(t, h, `{"method":"demo.fail","params":{}}`)
	ref := refOf(t, rec.Body.Bytes())
	got := lines(buf)
	if _, ok := serverlog.ParseRef(ref); !ok || len(got) != 1 {
		t.Fatalf("ref %q lines %q", ref, got)
	}
	if !strings.Contains(got[0], " ERROR request op=demo.fail code=internal ref="+ref+" ms=") || !strings.Contains(got[0], "cause=error") {
		t.Fatalf("line %q", got[0])
	}
}

func TestServerLogWithoutTheHandlerStillWritesTheFailure(t *testing.T) {
	buf := capture(t)
	rec, _ := post(t, newTestServer(t, admin(), failing(errors.New("boom"))), `{"method":"demo.fail","params":{}}`)
	ref := refOf(t, rec.Body.Bytes())
	if got := lines(buf); ref == "" || len(got) != 1 || !strings.Contains(got[0], "ref="+ref) {
		t.Fatalf("ref %q lines %q", ref, got)
	}
}

func TestServerLogEarlySDKRefusalWithAnUnexpectedCode(t *testing.T) {
	buf := capture(t)
	srv := newTestServer(t, &fakeAuth{err: fmt.Errorf("dial: %w", context.DeadlineExceeded)}, failing(nil))
	rec, env := post(t, WithServerLog(srv), `{"method":"demo.fail","params":{}}`)
	ref := refOf(t, rec.Body.Bytes())
	got := lines(buf)
	if env.Error.Code != "auth_unavailable" || ref == "" || len(got) != 1 || !strings.Contains(got[0], "code=auth_unavailable ref="+ref) || !strings.Contains(got[0], "cause=deadline") {
		t.Fatalf("%s %q", rec.Body, got)
	}
}

func TestServerLogExpectedRefusalWritesNothing(t *testing.T) {
	buf := capture(t)
	for _, err := range []error{BadRequest("name is required"), &Error{"not_found", "no such file"}, context.Canceled, Expected(errors.New("looks internal"))} {
		rec, _ := post(t, WithServerLog(newTestServer(t, admin(), failing(err))), `{"method":"demo.fail","params":{}}`)
		if ref := refOf(t, rec.Body.Bytes()); ref != "" {
			t.Fatalf("%v carried ref %q", err, ref)
		}
	}
	// A non-administrator refused by the route's permission.
	n := 0
	post(t, WithServerLog(newTestServer(t, &fakeAuth{user: "bob"}, countingRoutes(&n)...)), `{"method":"demo.admin","params":{}}`)
	if buf.Len() != 0 {
		t.Fatalf("expected refusals wrote %q", buf)
	}
}

func TestServerLogSuccessWritesNothing(t *testing.T) {
	buf := capture(t)
	n := 0
	rec, env := post(t, WithServerLog(newTestServer(t, admin(), countingRoutes(&n)...)), `{"method":"demo.admin","params":{}}`)
	if !env.Success || buf.Len() != 0 || strings.Contains(rec.Body.String(), "ref") {
		t.Fatalf("%s %q", rec.Body, buf)
	}
}

func TestServerLogSlowRequestNamesItsPhase(t *testing.T) {
	buf := capture(t)
	slow := Handle("demo.slow", func(ctx context.Context, _ Caller, _ json.RawMessage) (any, error) {
		serverlog.Phase(ctx, "db")
		time.Sleep(30 * time.Millisecond)
		serverlog.Phase(ctx, "render")
		return "ok", nil
	})
	post(t, WithServerLog(newTestServer(t, admin(), slow), SlowAfter(10*time.Millisecond)), `{"method":"demo.slow","params":{}}`)
	got := lines(buf)
	if len(got) != 1 || !strings.Contains(got[0], " WARN request op=demo.slow ref=") || !strings.Contains(got[0], " slow=10 phase=render top=db:") {
		t.Fatalf("%q", got)
	}
}

func TestServerLogLongPollIsNeverSlow(t *testing.T) {
	buf := capture(t)
	wait := func(method string, noSlow bool) Route {
		return Handle(method, func(ctx context.Context, _ Caller, _ json.RawMessage) (any, error) {
			if noSlow {
				serverlog.NoSlow(ctx)
			}
			time.Sleep(20 * time.Millisecond)
			return "ok", nil
		})
	}
	h := WithServerLog(newTestServer(t, admin(), wait("events.wait", false), wait("events.poll", true)), SlowAfter(time.Millisecond), SlowRoute("events.wait", 0))
	post(t, h, `{"method":"events.wait","params":{}}`)
	post(t, h, `{"method":"events.poll","params":{}}`)
	if buf.Len() != 0 {
		t.Fatalf("long poll was slow: %q", buf)
	}
}

func TestServerLogFoldsRepeatsWithACount(t *testing.T) {
	buf := capture(t)
	h := WithServerLog(newTestServer(t, admin(), failing(serverlog.Cause(errors.New("locked"), "db.locked"))))
	var refs []string
	for range 5 {
		rec, _ := post(t, h, `{"method":"demo.fail","params":{}}`)
		refs = append(refs, refOf(t, rec.Body.Bytes()))
	}
	if got := lines(buf); len(got) != 1 {
		t.Fatalf("repeats were not folded: %q", got)
	}
	for _, ref := range refs[1:] {
		if ref != refs[0] {
			t.Fatalf("a folded repeat has another number: %q", refs)
		}
	}
	serverlog.Flush()
	got := lines(buf)
	if len(got) != 2 || !strings.Contains(got[1], "ref="+refs[0]) || !strings.Contains(got[1], "cause=db.locked ms=") || !strings.HasSuffix(got[1], " n=4") {
		t.Fatalf("%q", got)
	}
}

func TestServerLogPanic(t *testing.T) {
	buf := capture(t)
	boom := Handle("demo.boom", func(context.Context, Caller, json.RawMessage) (any, error) { panic("password=hunter2") })
	rec, _ := post(t, WithServerLog(newTestServer(t, admin(), boom)), `{"method":"demo.boom","params":{}}`)
	ref := refOf(t, rec.Body.Bytes())
	got := lines(buf)
	if ref == "" || len(got) != 1 || !strings.Contains(got[0], "op=demo.boom code=internal ref="+ref) || !strings.Contains(got[0], "cause=panic") || !strings.Contains(got[0], " at=serverlog_test.go:") || strings.Contains(got[0], "hunter2") {
		t.Fatalf("%s %q", rec.Body, got)
	}
}

func TestServerLogBatchFailureCarriesTheRequestNumber(t *testing.T) {
	buf := capture(t)
	n := 0
	routes := append(countingRoutes(&n), failing(errors.New("boom")), Handle("demo.refuse", func(context.Context, Caller, json.RawMessage) (any, error) {
		return nil, BadRequest("no")
	}))
	rec, _ := post(t, WithServerLog(newTestServer(t, admin(), routes...)), `{"v":1,"calls":[{"method":"demo.admin"},{"method":"demo.refuse"},{"method":"demo.fail"}]}`)
	ref := refOf(t, rec.Body.Bytes())
	got := lines(buf)
	if ref == "" || len(got) != 1 || !strings.Contains(got[0], "op=demo.fail code=internal ref="+ref) || strings.Count(rec.Body.String(), `"ref"`) != 1 {
		t.Fatalf("%s %q", rec.Body, got)
	}
}

// brokenClient is a browser that went away: every write fails.
type brokenClient struct{ *httptest.ResponseRecorder }

func (b brokenClient) Write([]byte) (int, error) { return 0, syscall.EPIPE }

func TestServerLogCancelledDownloadWritesNothingAndAFailedReadDoes(t *testing.T) {
	buf := capture(t)
	download := HandleStream("demo.file", func(_ context.Context, _ Caller, w http.ResponseWriter, _ *http.Request) error {
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte("part")); err != nil {
			return err // the browser is gone
		}
		return errors.New("read /volume1/file: input/output error") // the source failed
	})
	h := WithServerLog(newTestServer(t, admin(), download))
	req := httptest.NewRequest("GET", "/api.cgi?method=demo.file", nil)
	h.ServeHTTP(brokenClient{httptest.NewRecorder()}, req)
	if buf.Len() != 0 {
		t.Fatalf("a cancelled download wrote %q", buf)
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api.cgi?method=demo.file", nil))
	if got := lines(buf); len(got) != 1 || !strings.Contains(got[0], "op=demo.file code=internal") || !strings.Contains(got[0], "started=true") {
		t.Fatalf("%q", got)
	}
}

func TestServerLogBatchDoesNotWriteIntoASharedError(t *testing.T) {
	capture(t)
	shared := &BatchError{Code: "internal", Message: "internal error"}
	group := &BatchGroup{Run: func(_ context.Context, calls []AuthorizedCall) []BatchResult {
		out := make([]BatchResult, len(calls))
		for i := range out {
			out[i] = BatchResult{Error: shared}
		}
		return out
	}}
	g := HandleRequestBatch("demo.grouped", func(context.Context, Caller, *http.Request, json.RawMessage) (any, error) { return nil, nil }, group)
	rec, _ := post(t, WithServerLog(newTestServer(t, admin(), g)), `{"v":1,"calls":[{"method":"demo.grouped"}]}`)
	if shared.Ref != "" || refOf(t, rec.Body.Bytes()) == "" {
		t.Fatalf("shared %+v body %s", shared, rec.Body)
	}
}

func TestServerLogSecretOrRecordTextNeverReachesTheLine(t *testing.T) {
	buf := capture(t)
	secret := "token=abc123 invoice for Jane Doe"
	for _, err := range []error{errors.New(secret), Unexpected(&Error{"db_failed", secret}), serverlog.Cause(errors.New(secret), secret)} {
		post(t, WithServerLog(newTestServer(t, admin(), failing(err))), `{"method":"demo.fail","params":{}}`)
		serverlog.Flush()
	}
	if got := lines(buf); len(got) != 3 || strings.Contains(buf.String(), "abc123") || strings.Contains(buf.String(), "Jane") || !strings.Contains(got[1], "code=db_failed") || !strings.Contains(got[2], "cause=app") {
		t.Fatalf("%q", got)
	}
}

func TestServerLogRelayedErrorKeepsItsNumberAndWritesNoLine(t *testing.T) {
	buf := capture(t)
	rec, _ := post(t, WithServerLog(newTestServer(t, admin(), failing(Relay("internal", "internal error", nil, "7K3M-Q9TD")))), `{"method":"demo.fail","params":{}}`)
	if ref := refOf(t, rec.Body.Bytes()); ref != "7K3M-Q9TD" || buf.Len() != 0 {
		t.Fatalf("%s %q", rec.Body, buf)
	}
}

func TestServerLogObserverSeesTheNumber(t *testing.T) {
	capture(t)
	var got Outcome
	h := WithObserver(WithServerLog(newTestServer(t, admin(), failing(errors.New("x")))), func(_ *http.Request, o Outcome) { got = o })
	rec, _ := post(t, h, `{"method":"demo.fail","params":{}}`)
	if got.Ref == "" || got.Ref != refOf(t, rec.Body.Bytes()) || got.Code != "internal" {
		t.Fatalf("%+v %s", got, rec.Body)
	}
}

func detailServer(t *testing.T, auth Authenticator, d *serverlog.Details) http.Handler {
	t.Helper()
	srv, err := NewServerWithPermissions(auth, []byte(emptyAppPolicy), LogDetailRoutes(d)...)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestLogDetailRoutesRefuseANonAdministrator(t *testing.T) {
	d := serverlog.Declare(serverlog.Category{ID: serverlog.Database})
	for _, body := range []string{`{"method":"log.detail.status","params":{}}`, `{"method":"log.detail.set","params":{"categories":["db"]}}`} {
		_, env := post(t, detailServer(t, &fakeAuth{user: "bob"}, d), body)
		if env.Error == nil || env.Error.Code != "admin_required" {
			t.Fatalf("%s: %+v", body, env)
		}
	}
	if d.Category(serverlog.Database).On() {
		t.Fatal("a non-administrator switched detail on")
	}
	_, env := post(t, detailServer(t, admin(), d), `{"method":"log.detail.set","params":{"categories":["db"]}}`)
	if !env.Success || !d.Category(serverlog.Database).On() {
		t.Fatalf("%+v", env)
	}
	d.Set(context.Background(), "admin", nil)
}

func TestLogDetailSetFailsWhenTheAuditCannotBeWritten(t *testing.T) {
	buf := capture(t)
	d := serverlog.Declare(serverlog.Category{ID: serverlog.Database})
	d.SetAudit(func(context.Context, serverlog.Audit) error { return errors.New("audit store read-only") })
	rec, env := post(t, detailServer(t, admin(), d), `{"method":"log.detail.set","params":{"categories":["db"]}}`)
	if env.Error == nil || env.Error.Code != "audit_unavailable" || d.Category(serverlog.Database).On() || refOf(t, rec.Body.Bytes()) == "" {
		t.Fatalf("%s", rec.Body)
	}
	if strings.Contains(buf.String(), "read-only") || !strings.Contains(buf.String(), "code=audit_unavailable") {
		t.Fatalf("%q", buf)
	}
}

// BenchmarkSuccessfulRequest measures one successful JSON call with and
// without WithServerLog (time and allocations).
func BenchmarkSuccessfulRequest(b *testing.B) {
	output := log.Writer()
	log.SetOutput(new(bytes.Buffer))
	defer log.SetOutput(output)
	ok := Handle("demo.ok", func(context.Context, Caller, json.RawMessage) (any, error) { return "ok", nil })
	srv, err := NewServerWithPermissions(&fakeAuth{user: "admin", admin: true}, []byte(emptyAppPolicy), ok)
	if err != nil {
		b.Fatal(err)
	}
	body := []byte(`{"method":"demo.ok","params":{}}`)
	for _, c := range []struct {
		name string
		h    http.Handler
	}{{"plain", srv}, {"server_log", WithServerLog(srv)}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				req := httptest.NewRequest(http.MethodPost, "http://nas.local/api.cgi", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://nas.local")
				rec := httptest.NewRecorder()
				c.h.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					b.Fatal(rec.Code)
				}
			}
		})
	}
}

func TestServerLogHandleHTTPAnswersItsOwnError(t *testing.T) {
	for _, expected := range []bool{false, true} {
		t.Run(fmt.Sprint(expected), func(t *testing.T) {
			buf := capture(t)
			err := errors.New("storage fault")
			var answer error = err
			if expected {
				answer = Expected(err)
			}
			srv, setupErr := NewServerWithPermissions(admin(), []byte(httpPolicy),
				HandleHTTP("/proxy/", "app.proxy", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					ref := NoteHTTPError(w, answer)
					w.WriteHeader(http.StatusServiceUnavailable)
					fmt.Fprint(w, ref)
				})))
			if setupErr != nil {
				t.Fatal(setupErr)
			}
			var outcome Outcome
			h := WithServerLog(WithObserver(srv, func(_ *http.Request, o Outcome) { outcome = o }))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/proxy/file", nil))
			serverlog.Flush() // a duplicate request line would appear as a fold summary
			ref, got := rec.Body.String(), lines(buf)
			if rec.Code != http.StatusServiceUnavailable || outcome.Ref != ref || outcome.Method != "app.proxy" {
				t.Fatalf("status %d ref %q outcome %+v", rec.Code, ref, outcome)
			}
			if expected {
				if ref != "" || len(got) != 0 {
					t.Fatalf("expected refusal produced ref %q, lines %q", ref, got)
				}
				return
			}
			if _, ok := serverlog.ParseRef(ref); !ok || len(got) != 1 ||
				!strings.Contains(got[0], "op=app.proxy code=internal ref="+ref) ||
				!strings.Contains(got[0], "status=503") {
				t.Fatalf("ref %q lines %q", ref, got)
			}
		})
	}
}

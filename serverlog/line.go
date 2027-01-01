package serverlog

import (
	"bytes"
	"context"
	"io"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/internal/fault"
)

// MaxLine bounds one line, newline included; a longer one is cut at a field
// and ends in " cut=1".
const MaxLine = 1024

// FoldWindow is how long identical failure lines fold into the first one.
// The first is written at once; the ones after it within the window only
// count, and one line with n= and refs= follows when the window ends (on the
// next line written after it, or Flush). Folding holds at most FoldKeys
// faults and works within one process, or across the processes of a CGI
// that call Persist with the same directory.
const (
	FoldWindow = time.Minute
	FoldKeys   = 128
	// MaxFoldRefs other error numbers are listed in a folded line's refs=.
	MaxFoldRefs = 4
)

const (
	levelError  = "ERROR"
	levelWarn   = "WARN"
	levelInfo   = "INFO"
	levelDetail = "DETAIL"
)

var (
	outMu   sync.Mutex // guards folds and output configuration, never writes
	writeMu sync.Mutex // serializes writes to the selected output
	output  io.Writer  // nil: log.Writer()
	clock   = time.Now
	folds   = newFolder()
)

// SetOutput sends lines to w instead of the log package's writer; nil goes
// back to log.Writer(). It is for tests and for an App that keeps its own
// log file.
func SetOutput(w io.Writer) {
	outMu.Lock()
	output = w
	outMu.Unlock()
}

func writer() io.Writer {
	if output != nil {
		return output
	}
	if persisted != nil {
		return logFile(persisted.dir)
	}
	if d := keptDir(); d != "" {
		return keptLog(d)
	}
	return nil
}

// line builds one line in a fixed buffer.
type line struct {
	level string
	buf   []byte
	cut   bool
}

func newLine(now time.Time, level, event string) *line {
	l := &line{level: level, buf: make([]byte, 0, 256)}
	l.buf = now.UTC().AppendFormat(l.buf, "2006-01-02T15:04:05.000Z07:00")
	l.buf = append(l.buf, ' ')
	l.buf = append(l.buf, level...)
	l.buf = append(l.buf, ' ')
	l.buf = appendValue(l.buf, event)
	return l
}

func (l *line) add(key string, value any) {
	if l.cut || !validKey(key) {
		return
	}
	start := len(l.buf)
	l.buf = append(l.buf, ' ')
	l.buf = append(l.buf, key...)
	l.buf = append(l.buf, '=')
	l.buf = appendAny(l.buf, value)
	if len(l.buf) > MaxLine-len(" cut=1\n") {
		l.buf = append(l.buf[:start], " cut=1"...)
		l.cut = true
	}
}

// pairs adds key, value, key, value, …; an odd last key is dropped.
func (l *line) pairs(kv []any) {
	for i := 0; i+1 < len(kv); i += 2 {
		key, _ := kv[i].(string)
		l.add(key, kv[i+1])
	}
}

func (l *line) bytes() []byte { return append(l.buf, '\n') }

func validKey(k string) bool {
	if len(k) == 0 || len(k) > 24 || k[0] < 'a' || k[0] > 'z' {
		return false
	}
	for i := 1; i < len(k); i++ {
		c := k[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

func safeChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '.' || c == '_' || c == ':' || c == '/' || c == '@' || c == '+' || c == '-' || c == ','
}

// Token reports whether s is written as it is: 1 to 64 characters from
// [A-Za-z0-9._:/@+,-]. Other strings are written as "?", so free text, a
// path with spaces or a sentence from an error never reaches a line.
func Token(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !safeChar(s[i]) {
			return false
		}
	}
	return true
}

func appendValue(b []byte, s string) []byte {
	if !Token(s) {
		return append(b, '?')
	}
	return append(b, s...)
}

func appendAny(b []byte, v any) []byte {
	switch v := v.(type) {
	case string:
		return appendValue(b, v)
	case Ref:
		return appendValue(b, string(v))
	case int:
		return strconv.AppendInt(b, int64(v), 10)
	case int32:
		return strconv.AppendInt(b, int64(v), 10)
	case int64:
		return strconv.AppendInt(b, v, 10)
	case uint:
		return strconv.AppendUint(b, uint64(v), 10)
	case uint32:
		return strconv.AppendUint(b, uint64(v), 10)
	case uint64:
		return strconv.AppendUint(b, v, 10)
	case bool:
		return strconv.AppendBool(b, v)
	case time.Duration:
		return appendValue(b, v.Round(time.Millisecond).String())
	case error:
		return appendValue(b, CauseOf(v))
	}
	return append(b, '?')
}

func ms(d time.Duration) int64 { return d.Milliseconds() }

// emit writes one finished line. Due in-process fold summaries go first.
// A detail line writes by itself; its bookkeeping stays on the watcher.
func emit(l *line) {
	outMu.Lock()
	w := writer()
	var lines [][]byte
	if l.level != levelDetail {
		lines = folds.due(clock())
	}
	outMu.Unlock()
	writeLines(w, append(lines, l.bytes()))
}

// Flush writes the folded lines that are still open and persists pending
// detail usage. Stopped calls it. A short CGI calls it after serving its
// response, before exiting. In a container App's service (KeepEnv) it also
// waits, at most 2 s, until server.log has the lines.
func Flush() {
	flush()
	waitKept(keptWait)
}

func flush() {
	flushDetailUsage()
	flushPersistedFolds("")
	outMu.Lock()
	w, lines := writer(), folds.all()
	outMu.Unlock()
	writeLines(w, lines)
}

// program names this process in its start and stop lines (StartedAs);
// under outMu.
var program string

// Started writes the one success line of a service start.
func Started(version string) {
	StartedAs("", version)
}

// StartedAs is Started for an App with more than one program (two services
// in one container, a daemon and its helper): name, a token such as
// "agent", goes into the line as prog= and into the stop line of Stopped.
func StartedAs(name, version string) {
	outMu.Lock()
	program = name
	outMu.Unlock()
	l := newLine(clock(), levelInfo, "service")
	l.add("event", "start")
	if name != "" {
		l.add("prog", name)
	}
	l.add("version", version)
	emit(l)
}

// Stopped writes the folded lines still open and the stop line. reason is a
// token such as "signal" or "update". The line names the program StartedAs
// gave.
func Stopped(reason string) {
	outMu.Lock()
	p := program
	outMu.Unlock()
	StoppedAs(p, reason)
}

// StoppedAs is Stopped with the program named in the line (prog=). In a
// container App's service it waits, at most 2 s, until server.log has the
// lines.
func StoppedAs(name, reason string) {
	defer waitKept(keptWait)
	flush()
	l := newLine(clock(), levelInfo, "service")
	l.add("event", "stop")
	if name != "" {
		l.add("prog", name)
	}
	l.add("reason", reason)
	emit(l)
}

// Recovered writes one line when something works again after a fault: what
// (a token such as "db" or "upstream"), how long it was down and after how
// many failures.
func Recovered(what string, down time.Duration, failures int) {
	l := newLine(clock(), levelInfo, "recovered")
	l.add("what", what)
	l.add("ms", ms(down))
	l.add("failures", failures)
	emit(l)
}

// JobFailed writes the failure line of a background job or other work
// outside a request: job names it (a token such as "sync.nightly"); the
// cause is CauseOf(err), never its text. Repeats fold like request failures.
// The line carries RefOf(ctx) or a fresh number, which it returns for the
// job's stored result. Expected refusals return an empty number.
func JobFailed(ctx context.Context, job string, err error) Ref {
	if !fault.IsUnexpected(err) {
		return ""
	}
	ref := RefOf(ctx)
	cause := CauseOf(err)
	key := foldKey{level: levelError, event: "job", op: job, cause: cause}
	given := ref
	if ref == "" {
		ref = NewRef()
	}
	l := newLine(clock(), levelError, "job")
	l.add("op", job)
	l.add("ref", ref)
	l.add("cause", cause)
	if at := AtOf(err); at != "" {
		l.add("at", at)
	}
	if adopted, folded := foldOrWrite(key, given, ref, clock(), 0, l); folded {
		return adopted
	}
	return ref
}

// JobRecovered writes one line when a job succeeds again after failures.
func JobRecovered(ctx context.Context, job string, down time.Duration, failures int) {
	l := newLine(clock(), levelInfo, "job")
	l.add("op", job)
	l.add("event", "recovered")
	if ref := RefOf(ctx); ref != "" {
		l.add("ref", ref)
	}
	l.add("ms", ms(down))
	l.add("failures", failures)
	emit(l)
}

// JobFinished writes the one summary line when a large background job ends:
// job, how long it took and summary pairs such as "files", 1200, "bytes",
// n. Values are numbers, durations, booleans or tokens (see Token); other
// values are written as "?". Small or frequent jobs write nothing.
func JobFinished(ctx context.Context, job string, took time.Duration, summary ...any) {
	l := newLine(clock(), levelInfo, "job")
	l.add("op", job)
	l.add("event", "finished")
	if ref := RefOf(ctx); ref != "" {
		l.add("ref", ref)
	}
	l.add("ms", ms(took))
	l.pairs(summary)
	emit(l)
}

// SlowAction writes one always-on WARN line for an action the App made of
// many quick requests (a search of 121 requests) when the whole action took
// longer than the App's own limit: op names it, took is its duration and
// summary pairs as in JobFinished, for example "requests", 121. Repeats for
// the same op fold like a slow request. It uses RefOf(ctx) when there is one
// and returns the number; it neither replaces nor suppresses the line of the
// request it is called from.
//
// A flow id or start time the browser sends is only a hint: bound the
// duration and the count before passing them, and never write the browser's
// id to the line.
func SlowAction(ctx context.Context, op string, took time.Duration, summary ...any) Ref {
	ref := RefOf(ctx)
	key := foldKey{level: levelWarn, event: "action", op: op}
	now := clock()
	given := ref
	if ref == "" {
		ref = NewRef()
	}
	l := newLine(now, levelWarn, "action")
	l.add("op", op)
	l.add("ref", ref)
	l.add("ms", ms(took))
	l.pairs(summary)
	if kept, folded := foldOrWrite(key, given, ref, now, took, l); folded && given == "" {
		return kept
	}
	return ref
}

// ErrorLog is an http.Server or httputil.ReverseProxy ErrorLog that writes a
// folded line for what net/http reports, without its text (which can hold
// addresses, paths or a panic value): ERROR with cause=panic for a handler
// panic, else WARN with cause tls, accept, upstream (a proxied response broke
// off) or http. An ordinary end of a connection writes nothing: a client that
// leaves or times out during the TLS handshake, refuses the certificate,
// speaks plain HTTP or an old TLS version to the TLS port, or sends a query
// with semicolons. server names the server (a token).
func ErrorLog(server string) *log.Logger {
	return log.New(errorLogWriter(server), "", 0)
}

type errorLogWriter string

// ordinaryTLSEnds are the TLS handshake failures a client causes by leaving
// or refusing: scanners, a browser that does not trust the certificate, a
// connection closed early.
var ordinaryTLSEnds = [][]byte{
	[]byte("EOF"),
	[]byte("connection reset by peer"),
	[]byte("broken pipe"),
	[]byte("i/o timeout"),
	[]byte("use of closed network connection"),
	[]byte("remote error: tls:"),
	[]byte("first record does not look like a TLS handshake"),
	[]byte("client sent an HTTP request to an HTTPS server"),
	[]byte("client offered only unsupported versions"),
	[]byte("no cipher suite supported by both client and server"),
	[]byte("unsupported SSLv2 handshake received"),
}

func ordinaryEnd(p []byte) bool {
	if bytes.Contains(p, []byte("URL query contains semicolon")) {
		return true
	}
	if !bytes.Contains(p, []byte("TLS handshake error")) {
		return false
	}
	for _, s := range ordinaryTLSEnds {
		if bytes.Contains(p, s) {
			return true
		}
	}
	return false
}

func (w errorLogWriter) Write(p []byte) (int, error) {
	if ordinaryEnd(p) {
		return len(p), nil
	}
	level, cause := levelWarn, "http"
	switch {
	case bytes.Contains(p, []byte("panic serving")):
		level, cause = levelError, "panic"
	case bytes.Contains(p, []byte("TLS handshake")):
		cause = "tls"
	case bytes.Contains(p, []byte("Accept error")):
		cause = "accept"
	case bytes.Contains(p, []byte("httputil: ReverseProxy")):
		cause = "upstream"
	}
	key := foldKey{level: level, event: "http", op: string(w), cause: cause}
	now := clock()
	ref := NewRef()
	l := newLine(now, level, "http")
	l.add("op", string(w))
	l.add("ref", ref)
	l.add("cause", cause)
	foldOrWrite(key, "", ref, now, 0, l)
	return len(p), nil
}

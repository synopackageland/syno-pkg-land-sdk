package serverlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Standard detail category ids. The SDK's administrator panel labels them in
// its languages; an App's own categories bring their labels.
const (
	Debug       = "debug"
	Performance = "perf"
	Database    = "db"
	Outbound    = "outbound"
	AI          = "ai"
)

// DetailDuration is how long categories stay on after an administrator
// switches them on. A restart of the service and the byte limit switch them
// off earlier.
const DetailDuration = 30 * time.Minute

// DefaultDetailBytes is the byte limit of one switch-on unless
// SetByteLimit sets another.
const DefaultDetailBytes int64 = 8 << 20

// MaxCategories bounds what an App declares.
const MaxCategories = 16

// ErrAudit wraps the audit hook's error: the change was refused because it
// could not be audited.
var ErrAudit = errors.New("serverlog: the change could not be audited")

// ErrUnknownCategory is a set request naming a category the App did not
// declare.
var ErrUnknownCategory = errors.New("serverlog: unknown detail category")

// Category declares one detail category.
type Category struct {
	// ID is [a-z][a-z0-9_]{0,23}; use the standard ids where they fit.
	ID string
	// Label maps UI locales (en, de, fr, ja, ko, zh-TW, zh-CN, es, it) to
	// the checkbox label; "en" is required for an id that is not standard.
	Label map[string]string
}

// Audit is what the App's audit hook records for one change.
type Audit struct {
	// User is the administrator who changed it.
	User string
	At   time.Time
	// Categories are on after the change; empty means all off.
	Categories []string
	// Until is when they switch off by themselves; zero when off.
	Until time.Time
}

// Details are an App's declared detail categories and their switch state.
type Details struct {
	list []*Detail
	byID map[string]*Detail

	mu       sync.Mutex
	dir      string
	limit    int64
	audit    func(context.Context, Audit) error
	until    time.Time
	boot     string
	loaded   time.Time // mtime of the state file last read
	base     int64     // bytes other processes had used at the last read
	used     atomic.Int64
	reported int64 // of used, already added to the usage file
	watching bool
	now      func() time.Time
}

// Detail is one declared category. On is one atomic load.
type Detail struct {
	id    string
	label map[string]string
	on    atomic.Bool
	d     *Details
}

var (
	registryMu sync.Mutex
	registry   []*Details
)

// Declare declares the App's detail categories once, at startup. A category
// id that is invalid, repeated or more than MaxCategories panic, so the
// mistake fails at startup. All categories start off; Open reads the switch
// state an administrator set.
func Declare(categories ...Category) *Details {
	if len(categories) > MaxCategories {
		panic("serverlog: too many detail categories")
	}
	d := &Details{byID: map[string]*Detail{}, limit: DefaultDetailBytes, now: time.Now}
	for _, c := range categories {
		if !validKey(c.ID) || strings.ContainsRune(c.ID, '.') {
			panic("serverlog: invalid detail category id " + strconv.Quote(c.ID))
		}
		if _, dup := d.byID[c.ID]; dup {
			panic("serverlog: detail category declared twice: " + c.ID)
		}
		if !standardCategory(c.ID) && c.Label["en"] == "" {
			panic("serverlog: detail category " + c.ID + " needs an en label")
		}
		label := map[string]string{}
		for k, v := range c.Label {
			label[k] = v
		}
		x := &Detail{id: c.ID, label: label, d: d}
		d.list = append(d.list, x)
		d.byID[c.ID] = x
	}
	registryMu.Lock()
	registry = append(registry, d)
	registryMu.Unlock()
	return d
}

func standardCategory(id string) bool {
	switch id {
	case Debug, Performance, Database, Outbound, AI:
		return true
	}
	return false
}

// Category returns the declared category id; an undeclared id panics.
func (d *Details) Category(id string) *Detail {
	c := d.byID[id]
	if c == nil {
		panic("serverlog: detail category not declared: " + id)
	}
	return c
}

// SetByteLimit sets the bytes one switch-on may write before all categories
// switch off by themselves (at least 64 KiB).
func (d *Details) SetByteLimit(n int64) {
	d.mu.Lock()
	d.limit = max(n, 64<<10)
	d.mu.Unlock()
}

// SetAudit sets the App's audit hook. It runs before a change takes effect;
// when it returns an error the change is refused with ErrAudit. Each change
// also writes one INFO line.
func (d *Details) SetAudit(audit func(context.Context, Audit) error) {
	d.mu.Lock()
	d.audit = audit
	d.mu.Unlock()
}

// On reports whether the category is switched on: one atomic load. Guard
// each detail line with it, so its arguments are not computed when off:
//
//	if dbLog.On() { dbLog.Line(ctx, "query", "table", name, "rows", n) }
func (c *Detail) On() bool { return c != nil && c.on.Load() }

// Line writes one DETAIL line "<id>.<event>" with the ref of ctx and the
// pairs (values as in JobFinished). It does nothing when the category is
// off. Lines count toward the byte limit.
func (c *Detail) Line(ctx context.Context, event string, kv ...any) {
	if !c.On() {
		return
	}
	l := newLine(clock(), levelDetail, c.id+"."+event)
	if ref := RefOf(ctx); ref != "" {
		l.add("ref", ref)
	}
	l.pairs(kv)
	n := emit(l)
	c.d.count(int64(n))
}

// state is the file <dir>/detail.json.
type state struct {
	V     int      `json:"v"`
	On    []string `json:"on"`
	Until string   `json:"until,omitempty"`
	Boot  string   `json:"boot,omitempty"`
	Used  int64    `json:"used,omitempty"`
}

const stateFile = "detail.json"

// Open reads the switch state from dir (the App's private state directory,
// shared by its processes) and keeps following it: a change another process
// makes applies within two seconds, without a restart. State from before the
// machine restarted, past its 30 minutes or over its byte limit switches off,
// and the process that switches it off writes the one INFO line that says so.
// With dir "" the state lives in this process only.
func (d *Details) Open(dir string) error {
	d.mu.Lock()
	d.dir = dir
	d.boot = bootID()
	d.mu.Unlock()
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	d.check()
	d.mu.Lock()
	start := !d.watching && dir != ""
	d.watching = true
	d.mu.Unlock()
	if start {
		go d.watch()
	}
	return nil
}

func (d *Details) watch() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for range t.C {
		d.check()
	}
}

// Restarted switches every category off because the service (re)started.
// A long-running App calls it once at start, after Open; a CGI App relies
// on the package start removing the state (see docs/server-log.md).
func (d *Details) Restarted() error {
	return d.transition(context.Background(), "", nil, "restart", false)
}

// Status is what the administrator panel shows.
type Status struct {
	Categories []CategoryStatus `json:"categories"`
	// Until is when the categories switch off by themselves (RFC 3339, UTC);
	// "" when all are off.
	Until            string `json:"until,omitempty"`
	RemainingSeconds int64  `json:"remaining_seconds"`
	ByteLimit        int64  `json:"byte_limit"`
	BytesUsed        int64  `json:"bytes_used"`
}

// CategoryStatus is one checkbox.
type CategoryStatus struct {
	ID string `json:"id"`
	// Label is the App's labels for its own category; empty for a standard
	// id, which the SDK panel labels.
	Label    map[string]string `json:"label,omitempty"`
	Standard bool              `json:"standard"`
	On       bool              `json:"on"`
}

// Status returns the current state.
func (d *Details) Status() Status {
	d.check()
	d.mu.Lock()
	defer d.mu.Unlock()
	s := Status{Categories: []CategoryStatus{}, ByteLimit: d.limit, BytesUsed: d.base + d.used.Load()}
	any := false
	for _, c := range d.list {
		cs := CategoryStatus{ID: c.id, Standard: standardCategory(c.id), On: c.on.Load()}
		if !cs.Standard {
			cs.Label = c.label
		}
		any = any || cs.On
		s.Categories = append(s.Categories, cs)
	}
	if any && !d.until.IsZero() {
		s.Until = d.until.UTC().Format(time.RFC3339)
		s.RemainingSeconds = max(0, int64(d.until.Sub(d.now()).Seconds()))
	}
	return s
}

// Set switches exactly the categories ids on, for DetailDuration from now,
// and every other one off; no ids switches all off. user is the
// administrator the caller verified; Set does not check it. The audit hook
// runs first and a failure refuses the change with ErrAudit.
func (d *Details) Set(ctx context.Context, user string, ids []string) (Status, error) {
	seen := map[string]bool{}
	for _, id := range ids {
		if d.byID[id] == nil {
			return Status{}, fmt.Errorf("%w: %q", ErrUnknownCategory, id)
		}
		seen[id] = true
	}
	on := make([]string, 0, len(seen))
	for id := range seen {
		on = append(on, id)
	}
	sort.Strings(on)
	if err := d.transition(ctx, user, on, "admin", true); err != nil {
		return Status{}, err
	}
	return d.Status(), nil
}

// transition changes the state under the directory lock. audited changes
// call the audit hook; the others switch off only when something is on.
func (d *Details) transition(ctx context.Context, user string, on []string, reason string, audited bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	unlock := lockDir(d.dir)
	defer unlock()
	cur, _ := d.readState()
	now := d.now()
	if !audited && len(cur.On) == 0 && !d.anyOnLocked() {
		return nil
	}
	next := state{V: 1, On: on, Boot: d.boot}
	var until time.Time
	if len(on) > 0 {
		until = now.Add(DetailDuration).Truncate(time.Second)
		next.Until = until.UTC().Format(time.RFC3339)
	}
	if audited && d.audit != nil {
		if err := d.audit(ctx, Audit{User: user, At: now, Categories: append([]string(nil), on...), Until: until}); err != nil {
			return fmt.Errorf("%w: %w", ErrAudit, err)
		}
	}
	if err := d.writeState(next); err != nil {
		return err
	}
	d.applyLocked(next, until)
	d.base, d.reported = 0, 0
	d.used.Store(0)
	d.logChange(on, until, reason, user)
	return nil
}

func (d *Details) anyOnLocked() bool {
	for _, c := range d.list {
		if c.on.Load() {
			return true
		}
	}
	return false
}

func (d *Details) logChange(on []string, until time.Time, reason, user string) {
	l := newLine(d.now(), levelInfo, "detail")
	if len(on) == 0 {
		l.add("event", "off")
	} else {
		l.add("event", "on")
		l.add("cats", strings.Join(on, ","))
		l.add("until", until.UTC().Format("2006-01-02T15:04:05Z"))
	}
	l.add("reason", reason)
	if user != "" {
		l.add("by", user)
	}
	emit(l)
}

func (d *Details) applyLocked(s state, until time.Time) {
	set := map[string]bool{}
	for _, id := range s.On {
		set[id] = true
	}
	for _, c := range d.list {
		c.on.Store(set[c.id])
	}
	d.until = until
}

// check reloads a changed state file and switches off what ran out.
func (d *Details) check() {
	d.mu.Lock()
	s, changed := d.readState()
	if changed {
		until, _ := time.Parse(time.RFC3339, s.Until)
		d.applyLocked(s, until)
		d.base = s.Used - d.reported
		if d.base < 0 {
			d.base = 0
		}
	}
	reason := ""
	switch {
	case !d.anyOnLocked():
	case d.boot != "" && s.Boot != "" && s.Boot != d.boot:
		reason = "restart"
	case !d.until.IsZero() && !d.now().Before(d.until):
		reason = "expired"
	case d.base+d.used.Load() >= d.limit:
		reason = "bytes"
	}
	d.mu.Unlock()
	d.flushUsage()
	if reason != "" {
		_ = d.switchOff(reason)
	}
}

// switchOff turns everything off unless another process already did.
func (d *Details) switchOff(reason string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	unlock := lockDir(d.dir)
	defer unlock()
	cur, _ := d.readState()
	if d.dir != "" && len(cur.On) == 0 {
		d.applyLocked(cur, time.Time{})
		return nil
	}
	if err := d.writeState(state{V: 1, On: []string{}, Boot: d.boot}); err != nil {
		// Off in this process at least; the file stays for the next try.
		d.applyLocked(state{}, time.Time{})
		return err
	}
	d.applyLocked(state{}, time.Time{})
	d.logChange(nil, time.Time{}, reason, "")
	return nil
}

// count adds the bytes of one detail line and switches off at the limit.
func (d *Details) count(n int64) {
	used := d.used.Add(n)
	d.mu.Lock()
	over := d.base+used >= d.limit
	d.mu.Unlock()
	if over {
		d.flushUsage()
		_ = d.switchOff("bytes")
		return
	}
	if used-d.reportedLoad() >= 16<<10 {
		d.flushUsage()
	}
}

func (d *Details) reportedLoad() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reported
}

// flushUsage adds this process's new bytes to the state file, so the byte
// limit holds across the App's processes.
func (d *Details) flushUsage() {
	d.mu.Lock()
	defer d.mu.Unlock()
	add := d.used.Load() - d.reported
	if add <= 0 || d.dir == "" {
		d.reported += max(add, 0)
		return
	}
	unlock := lockDir(d.dir)
	defer unlock()
	cur, _ := d.readState()
	if len(cur.On) == 0 {
		return
	}
	cur.Used += add
	if d.writeState(cur) == nil {
		d.reported += add
		d.base = cur.Used - d.reported
	}
}

// FlushDetails adds the detail bytes of every declared Details to their
// state files. The SDK calls it at the end of a request.
func FlushDetails() {
	registryMu.Lock()
	list := append([]*Details(nil), registry...)
	registryMu.Unlock()
	for _, d := range list {
		if d.used.Load() != d.reportedLoad() {
			d.flushUsage()
		}
	}
}

// readState returns the file's state and whether it changed since the last
// read. The caller holds d.mu.
func (d *Details) readState() (state, bool) {
	if d.dir == "" {
		return state{}, false
	}
	path := filepath.Join(d.dir, stateFile)
	st, err := os.Stat(path)
	if err != nil {
		changed := !d.loaded.IsZero()
		d.loaded = time.Time{}
		return state{}, changed
	}
	raw, err := os.ReadFile(path)
	var s state
	if err != nil || len(raw) > 64<<10 || json.Unmarshal(raw, &s) != nil || s.V != 1 {
		return state{}, false
	}
	changed := !st.ModTime().Equal(d.loaded)
	d.loaded = st.ModTime()
	// Drop ids this build no longer declares.
	kept := s.On[:0]
	for _, id := range s.On {
		if d.byID[id] != nil {
			kept = append(kept, id)
		}
	}
	s.On = kept
	return s, changed
}

func (d *Details) writeState(s state) error {
	if d.dir == "" {
		return nil
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(d.dir, ".detail-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(d.dir, stateFile))
	}
	if err == nil {
		if st, serr := os.Stat(filepath.Join(d.dir, stateFile)); serr == nil {
			d.loaded = st.ModTime()
		}
	}
	return err
}

func bootID() string {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// Declared returns the first declared category id of this process, or nil
// (whose On is false). The SDK writes its own detail lines through it, under
// the categories the App declared.
func Declared(id string) *Detail {
	registryMu.Lock()
	defer registryMu.Unlock()
	for _, d := range registry {
		if c := d.byID[id]; c != nil {
			return c
		}
	}
	return nil
}

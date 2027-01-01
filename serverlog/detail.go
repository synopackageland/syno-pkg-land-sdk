package serverlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
// switches them on. The byte limit switches them off earlier.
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
	// Description maps the same locales to one short line under the label
	// that says what the category writes (at most 160 bytes each). Optional;
	// the SDK describes the standard ids, and an App's own description wins.
	Description map[string]string
}

// Audit is what the App's audit hook records for one change.
type Audit struct {
	// User is the administrator who changed it; empty for an automatic
	// switch-off.
	User string
	At   time.Time
	// Categories are on after the change; empty means all off.
	Categories []string
	// Until is when they switch off by themselves; zero when off.
	Until time.Time
	// Reason is "admin" for a person's change (Set), else why the
	// categories switched off by themselves: "expired" (the 30 minutes
	// ended), "bytes" (the byte limit) or "restart" (Restarted or a machine
	// restart). Only the process that switched them off reports it.
	Reason string
}

// Details are an App's declared detail categories and their switch state.
//
// Locks, outermost first: setMu serializes Set and Restarted (the audit hook
// runs under it only); fileMu with the directory's flock serializes changes
// of the state file; mu guards the in-memory copy and is never held across
// file I/O or a call out of the package.
type Details struct {
	list []*Detail
	byID map[string]*Detail

	setMu  sync.Mutex
	fileMu sync.Mutex

	mu        sync.Mutex
	dir       string
	boot      string
	audit     func(context.Context, Audit) error
	cur       state     // the state last applied
	until     time.Time // cur.Until
	sig       fileSig   // of the file cur came from
	watching  bool
	watchDone chan struct{} // nonnil while the watcher is reconciling detail state
	now       func() time.Time

	limit    atomic.Int64
	base     atomic.Int64 // bytes in the file not reported by this process
	used     atomic.Int64 // bytes this process wrote in the current switch-on
	reported atomic.Int64 // of used, already added to the file
}

// fileSig tells whether the state file changed without reading it.
type fileSig struct {
	info os.FileInfo
}

func (a fileSig) same(b os.FileInfo) bool {
	if a.info == nil || b == nil {
		return a.info == nil && b == nil
	}
	return os.SameFile(a.info, b) && a.info.ModTime().Equal(b.ModTime()) && a.info.Size() == b.Size()
}

// Detail is one declared category. On is one atomic load.
type Detail struct {
	id          string
	label       map[string]string
	description map[string]string
	on          atomic.Bool
	d           *Details
}

var (
	registryMu sync.Mutex
	registry   atomic.Pointer[[]*Details] // copied on Declare, read without a lock
)

// Declare declares the App's detail categories once, at startup. A category
// id that is invalid, repeated or more than MaxCategories panic, so the
// mistake fails at startup. All categories start off; Open reads the switch
// state an administrator set.
func Declare(categories ...Category) *Details {
	if len(categories) > MaxCategories {
		panic("serverlog: too many detail categories")
	}
	d := &Details{byID: map[string]*Detail{}, now: time.Now}
	d.limit.Store(DefaultDetailBytes)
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
		var description map[string]string
		for k, v := range c.Description {
			if len(v) > 160 {
				panic("serverlog: detail category " + c.ID + " has a description over 160 bytes")
			}
			if description == nil {
				description = map[string]string{}
			}
			description[k] = v
		}
		x := &Detail{id: c.ID, label: label, description: description, d: d}
		d.list = append(d.list, x)
		d.byID[c.ID] = x
	}
	registryMu.Lock()
	var list []*Details
	if old := registry.Load(); old != nil {
		list = append(list, *old...)
	}
	list = append(list, d)
	registry.Store(&list)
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
	d.limit.Store(max(n, 64<<10))
}

// SetAudit sets the App's audit hook; set it before Open in every process
// that opens the details. For a person's change (Set, Reason "admin") it
// runs before the change takes effect, and an error refuses the change with
// ErrAudit. For an automatic switch-off (Reason "expired", "bytes" or
// "restart") it runs once, in the process that switched off, after the
// state is written and without a lock held; it cannot refuse, and an error
// writes one folded failure line (job detail.audit). Each change also
// writes one INFO line, which names the person (by=) only when there is no
// hook.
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
// pairs. It does nothing when the category is off. Lines count toward the
// byte limit.
//
// Pass counts, durations, ids and codes only. Never pass names, paths,
// addresses, search words or anything a user typed, even when such a value
// looks like a token and would be written as it is.
func (c *Detail) Line(ctx context.Context, event string, kv ...any) {
	if !c.On() {
		return
	}
	l := newLine(clock(), levelDetail, c.id+"."+event)
	if ref := RefOf(ctx); ref != "" {
		l.add("ref", ref)
	}
	l.pairs(kv)
	if c.count(int64(len(l.buf) + 1)) {
		emit(l)
	}
}

// state is the file <dir>/detail.json.
type state struct {
	V     int      `json:"v"`
	On    []string `json:"on"`
	Until string   `json:"until,omitempty"`
	Boot  string   `json:"boot,omitempty"`
	// Gen identifies one switch-on; Used counts its bytes.
	Gen  string `json:"gen,omitempty"`
	Used int64  `json:"used,omitempty"`
}

const stateFile = "detail.json"

// Open reads the switch state from dir (the App's private state directory,
// shared by its processes) and keeps following it: a change another process
// makes applies within two seconds, without a restart. State from before the
// machine restarted, past its 30 minutes or over its byte limit switches off,
// and the process that switches it off writes the one INFO line that says so.
// With dir "" the state lives in this process only.
func (d *Details) Open(dir string) error {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	boot := bootID()
	d.mu.Lock()
	d.dir, d.boot = dir, boot
	d.sig = fileSig{}
	start := !d.watching
	d.watching = d.watching || start
	d.mu.Unlock()
	d.check()
	if start {
		go d.watch()
	}
	return nil
}

func (d *Details) watch() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	var sig fileSig
	var due time.Time
	for range t.C {
		done := make(chan struct{})
		d.mu.Lock()
		d.watchDone = done
		d.mu.Unlock()
		d.check()
		d.mu.Lock()
		close(done)
		d.watchDone = nil
		dir := d.dir
		d.mu.Unlock()
		if dir != "" { // the folds of the App's CGI processes (Persist)
			flushPersistedFolds(dir)
			sig, due = watchFolds(dir, sig, due)
		}
	}
}

// Restarted switches every category off because the service (re)started.
// A long-running App calls it once at start, after Open.
func (d *Details) Restarted() error {
	changed, err := d.transition(context.Background(), "", nil, "restart", false)
	if changed {
		d.auditOff("restart")
	}
	return err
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
	Label map[string]string `json:"label,omitempty"`
	// Description is the App's description of the category; empty when it
	// declared none, and the SDK panel describes a standard id.
	Description map[string]string `json:"description,omitempty"`
	Standard    bool              `json:"standard"`
	On          bool              `json:"on"`
}

// Status returns the current state.
func (d *Details) Status() Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := Status{Categories: []CategoryStatus{}, ByteLimit: d.limit.Load(), BytesUsed: d.base.Load() + d.used.Load()}
	any := false
	for _, c := range d.list {
		cs := CategoryStatus{ID: c.id, Description: c.description, Standard: standardCategory(c.id), On: c.on.Load()}
		if !cs.Standard {
			cs.Label = c.label
		}
		any = any || cs.On
		s.Categories = append(s.Categories, cs)
	}
	if !any {
		s.BytesUsed = 0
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
	if _, err := d.transition(ctx, user, on, "admin", true); err != nil {
		return Status{}, err
	}
	return d.Status(), nil
}

// transition audits, then changes the state. The hook runs without mu and
// without the directory lock, so it may write detail lines itself.
func (d *Details) transition(ctx context.Context, user string, on []string, reason string, audited bool) (bool, error) {
	d.setMu.Lock()
	defer d.setMu.Unlock()
	d.mu.Lock()
	audit, now := d.audit, d.now()
	d.mu.Unlock()
	var until time.Time
	if len(on) > 0 {
		until = now.Add(DetailDuration).Truncate(time.Second)
	}
	if audited && audit != nil {
		if err := audit(ctx, Audit{User: user, At: now, Categories: append([]string(nil), on...), Until: until, Reason: reason}); err != nil {
			return false, fmt.Errorf("%w: %w", ErrAudit, err)
		}
	}
	return func() (bool, error) {
		unlock := d.lock()
		defer unlock()
		cur := d.load(true)
		if !audited && len(cur.On) == 0 {
			return false, nil
		}
		next := state{V: 1, On: on, Boot: d.bootID()}
		if len(on) > 0 {
			next.Until = until.UTC().Format(time.RFC3339)
			next.Gen = string(NewRef())
		}
		if err := d.write(next, 0); err != nil {
			return false, err
		}
		d.logChange(on, until, reason, user)
		return true, nil
	}()
}

// auditOff reports an automatic switch-off to the audit hook. The caller
// holds no lock; the hook cannot refuse it.
func (d *Details) auditOff(reason string) {
	d.mu.Lock()
	audit, now := d.audit, d.now()
	d.mu.Unlock()
	if audit == nil {
		return
	}
	if err := audit(context.Background(), Audit{At: now, Reason: reason}); err != nil {
		JobFailed(context.Background(), "detail.audit", err)
	}
}

func (d *Details) bootID() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.boot
}

// lock takes the in-process and the directory lock.
func (d *Details) lock() func() {
	d.fileMu.Lock()
	d.mu.Lock()
	dir := d.dir
	d.mu.Unlock()
	unlock := lockDir(dir)
	return func() { unlock(); d.fileMu.Unlock() }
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
	d.mu.Lock()
	hooked := d.audit != nil
	d.mu.Unlock()
	if user != "" && !hooked {
		// With a hook the audit trail names the person; the log does not.
		l.add("by", user)
	}
	emit(l)
}

// load returns the current state: the file read and applied when it changed
// since the last read (or always with force), else the state last applied.
// It is the one way this process learns the file.
func (d *Details) load(force bool) state {
	d.mu.Lock()
	dir, sig, cur := d.dir, d.sig, d.cur
	d.mu.Unlock()
	if dir == "" {
		return cur
	}
	path := filepath.Join(dir, stateFile)
	info, err := os.Stat(path)
	if err != nil {
		info = nil
	}
	if !force && sig.same(info) {
		return cur
	}
	var s state
	if info != nil {
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) > 64<<10 || json.Unmarshal(raw, &s) != nil || s.V != 1 {
			s = state{}
		}
	}
	d.apply(s, fileSig{info}, 0)
	return d.snapshot()
}

func (d *Details) snapshot() state {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cur
}

// apply makes s the state of this process. A new switch-on (Gen) starts
// this process's byte count from zero.
func (d *Details) apply(s state, sig fileSig, reported int64) {
	kept := make([]string, 0, len(s.On))
	for _, id := range s.On {
		if d.byID[id] != nil {
			kept = append(kept, id)
		}
	}
	s.On = kept
	until, _ := time.Parse(time.RFC3339, s.Until)
	d.mu.Lock()
	defer d.mu.Unlock()
	if s.Gen != d.cur.Gen || len(s.On) == 0 {
		d.used.Store(0)
		d.reported.Store(0)
	} else {
		d.reported.Add(reported)
	}
	d.base.Store(max(0, s.Used-d.reported.Load()))
	d.cur, d.until, d.sig = s, until, sig
	enabled := d.base.Load()+d.used.Load() < d.limit.Load() &&
		(until.IsZero() || d.now().Before(until)) &&
		(d.boot == "" || s.Boot == "" || s.Boot == d.boot)
	for _, c := range d.list {
		c.on.Store(enabled && slices.Contains(s.On, c.id))
	}
}

// write stores s and applies it. The caller holds lock().
func (d *Details) write(s state, reported int64) error {
	d.mu.Lock()
	dir := d.dir
	d.mu.Unlock()
	if dir == "" {
		d.apply(s, fileSig{}, reported)
		return nil
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".detail-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	path := filepath.Join(dir, stateFile)
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return err
	}
	info, _ := os.Stat(path)
	d.apply(s, fileSig{info}, reported)
	return nil
}

// offReason says why s must switch off now, or "".
func (d *Details) offReason(s state) string {
	if len(s.On) == 0 {
		return ""
	}
	d.mu.Lock()
	boot, until, now := d.boot, d.until, d.now()
	d.mu.Unlock()
	switch {
	case boot != "" && s.Boot != "" && s.Boot != boot:
		return "restart"
	case !until.IsZero() && !now.Before(until):
		return "expired"
	case d.base.Load()+d.used.Load() >= d.limit.Load():
		return "bytes"
	}
	return ""
}

// check follows the file and reconciles any local work. All file reads that
// can apply state serialize with Set, including reads that need no flock.
func (d *Details) check() {
	reason := d.reconcile()
	if reason != "" {
		d.auditOff(reason)
	}
}

func (d *Details) reconcile() string {
	d.fileMu.Lock()
	defer d.fileMu.Unlock()
	s := d.load(false)
	if d.offReason(s) == "" && d.used.Load() == d.reported.Load() {
		return ""
	}
	d.mu.Lock()
	dir := d.dir
	d.mu.Unlock()
	unlock := lockDir(dir)
	defer unlock()
	s = d.load(true)
	if reason := d.offReason(s); reason != "" {
		if d.write(state{V: 1, On: []string{}, Boot: d.bootID()}, 0) == nil {
			d.logChange(nil, time.Time{}, reason, "")
			return reason
		}
		// Keep the generation and its usage so the next check can retry.
		d.mu.Lock()
		d.disable()
		d.mu.Unlock()
		return ""
	}
	if add := d.used.Load() - d.reported.Load(); add > 0 && len(s.On) != 0 {
		s.Used += add
		_ = d.write(s, add) // leave usage pending for retry on failure
	}
	return ""
}

// count reserves the bytes of a line before it is written. It shares only
// the in-memory lock with apply, so a busy disk cannot delay the reservation
// or let a reservation charge a generation that ended during the write.
func (c *Detail) count(n int64) bool {
	d := c.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if !c.On() {
		return false
	}
	if d.base.Load()+d.used.Add(n) >= d.limit.Load() {
		d.disable()
	}
	return true
}

// disable switches the local categories off. The caller holds mu.
func (d *Details) disable() {
	for _, c := range d.list {
		c.on.Store(false)
	}
}

// FlushDetails enforces the local byte limit, including limits lowered
// since the last line. The watcher or Flush persists usage.
func FlushDetails() {
	list := registry.Load()
	if list == nil {
		return
	}
	for _, d := range *list {
		if d.base.Load()+d.used.Load() >= d.limit.Load() {
			d.mu.Lock()
			if d.base.Load()+d.used.Load() >= d.limit.Load() {
				d.disable()
			}
			d.mu.Unlock()
		}
	}
}

// flushDetailUsage is for orderly process exit, after producers have
// stopped. A short CGI may exit before its watcher's first tick.
func flushDetailUsage() {
	if list := registry.Load(); list != nil {
		for _, d := range *list {
			if d.used.Load() != d.reported.Load() {
				d.check()
			}
			d.mu.Lock()
			done := d.watchDone
			d.mu.Unlock()
			if done != nil {
				<-done
			}
		}
	}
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
	list := registry.Load()
	if list == nil {
		return nil
	}
	for _, d := range *list {
		if c := d.byID[id]; c != nil {
			return c
		}
	}
	return nil
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
)

// PendingEntry names one entry of the package's declared policy or executor
// that the approval does not cover, or one approved entry the package withdrew.
type PendingEntry struct {
	Kind    string   `json:"kind"`
	Change  string   `json:"change,omitempty"`
	Profile string   `json:"profile,omitempty"`
	API     string   `json:"api,omitempty"`
	Method  string   `json:"method,omitempty"`
	Version int      `json:"version,omitempty"`
	Op      string   `json:"op,omitempty"`
	Name    string   `json:"name,omitempty"`
	Fields  []string `json:"fields,omitempty"`
	From    string   `json:"from,omitempty"`
	To      string   `json:"to,omitempty"`
}

// Approval is what status reports about the package's declared pins.
type Approval struct {
	State          string         `json:"state"`
	PolicyDigest   string         `json:"package_policy_digest"`
	ExecutorDigest string         `json:"package_executor_digest"`
	Pending        []PendingEntry `json:"pending"`
	Withdrawn      []PendingEntry `json:"withdrawn"`
}

// pins are a policy with the digests of its bytes and of its executor.
type pins struct {
	Policy                       Policy
	PolicyDigest, ExecutorDigest string
}

// protectiveOps only reduce authority; an approval always keeps them.
var protectiveOps = []string{"status", "delegate.list", "delegate.revoke", "delegate.disable", "delegate.audit"}

// opGroup is the entry an operation belongs to: the job operations are one.
func opGroup(op string) string {
	if contains([]string{"root.start", "root.jobs.list", "root.jobs.get", "root.jobs.stop"}, op) {
		return "root.start"
	}
	return op
}

// globals are the fields whose change pauses the executor.
func globals(p Policy) []any {
	return []any{p.Version, p.Package, p.App, p.Entry, p.Scope, p.Destinations, p.Lifetime, p.RootState, p.Portal, p.Timeouts, p.Start, p.Stop, p.Purge}
}

// tupleKey is the canonical form of one WebAPI tuple of a profile.
func tupleKey(profile, api, method string, version int, p WebAPIProfile) string {
	b, _ := json.Marshal([]any{profile, api, method, version, p.Purpose, p.RawMaxBytes})
	return "webapi:" + hashBytes(b)
}

// profileTupleKeys are the canonical forms of every tuple of a profile.
func profileTupleKeys(name string, p WebAPIProfile) []string {
	keys := []string{}
	for api, methods := range p.APIs {
		for method, versions := range methods {
			for _, v := range versions {
				keys = append(keys, tupleKey(name, api, method, v, p))
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// rootCanonical is a root program's meaning with defaults resolved.
func rootCanonical(r RootEntry) map[string]any {
	out := map[string]any{"digest": r.Digest, "kind": r.Kind, "schema": r.Schema, "shorthand": r.shorthand, "run": nil, "job": nil}
	if r.Run != nil {
		out["run"] = []any{r.Run.timeout(), r.Run.maxOutput()}
	}
	if r.Job != nil {
		out["job"] = []any{value(r.Job.TimeoutS, 0), r.Job.grace(), r.Job.concurrency(), r.Job.nice()}
	}
	return out
}

func rootKey(name string, r RootEntry) string {
	b, _ := json.Marshal([]any{name, rootCanonical(r)})
	return "root:" + hashBytes(b)
}

// rootFields are the members of a root program that differ.
func rootFields(a, b RootEntry) []string {
	x, y := rootCanonical(a), rootCanonical(b)
	fields := []string{}
	for _, k := range []string{"digest", "kind", "schema", "run", "job"} {
		xb, _ := json.Marshal(x[k])
		yb, _ := json.Marshal(y[k])
		if string(xb) != string(yb) {
			fields = append(fields, k)
		}
	}
	if x["shorthand"] != y["shorthand"] && !contains(fields, "run") {
		fields = append(fields, "run")
	}
	return fields
}

type tuple struct {
	api, method string
	version     int
}

func tuples(p WebAPIProfile) []tuple {
	out := []tuple{}
	for api, methods := range p.APIs {
		for method, versions := range methods {
			for _, v := range versions {
				out = append(out, tuple{api, method, v})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.api != b.api {
			return a.api < b.api
		}
		if a.method != b.method {
			return a.method < b.method
		}
		return a.version < b.version
	})
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// effectivePolicy is the approved policy reduced to the entries the package
// declares with the same meaning. It never holds anything the approved policy
// does not. ok is false when a global field differs: the executor then stays
// paused. withdrawn holds the canonical keys of approved entries the package
// withdrew before; the result adds those it withdraws now.
func effectivePolicy(approved, declared pins, withdrawn map[string]bool) (eff Policy, out Approval, next map[string]bool, ok bool) {
	out = Approval{State: "current", PolicyDigest: declared.PolicyDigest, ExecutorDigest: declared.ExecutorDigest, Pending: []PendingEntry{}, Withdrawn: []PendingEntry{}}
	if !reflect.DeepEqual(globals(approved.Policy), globals(declared.Policy)) {
		return Policy{}, out, withdrawn, false
	}
	// A package that declares exactly the approval has nothing withdrawn.
	next = map[string]bool{}
	if declared.PolicyDigest != approved.PolicyDigest || declared.ExecutorDigest != approved.ExecutorDigest {
		for k := range withdrawn {
			next[k] = true
		}
	}
	a, d := approved.Policy, declared.Policy
	eff = a
	eff.Operations, eff.Root, eff.WebAPI = nil, nil, nil
	pending := func(p PendingEntry) { out.Pending = append(out.Pending, p) }
	drop := func(key string, p PendingEntry) { next[key] = true; out.Withdrawn = append(out.Withdrawn, p) }

	// Operations, the job operations as one entry.
	kept := map[string]bool{}
	reported := map[string]bool{}
	for _, op := range a.Operations {
		g := opGroup(op)
		key := "op:" + g
		switch {
		case contains(protectiveOps, op):
			kept[op] = true
		case !contains(d.Operations, op):
			if !reported[key] {
				reported[key] = true
				drop(key, PendingEntry{Kind: "operation", Op: g})
			}
		case !next[key]:
			kept[op] = true
		}
	}
	for _, op := range a.Operations {
		if opGroup(op) == "root.start" && !kept["root.start"] {
			delete(kept, op)
		}
	}
	for _, op := range a.Operations {
		if kept[op] {
			eff.Operations = append(eff.Operations, op)
		}
	}
	for _, op := range d.Operations {
		if g := opGroup(op); !kept[op] && !reported["pending:"+g] {
			reported["pending:"+g] = true
			pending(PendingEntry{Kind: "operation", Change: "added", Op: g})
		}
	}

	// WebAPI tuples.
	webapi := kept["webapi.call"]
	for _, name := range sortedKeys(a.WebAPI) {
		ap := a.WebAPI[name]
		dp, declaredProfile := d.WebAPI[name]
		same := declaredProfile && dp.Purpose == ap.Purpose && dp.RawMaxBytes == ap.RawMaxBytes
		for _, t := range tuples(ap) {
			key := tupleKey(name, t.api, t.method, t.version, ap)
			if !same || !dp.allows(t.api, t.method, t.version) {
				drop(key, PendingEntry{Kind: "webapi", Profile: name, API: t.api, Method: t.method, Version: t.version})
				continue
			}
			if !webapi || next[key] {
				continue
			}
			if eff.WebAPI == nil {
				eff.WebAPI = map[string]WebAPIProfile{}
			}
			p, found := eff.WebAPI[name]
			if !found {
				p = WebAPIProfile{Purpose: ap.Purpose, RawMaxBytes: ap.RawMaxBytes, APIs: map[string]map[string][]int{}}
			}
			if p.APIs[t.api] == nil {
				p.APIs[t.api] = map[string][]int{}
			}
			p.APIs[t.api][t.method] = append(p.APIs[t.api][t.method], t.version)
			eff.WebAPI[name] = p
		}
	}
	for _, name := range sortedKeys(d.WebAPI) {
		dp := d.WebAPI[name]
		for _, t := range tuples(dp) {
			if eff.WebAPI[name].allows(t.api, t.method, t.version) {
				continue
			}
			change := "added"
			if a.WebAPI[name].allows(t.api, t.method, t.version) {
				change = "changed"
			}
			pending(PendingEntry{Kind: "webapi", Change: change, Profile: name, API: t.api, Method: t.method, Version: t.version})
		}
	}

	// Root programs, each whole.
	for _, name := range sortedKeys(a.Root) {
		ae := a.Root[name]
		key := rootKey(name, ae)
		de, declaredEntry := d.Root[name]
		if !declaredEntry || rootKey(name, de) != key {
			drop(key, PendingEntry{Kind: "root", Name: name})
			continue
		}
		if next[key] {
			continue
		}
		if eff.Root == nil {
			eff.Root = map[string]RootEntry{}
		}
		eff.Root[name] = ae
	}
	for _, name := range sortedKeys(d.Root) {
		if _, found := eff.Root[name]; found {
			continue
		}
		if ae, found := a.Root[name]; found && rootKey(name, ae) != rootKey(name, d.Root[name]) {
			pending(PendingEntry{Kind: "root", Change: "changed", Name: name, Fields: rootFields(ae, d.Root[name])})
		} else {
			pending(PendingEntry{Kind: "root", Change: "added", Name: name})
		}
	}
	// A lifecycle step runs only when its program is effective.
	for _, step := range []*string{&eff.Start, &eff.Stop, &eff.Purge} {
		if _, found := eff.Root[*step]; !found {
			*step = ""
		}
	}

	if declared.ExecutorDigest != approved.ExecutorDigest {
		pending(PendingEntry{Kind: "executor", From: approved.ExecutorDigest, To: declared.ExecutorDigest})
	}
	if len(out.Pending) > 0 {
		out.State = "partial"
	}
	return eff, out, next, true
}

// withdrawnRecord is runtime/withdrawn.json: the entries the package withdrew
// from the approved policy whose digest it names.
type withdrawnRecord struct {
	PolicyDigest string   `json:"policy_digest"`
	Entries      []string `json:"entries"`
}

func readWithdrawn(runtime, pd string) map[string]bool {
	out := map[string]bool{}
	f, err := openRegular(filepath.Join(runtime, "withdrawn.json"))
	if err != nil {
		return out
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !ownedByRoot(info) || info.Mode().Perm() != 0600 {
		return out
	}
	b, err := readLimited(f, maxRequest)
	var r withdrawnRecord
	if err != nil || strictJSON(b, &r) != nil || r.PolicyDigest != pd {
		return out
	}
	for _, k := range r.Entries {
		out[k] = true
	}
	return out
}

func writeWithdrawn(runtime, pd string, entries map[string]bool) error {
	path := filepath.Join(runtime, "withdrawn.json")
	if len(entries) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(withdrawnRecord{PolicyDigest: pd, Entries: sortedKeys(entries)})
	if err != nil || len(b) > maxRequest {
		return errors.New("withdrawn record size")
	}
	f, err := os.CreateTemp(runtime, ".withdrawn-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		if _, err = f.Write(b); err == nil {
			err = f.Sync()
		}
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// evaluateApproval reads the package's declared policy and executor and
// computes the effective policy against the approved ones. It persists newly
// withdrawn entries. ok is false when the executor must stay paused.
func evaluateApproval(ctx context.Context, approved pins, target, runtime string) (Policy, Approval, bool) {
	dir, err := filepath.EvalSymlinks(target)
	if err != nil {
		return Policy{}, Approval{}, false
	}
	b, _, err := readLifecycleFile(filepath.Join(dir, "policy.json"), int(maxPolicyBytes))
	if err != nil {
		return Policy{}, Approval{}, false
	}
	policy, err := parsePolicy(b, approved.Policy.Package)
	if err != nil {
		return Policy{}, Approval{}, false
	}
	ed, err := digestFile(ctx, filepath.Join(dir, "executor"), maxExecutorBytes)
	if err != nil {
		return Policy{}, Approval{}, false
	}
	previous := readWithdrawn(runtime, approved.PolicyDigest)
	eff, out, next, ok := effectivePolicy(approved, pins{Policy: policy, PolicyDigest: hashBytes(b), ExecutorDigest: ed}, previous)
	if ok && !reflect.DeepEqual(previous, next) {
		if err := writeWithdrawn(runtime, approved.PolicyDigest, next); err != nil {
			return Policy{}, Approval{}, false
		}
	}
	return eff, out, ok
}

// pending answers the first pending entry match accepts, or nil.
func (e *Executor) pending(match func(PendingEntry) bool) *PendingEntry {
	for _, p := range e.approval.Pending {
		if match(p) {
			return &p
		}
	}
	return nil
}

func pendingDeny(p *PendingEntry) Response {
	r := deny("APPROVAL_PENDING")
	r.Entry = p
	return r
}

// excluded refuses an operation outside the effective policy.
func (e *Executor) excluded(op string) Response {
	if p := e.pending(func(p PendingEntry) bool { return p.Kind == "operation" && p.Op == opGroup(op) }); p != nil {
		return pendingDeny(p)
	}
	return deny("POLICY_DENIED")
}

// unknown refuses a request this executor does not know. While another
// executor is pending, the package expects that one.
func (e *Executor) unknown(code string) Response {
	if p := e.pending(func(p PendingEntry) bool { return p.Kind == "executor" }); p != nil {
		return pendingDeny(p)
	}
	return deny(code)
}

func (e *Executor) rootDeny(code, name string) Response {
	if code == "APPROVAL_PENDING" {
		return pendingDeny(e.pending(func(p PendingEntry) bool { return p.Kind == "root" && p.Name == name }))
	}
	return deny(code)
}

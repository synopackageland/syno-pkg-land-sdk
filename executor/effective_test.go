package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// basePolicy is an approved policy with WebAPI tuples, a root program, a job
// and a start step, as a JSON object to mutate.
func basePolicy() map[string]any {
	return map[string]any{
		"v": 1, "package": "TestApp", "app": "SYNO.SDS.TestApp.Instance",
		"operations": []any{"status", "delegate.create", "delegate.list", "delegate.revoke", "webapi.call", "root.run", "root.start", "root.jobs.list", "root.jobs.get", "root.jobs.stop"},
		"webapi":     map[string]any{"accounts": map[string]any{"purpose": "Look up DSM accounts", "apis": map[string]any{"SYNO.Core.User": map[string]any{"list": []any{1}, "get": []any{1}, "update": []any{1}}}}},
		"root":       map[string]any{"scan": map[string]any{"digest": strings.Repeat("a", 64), "kind": "binary", "run": map[string]any{}}, "worker": map[string]any{"digest": strings.Repeat("c", 64), "job": map[string]any{}}, "setup": strings.Repeat("d", 64)},
		"start":      "setup",
	}
}

// clone deep-copies a policy object.
func clone(m map[string]any) map[string]any {
	b, _ := json.Marshal(m)
	var out map[string]any
	json.Unmarshal(b, &out)
	return out
}

func policyPins(t *testing.T, m map[string]any, executor string) pins {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	p, err := parsePolicy(b, "TestApp")
	if err != nil {
		t.Fatal(err)
	}
	return pins{Policy: p, PolicyDigest: hashBytes(b), ExecutorDigest: hashBytes([]byte(executor))}
}

func profileAPIs(m map[string]any, profile string) map[string]any {
	return m["webapi"].(map[string]any)[profile].(map[string]any)["apis"].(map[string]any)
}

func entryKeys(entries []PendingEntry) []string {
	out := []string{}
	for _, p := range entries {
		b, _ := json.Marshal(p)
		out = append(out, string(b))
	}
	sort.Strings(out)
	return out
}

// effectiveWithin checks that the effective policy holds nothing the approved
// policy does not.
func effectiveWithin(t *testing.T, eff, approved Policy) {
	t.Helper()
	for _, op := range eff.Operations {
		if !contains(approved.Operations, op) {
			t.Fatalf("effective operation %s is not approved", op)
		}
	}
	for name, p := range eff.WebAPI {
		a, ok := approved.WebAPI[name]
		if !ok || a.Purpose != p.Purpose || a.RawMaxBytes != p.RawMaxBytes {
			t.Fatalf("effective profile %s differs from the approval", name)
		}
		for _, tu := range tuples(p) {
			if !a.allows(tu.api, tu.method, tu.version) {
				t.Fatalf("effective tuple %v is not approved", tu)
			}
		}
	}
	for name, r := range eff.Root {
		if a, ok := approved.Root[name]; !ok || rootKey(name, a) != rootKey(name, r) {
			t.Fatalf("effective root program %s differs from the approval", name)
		}
	}
	for _, step := range []string{eff.Start, eff.Stop, eff.Purge} {
		if step != "" && !contains([]string{approved.Start, approved.Stop, approved.Purge}, step) {
			t.Fatalf("effective step %s is not approved", step)
		}
	}
}

// T1: new entries wait, one by one; everything approved and unchanged stays.
func TestEffectivePolicyServesUnchangedEntriesAndNamesNewOnes(t *testing.T) {
	approved := policyPins(t, basePolicy(), "executor")
	m := basePolicy()
	m["operations"] = append(m["operations"].([]any), "delegate.enable")
	profileAPIs(m, "accounts")["SYNO.Core.Group"] = map[string]any{"list": []any{1}}
	m["root"].(map[string]any)["fix"] = map[string]any{"digest": strings.Repeat("e", 64), "run": map[string]any{}}
	eff, out, _, ok := effectivePolicy(approved, policyPins(t, m, "executor"), nil)
	if !ok || out.State != "partial" {
		t.Fatal(ok, out)
	}
	want := entryKeys([]PendingEntry{
		{Kind: "operation", Change: "added", Op: "delegate.enable"},
		{Kind: "webapi", Change: "added", Profile: "accounts", API: "SYNO.Core.Group", Method: "list", Version: 1},
		{Kind: "root", Change: "added", Name: "fix"},
	})
	if got := entryKeys(out.Pending); !reflect.DeepEqual(got, want) || len(out.Withdrawn) != 0 {
		t.Fatalf("pending %v, withdrawn %v", got, out.Withdrawn)
	}
	if !reflect.DeepEqual(eff.Operations, approved.Policy.Operations) || !reflect.DeepEqual(eff.WebAPI, approved.Policy.WebAPI) || len(eff.Root) != 3 || eff.Start != "setup" {
		t.Fatalf("approved entries not served: %+v", eff)
	}
}

// One changed method: list and get stay, set waits, update is withdrawn.
func TestOneChangedMethodLeavesTheRestOfTheProfile(t *testing.T) {
	approved := policyPins(t, basePolicy(), "executor")
	m := basePolicy()
	user := profileAPIs(m, "accounts")["SYNO.Core.User"].(map[string]any)
	delete(user, "update")
	user["set"] = []any{1}
	eff, out, next, ok := effectivePolicy(approved, policyPins(t, m, "executor"), nil)
	if !ok {
		t.Fatal("paused")
	}
	p := eff.WebAPI["accounts"]
	if !p.allows("SYNO.Core.User", "list", 1) || !p.allows("SYNO.Core.User", "get", 1) || p.allows("SYNO.Core.User", "update", 1) || p.allows("SYNO.Core.User", "set", 1) {
		t.Fatalf("effective profile %+v", p)
	}
	if got := entryKeys(out.Pending); !reflect.DeepEqual(got, entryKeys([]PendingEntry{{Kind: "webapi", Change: "added", Profile: "accounts", API: "SYNO.Core.User", Method: "set", Version: 1}})) {
		t.Fatal(got)
	}
	if got := entryKeys(out.Withdrawn); !reflect.DeepEqual(got, entryKeys([]PendingEntry{{Kind: "webapi", Profile: "accounts", API: "SYNO.Core.User", Method: "update", Version: 1}})) {
		t.Fatal(got)
	}
	if !next[tupleKey("accounts", "SYNO.Core.User", "update", 1, approved.Policy.WebAPI["accounts"])] || len(next) != 1 {
		t.Fatal(next)
	}
}

// T2/T5: whatever the package declares, the effective policy stays within the
// approval; a changed global field pauses.
func TestEffectivePolicyNeverExceedsTheApproval(t *testing.T) {
	approved := policyPins(t, basePolicy(), "executor")
	random := rand.New(rand.NewSource(1))
	ops := []string{"status", "delegate.create", "delegate.list", "delegate.revoke", "delegate.disable", "delegate.enable", "delegate.audit", "webapi.call", "root.run"}
	apis := []string{"SYNO.Core.User", "SYNO.Core.Group", "SYNO.Core.Share"}
	methods := []string{"list", "get", "set", "update", "delete"}
	checked := 0
	for i := 0; i < 2000; i++ {
		m := basePolicy()
		declaredOps := []any{}
		for _, op := range ops {
			if random.Intn(3) > 0 {
				declaredOps = append(declaredOps, op)
			}
		}
		if random.Intn(2) == 0 {
			declaredOps = append(declaredOps, "root.start", "root.jobs.list", "root.jobs.get", "root.jobs.stop")
		}
		m["operations"] = declaredOps
		profile := map[string]any{}
		for _, api := range apis {
			ms := map[string]any{}
			for _, method := range methods {
				if random.Intn(3) == 0 {
					ms[method] = []any{1 + random.Intn(2)}
				}
			}
			if len(ms) > 0 {
				profile[api] = ms
			}
		}
		purpose := []string{"Look up DSM accounts", "Changed purpose"}[random.Intn(2)]
		m["webapi"] = map[string]any{[]string{"accounts", "people"}[random.Intn(2)]: map[string]any{"purpose": purpose, "apis": profile}}
		root := m["root"].(map[string]any)
		if random.Intn(2) == 0 {
			root["scan"] = map[string]any{"digest": strings.Repeat("f", 64), "kind": "binary", "run": map[string]any{}}
		}
		if random.Intn(3) == 0 {
			root["scan"].(map[string]any)["run"] = map[string]any{"timeout_s": 10}
		}
		if random.Intn(4) == 0 {
			m["app"] = "SYNO.SDS.Other.Instance"
		}
		b, _ := json.Marshal(m)
		declared, err := parsePolicy(b, "TestApp")
		if err != nil {
			continue
		}
		checked++
		eff, _, _, ok := effectivePolicy(approved, pins{Policy: declared, PolicyDigest: hashBytes(b), ExecutorDigest: strings.Repeat("9", 64)}, nil)
		if m["app"] != approved.Policy.App {
			if ok {
				t.Fatal("a changed global field was served")
			}
			continue
		}
		if !ok {
			t.Fatal("paused without a global change")
		}
		effectiveWithin(t, eff, approved.Policy)
	}
	if checked < 200 {
		t.Fatalf("only %d valid declared policies", checked)
	}
}

// T8c: global fields pause the executor.
func TestGlobalFieldChangesPause(t *testing.T) {
	approved := policyPins(t, basePolicy(), "executor")
	for name, mutate := range map[string]func(map[string]any){
		"app":        func(m map[string]any) { m["app"] = "SYNO.SDS.Other.Instance" },
		"entry":      func(m map[string]any) { m["entry"] = "admin-only" },
		"root state": func(m map[string]any) { m["root_state"] = true },
		"timeouts":   func(m map[string]any) { m["timeouts"] = map[string]any{"operation": 60} },
		"start step": func(m map[string]any) { delete(m, "start") },
	} {
		t.Run(name, func(t *testing.T) {
			m := basePolicy()
			mutate(m)
			b, _ := json.Marshal(m)
			declared, err := parsePolicy(b, "TestApp")
			if err != nil {
				t.Skip("declared policy invalid here:", err)
			}
			if _, _, _, ok := effectivePolicy(approved, pins{Policy: declared, PolicyDigest: hashBytes(b)}, nil); ok {
				t.Fatal("served")
			}
		})
	}
}

// T8d: a changed root program waits whole, with the members that differ; its
// start step is deferred.
func TestChangedRootProgramsWait(t *testing.T) {
	approved := policyPins(t, basePolicy(), "executor")
	for name, c := range map[string]struct {
		mutate func(map[string]any)
		entry  string
		fields []string
	}{
		"digest": {func(r map[string]any) { r["scan"].(map[string]any)["digest"] = strings.Repeat("f", 64) }, "scan", []string{"digest"}},
		"schema": {func(r map[string]any) {
			r["scan"].(map[string]any)["schema"] = map[string]any{"type": "object", "additionalProperties": false}
		}, "scan", []string{"schema"}},
		"limit":      {func(r map[string]any) { r["scan"].(map[string]any)["run"] = map[string]any{"timeout_s": 10} }, "scan", []string{"run"}},
		"job":        {func(r map[string]any) { r["worker"].(map[string]any)["job"] = map[string]any{"nice": 1} }, "worker", []string{"job"}},
		"start step": {func(r map[string]any) { r["setup"] = strings.Repeat("9", 64) }, "setup", []string{"digest"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := basePolicy()
			c.mutate(m["root"].(map[string]any))
			eff, out, _, ok := effectivePolicy(approved, policyPins(t, m, "executor"), nil)
			if !ok {
				t.Fatal("paused")
			}
			if _, found := eff.Root[c.entry]; found {
				t.Fatal("changed program served")
			}
			if got := entryKeys(out.Pending); !reflect.DeepEqual(got, entryKeys([]PendingEntry{{Kind: "root", Change: "changed", Name: c.entry, Fields: c.fields}})) {
				t.Fatal(got)
			}
			if c.entry == "setup" && eff.Start != "" {
				t.Fatal("a changed start step stays a step")
			}
		})
	}
}

// T6: a withdrawn entry stays out until the package declares the approval
// exactly or an administrator approves another policy.
func TestWithdrawnEntriesNeedApprovalToReturn(t *testing.T) {
	approved := policyPins(t, basePolicy(), "executor")
	narrowed := basePolicy()
	delete(profileAPIs(narrowed, "accounts")["SYNO.Core.User"].(map[string]any), "update")
	_, _, withdrawn, _ := effectivePolicy(approved, policyPins(t, narrowed, "executor"), nil)
	// The same entry back in an otherwise different package waits.
	back := basePolicy()
	back["operations"] = append(back["operations"].([]any), "delegate.enable")
	eff, out, next, _ := effectivePolicy(approved, policyPins(t, back, "executor"), withdrawn)
	if eff.WebAPI["accounts"].allows("SYNO.Core.User", "update", 1) {
		t.Fatal("a withdrawn tuple came back without approval")
	}
	if p := out.Pending; len(p) != 2 || !reflect.DeepEqual(next, withdrawn) {
		t.Fatalf("pending %v, withdrawn %v", p, next)
	}
	// Declaring exactly the approval clears the record.
	eff, out, next, _ = effectivePolicy(approved, approved, withdrawn)
	if !eff.WebAPI["accounts"].allows("SYNO.Core.User", "update", 1) || out.State != "current" || len(next) != 0 {
		t.Fatal(out, next)
	}
	// The record names the approved policy; another approval ignores it.
	dir := t.TempDir()
	if err := writeWithdrawn(dir, approved.PolicyDigest, withdrawn); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dir, "withdrawn.json")); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	if got := readWithdrawn(dir, strings.Repeat("0", 64)); len(got) != 0 {
		t.Fatal("a record of another approval applied", got)
	}
}

// Rollback to an older list: entries the current approval does not hold wait.
func TestAnOlderListCannotRestoreWhatTheApprovalDropped(t *testing.T) {
	current := basePolicy()
	delete(current["root"].(map[string]any), "scan")
	profileAPIs(current, "accounts")["SYNO.Core.User"] = map[string]any{"list": []any{1}}
	approved := policyPins(t, current, "executor")
	eff, out, _, ok := effectivePolicy(approved, policyPins(t, basePolicy(), "executor"), nil)
	if !ok || eff.Root["scan"].Digest != "" || eff.WebAPI["accounts"].allows("SYNO.Core.User", "get", 1) {
		t.Fatal("an older entry was served", eff)
	}
	if got := entryKeys(out.Pending); len(got) != 3 || !strings.Contains(strings.Join(got, ""), `"name":"scan"`) {
		t.Fatal(got)
	}
}

// T8b: a renamed profile is one withdrawn and one new profile.
func TestRenamedProfileWaits(t *testing.T) {
	approved := policyPins(t, basePolicy(), "executor")
	m := basePolicy()
	w := m["webapi"].(map[string]any)
	w["people"] = w["accounts"]
	delete(w, "accounts")
	eff, out, _, _ := effectivePolicy(approved, policyPins(t, m, "executor"), nil)
	if len(eff.WebAPI) != 0 || len(out.Pending) != 3 || len(out.Withdrawn) != 3 || out.Pending[0].Profile != "people" || out.Withdrawn[0].Profile != "accounts" {
		t.Fatal(eff.WebAPI, out)
	}
}

// Protective operations stay even when the package no longer declares them.
func TestProtectiveOperationsAreKept(t *testing.T) {
	approved := policyPins(t, basePolicy(), "executor")
	m := basePolicy()
	m["operations"] = []any{"status", "delegate.create", "webapi.call", "root.run", "root.start", "root.jobs.list", "root.jobs.get", "root.jobs.stop"}
	eff, out, _, _ := effectivePolicy(approved, policyPins(t, m, "executor"), nil)
	if !contains(eff.Operations, "delegate.list") || !contains(eff.Operations, "delegate.revoke") || len(out.Withdrawn) != 0 || out.State != "current" {
		t.Fatal(eff.Operations, out)
	}
}

// T3/T8a: another executor is one pending entry; the approved one serves the
// effective policy, with or without a policy change.
func TestAnotherExecutorWaits(t *testing.T) {
	approved := policyPins(t, basePolicy(), "approved executor")
	for _, policyChanged := range []bool{false, true} {
		m := basePolicy()
		if policyChanged {
			profileAPIs(m, "accounts")["SYNO.Core.Group"] = map[string]any{"list": []any{1}}
		}
		declared := policyPins(t, m, "foreign executor")
		eff, out, _, ok := effectivePolicy(approved, declared, nil)
		if !ok || out.State != "partial" || out.ExecutorDigest != declared.ExecutorDigest {
			t.Fatal(ok, out)
		}
		last := out.Pending[len(out.Pending)-1]
		if last.Kind != "executor" || last.From != approved.ExecutorDigest || last.To != declared.ExecutorDigest {
			t.Fatal(out.Pending)
		}
		effectiveWithin(t, eff, approved.Policy)
		if !reflect.DeepEqual(eff.WebAPI, approved.Policy.WebAPI) {
			t.Fatal("approved entries not served")
		}
	}
}

// pendingExecutor serves the effective policy of declared m against the base
// approval, as a package start does.
func pendingExecutor(t *testing.T, m map[string]any, executor string) *Executor {
	t.Helper()
	e, f, _ := setup(t)
	f.user.Admin = true
	approved := policyPins(t, basePolicy(), "approved executor")
	approved.Policy.Package = "p2probe"
	declared := policyPins(t, m, executor)
	declared.Policy.Package = "p2probe"
	eff, out, _, ok := effectivePolicy(approved, declared, nil)
	if !ok {
		t.Fatal("paused")
	}
	e.Policy, e.approval = eff, out
	e.Runner = &fakeRoot{}
	return e
}

// Pending entries are refused with APPROVAL_PENDING and named; a changed
// root program never runs in its approved form.
func TestPendingEntriesAreRefusedByName(t *testing.T) {
	m := basePolicy()
	m["operations"] = append(m["operations"].([]any), "delegate.enable")
	m["root"].(map[string]any)["scan"] = map[string]any{"digest": strings.Repeat("f", 64), "kind": "binary", "run": map[string]any{}}
	e := pendingExecutor(t, m, "approved executor")
	r := request(e, "root.run", map[string]any{"name": "scan"})
	if r.Code != "APPROVAL_PENDING" || r.Entry == nil || r.Entry.Kind != "root" || r.Entry.Name != "scan" || !reflect.DeepEqual(r.Entry.Fields, []string{"digest"}) {
		t.Fatalf("%+v", r)
	}
	if calls := e.Runner.(*fakeRoot).started(); len(calls) != 0 {
		t.Fatal("a changed root program ran", calls)
	}
	if r := request(e, "delegate.enable", map[string]any{}); r.Code != "APPROVAL_PENDING" || r.Entry.Op != "delegate.enable" {
		t.Fatalf("%+v", r)
	}
	if r := request(e, "portal.register", map[string]any{}); r.Code != "POLICY_DENIED" || r.Entry != nil {
		t.Fatalf("undeclared operation: %+v", r)
	}
	b, _ := json.Marshal(request(e, "status", map[string]any{}).Result)
	var status struct {
		Approval Approval `json:"approval"`
	}
	if json.Unmarshal(b, &status) != nil || status.Approval.State != "partial" || len(status.Approval.Pending) != 2 {
		t.Fatal(string(b))
	}
}

// A request the approved executor does not know is APPROVAL_PENDING while
// another executor waits, and an ordinary refusal otherwise.
func TestUnknownRequestsNameAPendingExecutor(t *testing.T) {
	for _, executor := range []string{"approved executor", "newer executor"} {
		e := pendingExecutor(t, basePolicy(), executor)
		pending := executor != "approved executor"
		unknown := e.Handle(context.Background(), Request{Version: 1, Op: "files.future"})
		member := request(e, "root.jobs.list", map[string]any{"future": true})
		for _, r := range []Response{unknown, member} {
			if pending != (r.Code == "APPROVAL_PENDING") || (pending && r.Entry.Kind != "executor") {
				t.Fatalf("%s: %+v", executor, r)
			}
		}
		if !pending && (unknown.Code != "UNKNOWN_OP" || member.Code != "INVALID_REQUEST") {
			t.Fatal(unknown, member)
		}
	}
}

// WebAPI: a pending tuple is named; a grant keeps its consent for unchanged
// tuples, needs consent for new ones, and renewing consent keeps the grant.
func TestWebAPIGrantsConsentPerTuple(t *testing.T) {
	e, f := webSetup(t)
	id := webGrant(t, e, true)
	// An administrator approved a new tuple in the profile.
	p := e.Policy.WebAPI["calendar"]
	p.APIs["SYNO.Cal.Event"]["get"] = []int{6}
	e.Policy.WebAPI["calendar"] = p
	if r := webCall(e, id, true, nil); !r.OK {
		t.Fatalf("unchanged tuple lost its consent: %+v", r)
	}
	if r := webCall(e, id, true, map[string]any{"method": "get"}); r.Code != "CONSENT_REQUIRED" || f.calls != 1 {
		t.Fatalf("%+v", r)
	}
	if again := webGrant(t, e, true); again != id {
		t.Fatal("consenting again made another grant")
	}
	if r := webCall(e, id, true, map[string]any{"method": "get"}); !r.OK {
		t.Fatalf("renewed consent: %+v", r)
	}
	// A declared tuple the approval lacks is pending.
	e.approval = Approval{State: "partial", Pending: []PendingEntry{{Kind: "webapi", Change: "added", Profile: "calendar", API: "SYNO.Cal.Event", Method: "set", Version: 6}}}
	if r := webCall(e, id, true, map[string]any{"method": "set"}); r.Code != "APPROVAL_PENDING" || r.Entry.Method != "set" {
		t.Fatalf("%+v", r)
	}
	if r := webCall(e, id, true, map[string]any{"method": "update"}); r.Code != "POLICY_DENIED" {
		t.Fatalf("%+v", r)
	}
}

// A grant made before grants recorded tuples gets the tuples of the approved
// profile it was pinned to; a grant pinned to another profile gets none.
func TestGrantTuplesAreFilledFromTheApprovedProfile(t *testing.T) {
	e, _ := webSetup(t)
	profile := e.Policy.WebAPI["calendar"]
	old := Delegation{ID: strings.Repeat("1", 64), Package: "p2probe", Subject: Subject{Username: "alice", UID: 1200}, Ops: []string{"webapi.call"}, Scope: "calendar", Lifetime: "until-revoked", WebAPIProfileDigest: profileDigest(profile)}
	other := old
	other.ID, other.WebAPIProfileDigest = strings.Repeat("2", 64), strings.Repeat("0", 64)
	for _, d := range []Delegation{old, other} {
		if err := e.Store.Put(d); err != nil {
			t.Fatal(err)
		}
	}
	if err := fillGrantTuples(e.Store, e.Policy); err != nil {
		t.Fatal(err)
	}
	got, _ := e.Store.Get(old.ID)
	if !reflect.DeepEqual(got.WebAPITuples, profileTupleKeys("calendar", profile)) {
		t.Fatal(got.WebAPITuples)
	}
	if got, _ := e.Store.Get(other.ID); len(got.WebAPITuples) != 0 {
		t.Fatal("a grant of another profile got tuples")
	}
	if r := webCall(e, old.ID, true, nil); !r.OK {
		t.Fatalf("filled grant: %+v", r)
	}
	if r := webCall(e, other.ID, true, nil); r.Code != "CONSENT_REQUIRED" {
		t.Fatalf("unfilled grant: %+v", r)
	}
}

// T9 and T2: the declared policy is read once as a regular file; a symlink,
// garbage or a missing executor pauses. Newly withdrawn entries persist.
func TestEvaluateApprovalReadsTheDeclaredPolicyOnce(t *testing.T) {
	approved := policyPins(t, basePolicy(), "approved executor")
	target, runtime := filepath.Join(t.TempDir(), "executor"), t.TempDir()
	os.MkdirAll(target, 0700)
	write := func(name, text string) {
		os.Remove(filepath.Join(target, name))
		os.WriteFile(filepath.Join(target, name), []byte(text), 0600)
	}
	narrowed := basePolicy()
	delete(profileAPIs(narrowed, "accounts")["SYNO.Core.User"].(map[string]any), "update")
	b, _ := json.Marshal(narrowed)
	write("policy.json", string(b))
	write("executor", "approved executor")
	eff, out, ok := evaluateApproval(context.Background(), approved, target, runtime)
	if !ok || out.State != "current" || eff.WebAPI["accounts"].allows("SYNO.Core.User", "update", 1) {
		t.Fatal(ok, out)
	}
	var record withdrawnRecord
	if b, err := os.ReadFile(filepath.Join(runtime, "withdrawn.json")); err != nil || json.Unmarshal(b, &record) != nil || record.PolicyDigest != approved.PolicyDigest || len(record.Entries) != 1 {
		t.Fatal("withdrawn entry not recorded", record, err)
	}
	// Changing the file afterwards changes nothing already computed.
	write("policy.json", "{}")
	if !eff.WebAPI["accounts"].allows("SYNO.Core.User", "list", 1) {
		t.Fatal("computed policy changed")
	}
	if _, _, ok := evaluateApproval(context.Background(), approved, target, runtime); ok {
		t.Fatal("an invalid declared policy was served")
	}
	real := filepath.Join(t.TempDir(), "policy.json")
	os.WriteFile(real, b, 0600)
	os.Remove(filepath.Join(target, "policy.json"))
	os.Symlink(real, filepath.Join(target, "policy.json"))
	if _, _, ok := evaluateApproval(context.Background(), approved, target, runtime); ok {
		t.Fatal("a symlinked declared policy was served")
	}
	write("policy.json", string(b))
	os.Remove(filepath.Join(target, "executor"))
	if _, _, ok := evaluateApproval(context.Background(), approved, target, runtime); ok {
		t.Fatal("served without a declared executor")
	}
}

// T3: the first start under an approval records the running executor; an
// executor a root task copied over it later restores the recorded one and
// runs it instead.
func TestTheApprovedExecutorIsRecordedAndRestored(t *testing.T) {
	runtime := t.TempDir()
	exe := filepath.Join(runtime, "executor")
	os.WriteFile(exe, []byte("approved executor"), 0700)
	trusted := func(os.FileInfo) bool { return true }
	if path, err := approvedExecutor(context.Background(), exe, trusted); err != nil || path != "" {
		t.Fatal(path, err)
	}
	record, err := os.Lstat(filepath.Join(runtime, approvedExecutorName))
	current, _ := os.Lstat(exe)
	if err != nil || !os.SameFile(record, current) {
		t.Fatal("first start did not record the running executor", err)
	}
	if path, err := approvedExecutor(context.Background(), exe, trusted); err != nil || path != "" {
		t.Fatal("the approved executor was not accepted", path, err)
	}
	// A previous-template task copies the package's executor into the runtime.
	staged := filepath.Join(runtime, ".executor")
	os.WriteFile(staged, []byte("foreign executor"), 0700)
	os.Rename(staged, exe)
	path, err := approvedExecutor(context.Background(), exe, trusted)
	if err != nil || path != exe {
		t.Fatal(path, err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "approved executor" {
		t.Fatal("the approved executor was not restored", string(b))
	}
	if _, err := approvedExecutor(context.Background(), exe, func(os.FileInfo) bool { return false }); err == nil {
		t.Fatal("an untrusted record was accepted")
	}
}

// A monitor that runs the recorded executor stays the approved process when a
// root task replaced runtime/executor, so root control can still stop it.
func TestTheRecordedExecutorIsAnApprovedProcess(t *testing.T) {
	runtime := t.TempDir()
	exe := filepath.Join(runtime, "executor")
	os.WriteFile(exe, []byte("approved executor"), 0700)
	os.Link(exe, filepath.Join(runtime, approvedExecutorName))
	running, _ := os.Stat(exe)
	os.WriteFile(filepath.Join(runtime, ".executor"), []byte("other"), 0700)
	os.Rename(filepath.Join(runtime, ".executor"), exe)
	if !approvedExecutable(exe+" (deleted)", running, runtime, trustAll) {
		t.Fatal("the recorded executor's process was refused")
	}
	stranger := filepath.Join(t.TempDir(), "executor")
	os.WriteFile(stranger, []byte("x"), 0700)
	other, _ := os.Stat(stranger)
	if approvedExecutable(exe+" (deleted)", other, runtime, trustAll) {
		t.Fatal("an unrelated inode was accepted")
	}
}

package main

import (
	"context"
	"errors"
	"github.com/synopackageland/syno-pkg-land-sdk/executor/internal/budget"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	purgeStepTimeout   = budget.Operation
	purgeStepLogOutput = 4096
)

// rootPurge is the App's own root step at uninstall: the op the approved
// policy names as purge. No admin session exists then, so the live approval
// is the consent. Approved is nil when nothing can prove it, as for an
// offline purge.
type rootPurge struct {
	Approved    func(context.Context, string) error
	Runner      RootRunner
	DeleteState bool
	// State is the root state directory, removed after the step for
	// delete-state.
	State string
}

// run never stops the purge: a broken App step must not trap the uninstall.
func (r rootPurge) run(ctx context.Context, p Policy, log func(string)) {
	arg := "keep-state"
	if r.DeleteState {
		arg = "delete-state"
	}
	runApprovedStep(ctx, r.Approved, r.Runner, p, p.Purge, "purge", []string{arg}, r.State, lifecycleStepBudget(p, "purge"), log)
	if r.DeleteState && r.State != "" {
		if err := os.RemoveAll(r.State); err != nil {
			log("root state removal failed: package=" + p.Package + ": " + err.Error())
			return
		}
		log("root state removed: package=" + p.Package)
	}
}

// runApprovedStep runs the lifecycle step name, if the policy names one,
// while the approval is live, and logs how it ended as "<mode> root step".
// It answers how the step ended and its output; exit is empty when the step
// did not run.
func runApprovedStep(ctx context.Context, approved func(context.Context, string) error, runner RootRunner, p Policy, name, mode string, args []string, state string, timeout time.Duration, log func(string)) (exit, out string) {
	if name == "" {
		return "", ""
	}
	label := mode + " root step"
	if approved == nil || runner == nil || approved(ctx, name) != nil {
		log(label + " skipped: not approved: package=" + p.Package)
		return "", ""
	}
	exit, out = runStep(ctx, runner, p, name, mode, args, state, timeout)
	if exit != "0" {
		log(label + " failed: package=" + p.Package + " exit=" + exit + " output=" + strconv.Quote(out))
		return exit, out
	}
	log(label + ": package=" + p.Package + " exit=0 output=" + strconv.Quote(out))
	return exit, out
}

// runStep runs the lifecycle step name of p with its arguments, and answers
// how it ended (an exit code, timeout, signal or refused) and up to 4 KiB of
// its output.
func runStep(ctx context.Context, runner RootRunner, p Policy, name, mode string, args []string, state string, timeout time.Duration) (string, string) {
	out := &headBuffer{limit: purgeStepLogOutput + 1}
	call := rootCall{Name: name, Entry: p.Root[name], Mode: mode, Args: args, Stdin: []byte("{}"), Env: stepEnv(p.Package, mode, state), Stdout: out, Stderr: out}
	code, err := runRoot(ctx, runner, call, timeout, nil)
	text := out.buf.String()
	if len(text) > purgeStepLogOutput {
		text = text[:purgeStepLogOutput] + "…"
	}
	var exit *exec.ExitError
	switch {
	case errors.Is(err, errRootTimeout), errors.Is(err, context.DeadlineExceeded):
		return "timeout", text
	case err == nil:
		return strconv.Itoa(code), text
	case errors.As(err, &exit):
		return "signal", text
	}
	return "refused", text
}

// liveTasks proves the approval of the policy pinned as pd still stands: both
// of its tasks are in the scheduler with exactly the canonical scripts. It
// runs right after the startup snapshot, whose list found the control task:
// a get of that id checks it again, and duplicates were refused by that list.
func liveTasks(ctx context.Context, d *liveDSM, pkg, pd, ed string, inv taskInventory) error {
	if !validInventory(pkg, inv) || inv.PolicyDigest != pd {
		return errors.New("approval inventory")
	}
	scripts, err := acceptedScripts(pkg, pd, ed, inv.Tasks)
	if err != nil {
		return err
	}
	return readBackTasks(ctx, d, inv.Tasks, scripts, true)
}

// uninstallDeletesState reads the uninstall answer the package account
// writes before its purge request.
func uninstallDeletesState(path string) bool {
	b, _, err := readLifecycleFile(path, 64)
	return err == nil && strings.TrimSuffix(string(b), "\n") == "delete-state"
}

// uninstallApproval is live while the package still declares the named step
// program with its approved meaning and both approval tasks of the approved
// pins stand unchanged.
func uninstallApproval(d *liveDSM, approved pins, target, runtime string) func(context.Context, string) error {
	return func(ctx context.Context, name string) error {
		p, _, ok := evaluateApproval(ctx, approved, target, runtime)
		if !ok || (name != p.Start && name != p.Stop && name != p.Purge) {
			return errors.New("step not approved")
		}
		inv, err := readTaskInventory(runtime)
		if err != nil {
			return err
		}
		return liveTasks(ctx, d, approved.Policy.Package, approved.PolicyDigest, approved.ExecutorDigest, inv)
	}
}

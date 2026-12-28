package delegate

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"golang.org/x/sys/unix"
)

// Root's diagnostic file stays readable while the executor socket is paused.
// Never accept a file supplied by the App or from a configurable client.
var approvalDigestRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

func protectedApproval(c ExecutorClient) json.RawMessage {
	client, ok := c.(*Client)
	if !ok || client == nil {
		return nil
	}
	dir := filepath.Dir(client.Socket)
	pkg := filepath.Base(dir)
	if client.Socket != "/run/synopkgland/"+pkg+"/executor.sock" {
		return nil
	}
	return readProtectedApproval(dir, pkg)
}

// A protected comparison with a changed policy explains why a missing socket
// awaits approval. An unchanged policy can be starting an INFO-anchored
// executor upgrade without any new approval, so its diagnostics must not
// bypass the normal start grace. This is a readiness hint, never a grant.
func approvalPending(c ExecutorClient) bool {
	var diff struct {
		Old string `json:"old_policy_digest"`
		New string `json:"new_policy_digest"`
	}
	return json.Unmarshal(protectedApproval(c), &diff) == nil && diff.Old != diff.New
}

// approvalStateBase holds each approved package's protected state: the
// executor's root boot and control tasks create <base>/<package> (root:root
// 0700) before the executor first runs, and the uninstall purge removes it.
// The executor has kept it at this path since its first release.
const approvalStateBase = "/usr/local/etc/synopkgland"

// neverApproved reports that no approval exists for an executor to come up
// from, so a missing socket right after a start is the approval state, not a
// start. Both root-made directories must be confirmed absent (ENOENT): the
// package's protected state directory, and the socket's directory, which
// only a running executor creates. The state directory is outside /run, so a
// reboot keeps it, and an upgrade keeps it too; only the uninstall purge,
// which also deletes the approval's tasks, removes it. Any other answer
// (EACCES from a root-only parent, a directory that exists, a Client without
// the path) is not proof, and keeps the start grace. The App can neither
// create nor remove anything under these root-owned parents. This is a
// readiness hint for refusing sooner, never a grant: either way the client
// refuses before sending a byte, and the executor's own checks decide every
// request it receives.
func neverApproved(c ExecutorClient) bool {
	client, ok := c.(*Client)
	if !ok || client == nil || client.approvalState == "" {
		return false
	}
	for _, dir := range []string{client.approvalState, filepath.Dir(client.Socket)} {
		if _, err := os.Lstat(dir); !errors.Is(err, syscall.ENOENT) {
			return false
		}
	}
	return true
}

func readProtectedApproval(dir, pkg string) json.RawMessage {
	parent, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer parent.Close()
	st, err := parent.Stat()
	if err != nil || !st.IsDir() || !rootReadOnly(st) {
		return nil
	}
	fd, err := unix.Openat(int(parent.Fd()), "approval.json", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	f := os.NewFile(uintptr(fd), "approval.json")
	defer f.Close()
	st, err = f.Stat()
	if err != nil || !st.Mode().IsRegular() || !rootReadOnly(st) || st.Size() > 128*1024 {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, 128*1024+1))
	if err != nil || len(b) > 128*1024 {
		return nil
	}
	var v struct {
		Package  string `json:"package"`
		Old      string `json:"old_policy_digest"`
		New      string `json:"new_policy_digest"`
		Executor string `json:"new_executor_digest"`
	}
	if json.Unmarshal(b, &v) != nil || v.Package != pkg || !approvalDigestRE.MatchString(v.Old) || !approvalDigestRE.MatchString(v.New) || !approvalDigestRE.MatchString(v.Executor) {
		return nil
	}
	return b
}
func rootReadOnly(st os.FileInfo) bool {
	raw, ok := st.Sys().(*syscall.Stat_t)
	return ok && raw.Uid == 0 && st.Mode().Perm()&0022 == 0
}

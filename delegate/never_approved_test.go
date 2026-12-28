package delegate

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// startedClient is a package whose start was requested this second and whose
// executor does not listen. approved: the root-made protected state directory
// exists, as after any approval; otherwise it is confirmed absent, as on a
// fresh install. The socket's directory is absent in both, as after a reboot.
func startedClient(t *testing.T, approved bool) (*Client, string) {
	t.Helper()
	root := t.TempDir()
	state := filepath.Join(root, "etc", "pkg")
	if approved {
		if err := os.MkdirAll(state, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	data := t.TempDir()
	box := filepath.Join(data, "executor")
	if err := os.MkdirAll(box, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(box, "control"), []byte("start\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Client{Socket: filepath.Join(root, "run", "pkg", "executor.sock"), Mailbox: box, Timeout: 5 * time.Second, approvalState: state}
	return c, data
}

// A first install: the package starts, nobody approved it yet, and the
// approval window must ask at once instead of saying "starting" for the whole
// start grace. status, executor.status and root.run answer without waiting.
func TestNeverApprovedPackageNeedsApprovalAtOnce(t *testing.T) {
	c, data := startedClient(t, false)
	for _, op := range []string{"status", "root.run"} {
		begin := time.Now()
		code(t, c.Call(context.Background(), op, nil, nil, nil), CodeExecutorUnavailable)
		if took := time.Since(begin); took > 500*time.Millisecond {
			t.Fatalf("%s waited %v for an executor that was never approved", op, took)
		}
	}
	if got := (&Service{Client: c}).Status(context.Background(), nil); got.State != "needs-admin-approval" || got.Reason != CodeExecutorUnavailable {
		t.Fatalf("delegate status %+v", got)
	}
	out := executorCall(t, c, data, executorAlice, "executor.status", `{}`)
	got, _ := out["data"].(map[string]any)
	if out["success"] != true || got["ready"] != false || got["state"] != "paused" || got["reason"] != "executor_not_listening" {
		t.Fatalf("executor.status %v", out)
	}
}

// The same second after a start, an approved package (its protected state is
// there, even with /run emptied by a reboot) still gets the start grace:
// status says APP_STARTING and work waits for the executor.
func TestApprovedPackageKeepsTheStartGrace(t *testing.T) {
	c, data := startedClient(t, true)
	code(t, c.Call(context.Background(), "status", nil, nil, nil), CodeAppStarting)
	if got := (&Service{Client: c}).Status(context.Background(), nil); got.State != "blocked" || got.Reason != CodeAppStarting {
		t.Fatalf("delegate status %+v", got)
	}
	if out := executorCall(t, c, data, executorAlice, "executor.status", `{}`); envelopeCode(out) != CodeAppStarting {
		t.Fatalf("executor.status %v", out)
	}
	time.AfterFunc(300*time.Millisecond, func() {
		if err := os.MkdirAll(filepath.Dir(c.Socket), 0o700); err != nil {
			t.Error(err)
			return
		}
		l, err := net.Listen("unix", c.Socket)
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() { l.Close() })
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		bufio.NewReader(conn).ReadBytes('\n')
		conn.Write([]byte(`{"ok":true,"result":{}}` + "\n"))
	})
	if err := c.Call(context.Background(), "root.run", nil, nil, nil); err != nil {
		t.Fatalf("work did not wait for the approved executor: %v", err)
	}
}

// Only a confirmed absence of both directories counts: a socket directory
// that exists (an executor ran this boot), or a client built without the
// path, keeps today's answer.
func TestUnreadableApprovalEvidenceKeepsTheStartGrace(t *testing.T) {
	c, _ := startedClient(t, false)
	if err := os.MkdirAll(filepath.Dir(c.Socket), 0o700); err != nil {
		t.Fatal(err)
	}
	code(t, c.Call(context.Background(), "status", nil, nil, nil), CodeAppStarting)
	plain, _ := startedClient(t, false)
	plain.approvalState = ""
	code(t, plain.Call(context.Background(), "status", nil, nil, nil), CodeAppStarting)
}

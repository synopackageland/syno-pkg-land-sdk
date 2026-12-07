package ipc

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestIngressSocketPath(t *testing.T) {
	if got := IngressSocket("SampleApp"); got != "/var/packages/SampleApp/var/ingress/ingress.sock" {
		t.Fatal(got)
	}
	for _, pkg := range []string{"", "../x", "a/b", "1App"} {
		if _, err := ListenIngress(context.Background(), pkg); err == nil {
			t.Errorf("listen accepted %q", pkg)
		}
		if err := PrepareIngress(pkg); err == nil {
			t.Errorf("prepare accepted %q", pkg)
		}
	}
}

// The directory is 0711 so nginx can traverse it, the socket 0666 so it can
// connect, and closing removes only the socket this listener created.
func TestIngressListenerModesAndCleanup(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "ingress")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := listenIngress(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(dir); err != nil || st.Mode().Perm() != 0o711 {
		t.Fatalf("directory mode: %v %v", st, err)
	}
	socket := filepath.Join(dir, "ingress.sock")
	if st, err := os.Lstat(socket); err != nil || st.Mode()&os.ModeSocket == 0 || st.Mode().Perm() != 0o666 {
		t.Fatalf("socket mode: %v %v", st, err)
	}
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Write([]byte("ok"))
			c.Close()
		}
	}()
	c, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2)
	if _, err := c.Read(buf); err != nil || string(buf) != "ok" {
		t.Fatalf("read %q %v", buf, err)
	}
	c.Close()
	// A live listener is never replaced.
	if _, err := listenIngress(context.Background(), root); err == nil {
		t.Fatal("replaced a live listener")
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(socket); !os.IsNotExist(err) {
		t.Fatal("socket left behind")
	}
	ln.Close()
}

func TestIngressReplacesStaleSocketOnly(t *testing.T) {
	root := t.TempDir()
	if err := prepareIngress(root); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "ingress", "ingress.sock")
	stale, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	stale.Close()
	// What a crashed daemon leaves behind.
	if err := os.Chmod(socket, 0o666); err != nil {
		t.Fatal(err)
	}
	ln, err := listenIngress(context.Background(), root)
	if err != nil {
		t.Fatalf("stale socket: %v", err)
	}
	ln.Close()
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := listenIngress(context.Background(), root); err == nil {
		t.Fatal("replaced a regular file")
	}
	if _, err := os.Lstat(socket); err != nil {
		t.Fatal("regular file removed")
	}
}

// Another account that could write var, or a symlink in place of the
// directory, would let something else own the path nginx connects to.
func TestIngressRefusesUnsafeDirectories(t *testing.T) {
	shared := t.TempDir()
	if err := os.Chmod(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := listenIngress(context.Background(), shared); err == nil {
		t.Fatal("accepted a world-writable var")
	}
	if err := os.Chmod(shared, 0o775); err != nil {
		t.Fatal(err)
	}
	if err := prepareIngress(shared); err == nil {
		t.Fatal("accepted a group-writable var")
	}
	root, elsewhere := t.TempDir(), t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(root, "ingress")); err != nil {
		t.Fatal(err)
	}
	if _, err := listenIngress(context.Background(), root); err == nil {
		t.Fatal("followed a symlinked ingress directory")
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatal("created a socket through the symlink")
	}
	if _, err := listenIngress(context.Background(), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("created a missing var")
	}
}

package compose

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestServerLogStateIsMountedReadOnlyIntoEveryService(t *testing.T) {
	req := upstreamProject(t, "immich")
	req.ServerLog = true
	p, err := Build(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Services) < 2 {
		t.Fatal("fixture has too few services")
	}
	for _, inv := range p.Services {
		found := false
		for _, m := range inv.Mounts {
			if m.Target == ServerLogTarget {
				found = m.Source == "/var/packages/Fixture/target/compose/serverlog" && m.ReadOnly && m.Type == "bind"
			}
		}
		s := p.Effective.Services[inv.Service]
		if !found || s.Environment[ServerLogEnv] == nil || *s.Environment[ServerLogEnv] != ServerLogTarget {
			t.Fatalf("%s: mount or variable missing: %+v", inv.Service, inv.Mounts)
		}
	}

	req = upstreamProject(t, "immich")
	if p, err = Build(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	for _, inv := range p.Services {
		for _, m := range inv.Mounts {
			if m.Target == ServerLogTarget {
				t.Fatal("mounted without server_log")
			}
		}
	}
}

func TestServerLogDirectoryIsPreparedPrivate(t *testing.T) {
	project := t.TempDir()
	if err := prepareServerLog(project); err != nil {
		t.Fatal(err)
	}
	if err := prepareServerLog(project); err != nil {
		t.Fatal("not idempotent:", err)
	}
	st, err := os.Lstat(filepath.Join(project, "serverlog"))
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Fatalf("directory: %v %v", st, err)
	}
	other := t.TempDir()
	if err := os.Symlink(project, filepath.Join(other, "serverlog")); err != nil {
		t.Fatal(err)
	}
	if prepareServerLog(other) == nil {
		t.Fatal("followed a symlink")
	}
}

package compose

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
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

func TestServerLogFileIsMountedReadWriteIntoPackageAccountServices(t *testing.T) {
	req := upstreamProject(t, "immich")
	req.ServerLogFile = true
	p, err := Build(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// A container-root service binds no host directory: it keeps only its output.
	for _, inv := range p.Services {
		orig := req.Services[inv.Service]
		policy := orig
		policy.RunAs = &RunAs{Mode: "container-root", Reason: "x"}
		req.Services[inv.Service] = policy
		if p2, err := Build(context.Background(), req); err == nil {
			p = p2
			break
		}
		req.Services[inv.Service] = orig
	}
	roots := 0
	for _, inv := range p.Services {
		if inv.ContainerRoot {
			roots++
		}
		found := false
		for _, m := range inv.Mounts {
			if m.Target == ServerLogFileTarget {
				found = m.Source == "/var/packages/Fixture/target/compose/log" && !m.ReadOnly && m.Type == "bind" && m.Bind != nil
			}
		}
		s := p.Effective.Services[inv.Service]
		hasEnv := s.Environment[ServerLogFileEnv] != nil && *s.Environment[ServerLogFileEnv] == ServerLogFileTarget
		if inv.ContainerRoot == (found || hasEnv) {
			t.Fatalf("%s (root %v): mount %v, variable %v", inv.Service, inv.ContainerRoot, found, hasEnv)
		}
	}
	if roots != 1 {
		t.Fatal("no container-root service in the fixture")
	}
	req = upstreamProject(t, "immich")
	if p, err = Build(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	for _, inv := range p.Services {
		for _, m := range inv.Mounts {
			if m.Target == ServerLogFileTarget {
				t.Fatal("mounted without server_log_file")
			}
		}
	}
}

func TestServerLogFileRefusesReservedMounts(t *testing.T) {
	for _, v := range []types.ServiceVolumeConfig{
		{Type: "bind", Source: "${SYNOPKG_PKGVAR}/x", Target: "/synopkgland"},
		{Type: "bind", Source: "${SYNOPKG_PKGVAR}/x", Target: ServerLogFileTarget},
		{Type: "bind", Source: "${SYNOPKG_PKGVAR}/x", Target: ServerLogFileTarget + "/a"},
		{Type: "bind", Source: "/var/packages/Fixture/target/compose/log", Target: "/data"},
		{Type: "bind", Source: "/var/packages/Fixture/target/compose/log/a", Target: "/data"},
	} {
		s := types.ServiceConfig{Name: "app"}
		s.Volumes = []types.ServiceVolumeConfig{v}
		if err := addServerLogFile("Fixture", &s, false); err == nil || !strings.Contains(err.Error(), "COMPOSE_SERVER_LOG_INVALID") {
			t.Fatalf("%s:%s: %v", v.Source, v.Target, err)
		}
	}
}

package compose

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/compose-spec/compose-go/v2/types"
)

// ServerLogTarget is where every service of a Compose App with server log
// categories finds the detail state (detail.json) read-only; the gateway's
// settings.cgi writes it as the package account. ServerLogEnv names it for
// details.open() in the Node and Python runtimes.
const (
	ServerLogTarget    = "/synopkgland/serverlog"
	ServerLogEnv       = "SYNOPKGLAND_SERVERLOG_DIR"
	serverLogDirectory = "serverlog"
)

func serverLogSource(pkg string) string {
	return "/var/packages/" + pkg + "/target/compose/" + serverLogDirectory
}

// addServerLogMount gives a service the read-only state directory.
func addServerLogMount(pkg string, s *types.ServiceConfig) error {
	for _, m := range s.Volumes {
		if m.Target == "/synopkgland" || m.Target == ServerLogTarget || strings.HasPrefix(m.Target, ServerLogTarget+"/") {
			return problem("COMPOSE_SERVER_LOG_INVALID", "%s mounts %s, which the SDK reserves for the server log state", s.Name, m.Target)
		}
	}
	s.Volumes = append(s.Volumes, types.ServiceVolumeConfig{Type: "bind", Source: serverLogSource(pkg), Target: ServerLogTarget, ReadOnly: true, Bind: &types.ServiceVolumeBind{CreateHostPath: false}})
	setEnv(s, ServerLogEnv, ServerLogTarget)
	return nil
}

// prepareServerLog creates the package-owned state directory before the
// containers mount it. The package account keeps it private: services run
// as the package account or as container-root and can read it.
func prepareServerLog(project string) error {
	dir := filepath.Join(project, serverLogDirectory)
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0o077 != 0 {
		return problem("COMPOSE_SERVER_LOG_INVALID", "the server log directory must be a private directory")
	}
	if owner, ok := st.Sys().(*syscall.Stat_t); !ok || owner.Uid != uint32(os.Geteuid()) {
		return problem("COMPOSE_SERVER_LOG_INVALID", "the server log directory must be owned by the package account")
	}
	return nil
}

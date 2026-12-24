package installsettings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Port struct {
	Default  int    `json:"default"`
	Protocol string `json:"protocol"`
	// Conflict is "" (a port another service has registered is refused with a
	// PortConflictError naming that service) or ConflictWarn (it is reported
	// and the port is kept). Compose LAN ports use "" since
	// compose.LANPortConflictPolicy 2.
	Conflict string `json:"conflict,omitempty"`
	// Container names the Compose container ("<project>-<service>") that
	// Docker publishes this port for. Container Manager registers such a port
	// itself in docker_<container>-<n>.sc; the package's .sc leaves it out, because
	// a second registration of the same port makes Container Manager's profile
	// update fail (error 1202) on upgrade. Its own profile is not a conflict.
	Container string `json:"container,omitempty"`
}

// ConflictWarn keeps a port that DSM's service registry reports in use and
// reports a warning instead. Format, range, reserved and duplicate checks
// still refuse it; DSM's resource acquisition and binding stay the final check.
const ConflictWarn = "warn"

type PortConfig struct {
	Schema  int               `json:"schema"`
	Package string            `json:"package"`
	Ports   map[string]Port   `json:"ports"`
	Files   map[string]string `json:"files"`
}

// containerPattern is a Compose container name prefix: "<project>-<service>".
var containerPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,127}$`)

var ErrPort = errors.New("INSTALL_PORT_INVALID: choose an available non-reserved port between 1024 and 65535")

func portServiceID(pkg, key string) string {
	return "synopkgland." + strings.ReplaceAll(pkg, "_", "-") + "." + strings.ReplaceAll(key, "_", "-")
}

func ValidPort(n int) bool {
	if n < 1024 || n > 65535 {
		return false
	}
	switch n {
	case 1900, 5000, 5001, 5005, 5006, 5353, 6690:
		return false
	}
	return true
}
func portPath(path string) bool {
	switch path {
	case "sso/gateway.json", "sso/native-nginx.conf", "sso/native-origin-nginx.conf", "ui/config", "daemon/config.json", "compose/request.json", "install/settings.json":
		return true
	}
	return regexp.MustCompile(`^ui/[A-Za-z0-9_.-]+\.js$`).MatchString(path) && !strings.Contains(path, "..")
}
func portConfig(root *os.Root, pkg string) (PortConfig, error) {
	var cfg PortConfig
	f, err := root.Open("install/ports.json")
	if err != nil {
		return cfg, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return cfg, ErrPort
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil || cfg.Schema != 1 || cfg.Package != pkg || !packagePattern.MatchString(pkg) || len(cfg.Ports) == 0 || len(cfg.Ports) > 16 || len(cfg.Files) > 16 {
		return cfg, ErrPort
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return cfg, ErrPort
	}
	for key, p := range cfg.Ports {
		if !keyPattern.MatchString(key) || !ValidPort(p.Default) || (p.Protocol != "tcp" && p.Protocol != "udp") || (p.Conflict != "" && p.Conflict != ConflictWarn) || (p.Container != "" && !containerPattern.MatchString(p.Container)) {
			return cfg, ErrPort
		}
	}
	for path, template := range cfg.Files {
		if !portPath(path) || len(template) > 1<<20 {
			return cfg, ErrPort
		}
	}
	return cfg, nil
}
func portState(pkg, pkgvar string) (*os.Root, error) {
	root, err := openRoot(statePath(pkg, pkgvar))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	st, err := root.Lstat("install-ports")
	if err != nil {
		return nil, err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0077 != 0 || !owned(st) {
		return nil, ErrPort
	}
	return root.OpenRoot("install-ports")
}
func portValue(raw string) (int, error) {
	n, e := strconv.Atoi(raw)
	if e != nil || strconv.Itoa(n) != raw || !ValidPort(n) {
		return 0, ErrPort
	}
	return n, nil
}

func writePortFile(root *os.Root, path string, content []byte) error {
	st, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || !owned(st) {
		return ErrPort
	}
	tmp := path + ".ports.tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, st.Mode().Perm())
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	if _, err = f.Write(content); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return root.Rename(tmp, path)
}

// PreparePorts materializes only generated, bounded payload files. It does not
// touch DSM configuration, bind sockets, call a shell or create pkgvar.
// A warn-policy conflict is reported on stderr, which DSM keeps in the
// package's installation log.
func PreparePorts(payload, pkg, pkgvar string) error {
	return preparePortsWarn(payload, pkg, pkgvar, CheckPort, func(w string) { fmt.Fprintln(os.Stderr, w) })
}

type portCheck func(context.Context, string, string, Port, int) error

func preparePorts(payload, pkg, pkgvar string, check portCheck) error {
	return preparePortsWarn(payload, pkg, pkgvar, check, func(string) {})
}

// conflictWarning applies a port's conflict policy to a check result.
func conflictWarning(key string, p Port, n int, err error) (string, error) {
	if err == nil {
		return "", nil
	}
	if p.Conflict == ConflictWarn {
		return fmt.Sprintf("INSTALL_PORT_CONFLICT_WARNING: port %d (%s) may already be in use; it was kept: %v", n, key, err), nil
	}
	return "", fmt.Errorf("%w (%s)", err, key)
}

func preparePortsWarn(payload, pkg, pkgvar string, check portCheck, warn func(string)) error {
	if os.Getuid() == 0 || os.Getuid() != os.Geteuid() {
		return ErrPort
	}
	root, err := openRoot(payload)
	if err != nil {
		return err
	}
	defer root.Close()
	cfg, err := portConfig(root, pkg)
	if err != nil {
		return err
	}
	keys, values, err := selectPorts(cfg, pkg, pkgvar, check, warn)
	if err != nil {
		return err
	}
	return materializePorts(root, cfg, pkg, keys, values)
}

// CheckPorts runs the installer's port selection and checks without writing
// anything, for a package's preupgrade: a retained port that another service
// has registered stops the upgrade while the installed version is still intact.
func CheckPorts(payload, pkg, pkgvar string) error {
	return checkPorts(payload, pkg, pkgvar, CheckPort)
}

func checkPorts(payload, pkg, pkgvar string, check portCheck) error {
	if os.Getuid() == 0 || os.Getuid() != os.Geteuid() {
		return ErrPort
	}
	root, err := openRoot(payload)
	if err != nil {
		return err
	}
	defer root.Close()
	cfg, err := portConfig(root, pkg)
	if err != nil {
		return err
	}
	_, _, err = selectPorts(cfg, pkg, pkgvar, check, func(string) {})
	return err
}

// selectPorts chooses each declared port: a retained selection, else the
// wizard value (not during an upgrade), else the default; then checks it.
// On a fresh installation over retained package data, a retained port that
// another service has since registered gives way to the wizard value, so
// reinstalling is how an administrator moves it.
func selectPorts(cfg PortConfig, pkg, pkgvar string, check portCheck, warn func(string)) ([]string, map[string]int, error) {
	previous, err := portState(pkg, pkgvar)
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}
	if previous != nil {
		defer previous.Close()
	}
	upgrade := os.Getenv("SYNOPKG_PKG_STATUS") == "UPGRADE"
	values := map[string]int{}
	used := map[string]bool{}
	keys := make([]string, 0, len(cfg.Ports))
	for key := range cfg.Ports {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		p := cfg.Ports[key]
		// Retained selections, including pending changes, take precedence over
		// wizard defaults when installing over retained package data.
		raw, retained := "", false
		if previous != nil {
			b, e := readPrivate(previous, key+".value")
			if e != nil && !os.IsNotExist(e) {
				return nil, nil, e
			}
			raw, retained = string(b), len(b) > 0
		}
		wizard := ""
		if !upgrade {
			wizard = os.Getenv("pkgwizard_port_" + key)
		}
		if raw == "" {
			raw = wizard
		}
		if raw == "" {
			raw = strconv.Itoa(p.Default)
		}
		n, e := portValue(raw)
		if e != nil {
			return nil, nil, e
		}
		result := check(context.Background(), pkg, key, p, n)
		var conflict *PortConflictError
		if retained && wizard != "" && wizard != raw && errors.As(result, &conflict) && p.Conflict != ConflictWarn {
			if n, e = portValue(wizard); e != nil {
				return nil, nil, e
			}
			raw, retained = wizard, false
			result = check(context.Background(), pkg, key, p, n)
		}
		id := p.Protocol + ":" + raw
		if used[id] {
			return nil, nil, ErrPort
		}
		used[id] = true
		warning, e := conflictWarning(key, p, n, result)
		if e != nil {
			return nil, nil, conflictRemedy(e, pkg, key, p, upgrade, retained)
		}
		if warning != "" {
			warn(warning)
		}
		values[key] = n
	}
	return keys, values, nil
}

// conflictRemedy says what to do about a port another service holds.
func conflictRemedy(err error, pkg, key string, p Port, upgrade, retained bool) error {
	var conflict *PortConflictError
	if !errors.As(err, &conflict) {
		return err
	}
	why := ""
	if p.Container != "" {
		why = " Container Manager cannot publish a port that another service holds; installing anyway would fail at the next upgrade with error 1202."
	}
	how := " Choose another port for " + key + " in the install wizard."
	if upgrade || retained {
		how = " This is the port kept from the installed version. To choose another, uninstall " + pkg + " in Package Center and keep its data, then install this version again and choose another port for " + key + " in the install wizard; or free the port in the other service."
	}
	return &PortConflictRemedy{Conflict: conflict, Text: conflict.Error() + "." + why + how}
}

// PortConflictRemedy is a PortConflictError with what the administrator can do.
type PortConflictRemedy struct {
	Conflict *PortConflictError
	Text     string
}

func (e *PortConflictRemedy) Error() string { return e.Text }
func (e *PortConflictRemedy) Unwrap() error { return e.Conflict }

// materializePorts renders the generated files, selected values, DSM service
// definition and environment from the package's own port templates.
func materializePorts(root *os.Root, cfg PortConfig, pkg string, keys []string, values map[string]int) error {
	var err error
	outputs := map[string][]byte{}
	for path, template := range cfg.Files {
		for key, n := range values {
			template = strings.ReplaceAll(template, "@@PORT_"+key+"@@", strconv.Itoa(n))
		}
		if strings.Contains(template, "@@PORT_") {
			return ErrPort
		}
		outputs[path] = []byte(template)
	}
	for path, content := range outputs {
		if err = writePortFile(root, path, content); err != nil {
			return err
		}
	}
	if err = privateDir(root, "install/port-values"); err != nil {
		return err
	}
	var service, environment strings.Builder
	for _, key := range keys {
		n := values[key]
		p := cfg.Ports[key]
		if p.Container == "" {
			fmt.Fprintf(&service, "[%s]\ntitle=\"%s\"\ndesc=\"%s\"\nport_forward=\"no\"\ndst.ports=\"%d/%s\"\n\n", portServiceID(pkg, key), pkg, pkg, n, p.Protocol)
		}
		fmt.Fprintf(&environment, "SYNOPKGLAND_PORT_%s=%d\n", strings.ToUpper(key), n)
		if err = writePrivate(root, "install/port-values/"+key+".value", []byte(strconv.Itoa(n))); err != nil {
			return err
		}
	}
	if err = writePortFile(root, "install/"+pkg+".sc", []byte(service.String())); err != nil {
		return err
	}
	return writePrivate(root, "install/ports.env", []byte(environment.String()))
}

// ChangePorts saves ports for the next installation or upgrade, for an App's own
// settings page. Run it as the package account. Only declared keys change;
// format, range, reserved and duplicate values are refused and a conflict
// follows each port's policy (warnings are returned). Only the retained
// install-ports values change. Installed payload files, daemon inventory,
// nginx resources and PortValues stay unchanged across package stops/starts.
// ReadPortStatus distinguishes configured ports from the installed selection.
func ChangePorts(payload, pkg, pkgvar string, changes map[string]int) ([]string, error) {
	return changePorts(payload, pkg, pkgvar, changes, CheckPort)
}

func changePorts(payload, pkg, pkgvar string, changes map[string]int, check portCheck) ([]string, error) {
	if os.Getuid() == 0 || os.Getuid() != os.Geteuid() || len(changes) == 0 {
		return nil, ErrPort
	}
	root, err := openRoot(payload)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	cfg, err := portConfig(root, pkg)
	if err != nil {
		return nil, err
	}
	status, err := portStatuses(root, cfg, pkg, pkgvar)
	if err != nil {
		return nil, err
	}
	values := map[string]int{}
	keys := make([]string, 0, len(cfg.Ports))
	for key := range cfg.Ports {
		values[key] = status[key].Configured
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for key, n := range changes {
		if _, ok := cfg.Ports[key]; !ok || !ValidPort(n) {
			return nil, fmt.Errorf("%w (%s)", ErrPort, key)
		}
		values[key] = n
	}
	used := map[string]bool{}
	for _, key := range keys {
		id := cfg.Ports[key].Protocol + ":" + strconv.Itoa(values[key])
		if used[id] {
			return nil, fmt.Errorf("%w (%s)", ErrPort, key)
		}
		used[id] = true
	}
	var warnings []string
	for _, key := range keys {
		n, changed := changes[key]
		if !changed {
			continue
		}
		warning, e := conflictWarning(key, cfg.Ports[key], n, check(context.Background(), pkg, key, cfg.Ports[key], n))
		if e != nil {
			return nil, e
		}
		if warning != "" {
			warnings = append(warnings, warning)
		}
	}
	state, err := openRoot(statePath(pkg, pkgvar))
	if err != nil {
		return nil, err
	}
	defer state.Close()
	if err = privateDir(state, "install-ports"); err != nil {
		return nil, err
	}
	for _, key := range keys {
		if err = writePrivate(state, "install-ports/"+key+".value", []byte(strconv.Itoa(values[key]))); err != nil {
			return nil, err
		}
	}
	return warnings, nil
}

// PortStatus separates the saved selection from the port materialized by the
// installer. Effective is the port used when this installation starts; it does
// not prove that the package is running or that its listener is healthy.
type PortStatus struct {
	Configured int  `json:"configured"`
	Effective  int  `json:"effective"`
	Pending    bool `json:"pending"`
}

// PortsPendingMessage is an English hint for Apps to translate and display
// while any declared port is pending. Saving ports never requests a restart.
const PortsPendingMessage = "Port changes are saved. In Package Center, use Manual Install to reinstall this package or install an upgrade. If DSM rejects the same version, wait for the next upgrade. Restarting does not apply port changes."

// ReadPortStatus reads declared ports as the package account. A missing retained
// value falls back to the installed selection; corrupt state returns an error.
// Apps should combine this with their own listener health before claiming a
// port is currently listening.
func ReadPortStatus(payload, pkg, pkgvar string) (map[string]PortStatus, error) {
	root, err := openRoot(payload)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	cfg, err := portConfig(root, pkg)
	if err != nil {
		return nil, err
	}
	return portStatuses(root, cfg, pkg, pkgvar)
}

func portStatuses(root *os.Root, cfg PortConfig, pkg, pkgvar string) (map[string]PortStatus, error) {
	previous, err := portState(pkg, pkgvar)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if previous != nil {
		defer previous.Close()
	}
	status := make(map[string]PortStatus, len(cfg.Ports))
	for key := range cfg.Ports {
		b, err := readPrivate(root, "install/port-values/"+key+".value")
		if err != nil {
			return nil, err
		}
		effective, err := portValue(string(b))
		if err != nil {
			return nil, err
		}
		configured := effective
		if previous != nil {
			b, err := readPrivate(previous, key+".value")
			if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			if err == nil {
				configured, err = portValue(string(b))
				if err != nil {
					return nil, err
				}
			}
		}
		status[key] = PortStatus{Configured: configured, Effective: effective, Pending: configured != effective}
	}
	return status, nil
}

func RememberPorts(payload, pkg, pkgvar string) error {
	root, err := openRoot(payload)
	if err != nil {
		return err
	}
	defer root.Close()
	cfg, err := portConfig(root, pkg)
	if err != nil {
		return err
	}
	state, err := openRoot(statePath(pkg, pkgvar))
	if err != nil {
		return err
	}
	defer state.Close()
	if err = privateDir(state, "install-ports"); err != nil {
		return err
	}
	for key := range cfg.Ports {
		b, e := readPrivate(root, "install/port-values/"+key+".value")
		if e != nil {
			return e
		}
		if _, e = portValue(string(b)); e != nil {
			return e
		}
		if e = writePrivate(state, "install-ports/"+key+".value", b); e != nil {
			return e
		}
	}
	return nil
}

// PortValues returns the values materialized by the installer, never caller input.
func PortValues(payload string) (map[string]int, error) {
	root, err := openRoot(payload)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open("install/ports.json")
	if os.IsNotExist(err) {
		return map[string]int{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if len(raw) > 4<<20 {
		return nil, ErrPort
	}
	if os.IsNotExist(err) {
		return map[string]int{}, nil
	}
	if err != nil {
		return nil, err
	}
	var header struct {
		Package string `json:"package"`
	}
	if json.Unmarshal(raw, &header) != nil {
		return nil, ErrPort
	}
	cfg, err := portConfig(root, header.Package)
	if err != nil {
		return nil, err
	}
	values := map[string]int{}
	for key := range cfg.Ports {
		b, e := readPrivate(root, filepath.Join("install/port-values", key+".value"))
		if e != nil {
			return nil, e
		}
		n, e := portValue(string(b))
		if e != nil {
			return nil, e
		}
		values[key] = n
	}
	return values, nil
}

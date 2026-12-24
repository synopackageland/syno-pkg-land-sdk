package installsettings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const serviceTool = "/usr/syno/bin/servicetool"

// ErrPortCheck means service registration could not be checked. It deliberately
// does not wrap ErrPort: changing the selected port cannot repair a broken tool.
var ErrPortCheck = errors.New("INSTALL_PORT_CHECK_FAILED: retry installation; if this persists, ask the NAS administrator to check /usr/syno/bin/servicetool and DSM service registration")

// PortCheckError preserves command diagnostics separately from port conflicts.
// ExitCode is -1 when the tool could not start or was interrupted.
type PortCheckError struct {
	Reason   string
	ExitCode int
	Stderr   string
	Elapsed  time.Duration
	Cause    error
}

func (e *PortCheckError) Error() string {
	return fmt.Sprintf("%s (reason=%s exit_code=%d stderr=%s elapsed=%s cause=%v)", ErrPortCheck, e.Reason, e.ExitCode, strconv.QuoteToASCII(e.Stderr), e.Elapsed, e.Cause)
}

func (e *PortCheckError) Unwrap() error { return errors.Join(ErrPortCheck, e.Cause) }

// Keep draining the process pipes after the capture limit, so malformed tool
// output cannot grow memory or block the child before it exits.
type portToolOutput struct {
	raw       []byte
	truncated bool
}

func (b *portToolOutput) Write(p []byte) (int, error) {
	n := min(len(p), 16384-len(b.raw))
	b.raw = append(b.raw, p[:n]...)
	b.truncated = b.truncated || n < len(p)
	return len(p), nil
}

var portToolResponse = regexp.MustCompile(`^\s*IsConflict:\s*(true|false)\s+Port:\s*([0-9]+)\s+Protocol:\s*(tcp|udp)\s+ServiceName:\s*(\S+)\s*$`)

// CheckPort consults DSM's service definitions through a trusted absolute path.
// A loaded NAS may take arbitrarily long: only explicit caller cancellation or
// its deadline interrupts the command, never an SDK elapsed-time failure timer.
func CheckPort(ctx context.Context, pkg, key string, p Port, n int) error {
	return checkPort(ctx, serviceTool, pkg, key, p, n)
}

func checkPort(ctx context.Context, tool, pkg, key string, p Port, n int) error {
	started := time.Now()
	cmd := exec.CommandContext(ctx, tool, "--conf-port-conflict-check", "--"+p.Protocol, strconv.Itoa(n))
	var stdout, stderr portToolOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	elapsed := time.Since(started)
	failure := func(reason string, cause error) error {
		code := -1
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		summary := strings.Join(strings.Fields(string(stderr.raw)), " ")
		if len(summary) > 512 {
			summary = summary[:512] + "..."
		} else if stderr.truncated {
			summary += "..."
		}
		return &PortCheckError{Reason: reason, ExitCode: code, Stderr: summary, Elapsed: elapsed, Cause: cause}
	}
	if err != nil {
		return failure("exec", errors.Join(err, ctx.Err()))
	}
	match := portToolResponse.FindStringSubmatch(string(stdout.raw))
	if stdout.truncated || len(match) != 5 || match[2] != strconv.Itoa(n) || match[3] != p.Protocol {
		return failure("response", errors.New("unexpected service registry response"))
	}
	if match[1] == "false" || match[4] == portServiceID(pkg, key) || ownContainerProfile(match[4], p) {
		return nil
	}
	return &PortConflictError{Port: n, Protocol: p.Protocol, Key: key, Service: match[4], Title: serviceTitle(serviceDirs, match[4])}
}

// PortConflictError is a port that another service has registered with DSM.
// It wraps ErrPort. Service is DSM's service ID, Title its display title when
// a service definition names one.
type PortConflictError struct {
	Port     int
	Protocol string
	Key      string
	Service  string
	Title    string
}

func (e *PortConflictError) Error() string {
	name := strconv.Quote(e.Service)
	if e.Title != "" && e.Title != e.Service {
		name = strconv.Quote(e.Title) + " (" + e.Service + ")"
	}
	return fmt.Sprintf("INSTALL_PORT_CONFLICT: port %d/%s (%s) is registered by the DSM service %s", e.Port, e.Protocol, e.Key, name)
}

func (e *PortConflictError) Unwrap() error { return ErrPort }

// serviceDirs hold DSM's service definitions (<name>.sc files with
// [service-id] sections), as servicetool reads them.
var serviceDirs = []string{"/usr/local/etc/services.d", "/usr/syno/etc/services.d"}

var serviceTitleLine = regexp.MustCompile(`^title="([^"\x00-\x1f]{1,128})"$`)

// serviceTitle finds the title of a registered service for messages. It reads
// at most 512 definition files of 64 KiB each; an unknown title is "".
func serviceTitle(dirs []string, service string) string {
	section := "[" + service + "]"
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for i, entry := range entries {
			if i >= 512 || !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".sc") {
				continue
			}
			raw, err := readBounded(filepath.Join(dir, entry.Name()), 64<<10)
			if err != nil {
				continue
			}
			in := false
			for _, line := range strings.Split(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "[") {
					in = line == section
					continue
				}
				if m := serviceTitleLine.FindStringSubmatch(line); in && m != nil {
					return m[1]
				}
			}
		}
	}
	return ""
}

func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// ownContainerProfile reports whether a registered service is Container
// Manager's profile for the package's own container that publishes the port.
// Container Manager names it "<project>-<service>-<n>_<protocol>" in
// docker_<project>-<service>-<n>.sc, as an upgrade finds it from the version before.
func ownContainerProfile(service string, p Port) bool {
	if p.Container == "" {
		return false
	}
	rest, ok := strings.CutPrefix(service, p.Container+"-")
	if !ok {
		return false
	}
	n, ok := strings.CutSuffix(rest, "_"+p.Protocol)
	if !ok || n == "" {
		return false
	}
	_, err := strconv.Atoi(n)
	return err == nil
}

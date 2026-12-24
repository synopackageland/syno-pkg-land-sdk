package compose

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/synopackageland/syno-pkg-land-sdk/installsettings"
	"go.yaml.in/yaml/v4"
)

// LANPortConflictPolicy 2: a LAN port declares no conflict policy, so the
// installer refuses a port that another service has registered with DSM
// (Container Manager could not publish it, and the next upgrade would fail
// with 1202). CLIs that predate it declare "warn", which keeps the port.
const LANPortConflictPolicy = 2

// MaxLANPorts bounds how many ports one package opens on the LAN.
const MaxLANPorts = 8

// LANPort publishes one container port on every NAS address. The port the
// administrator chooses in the install wizard replaces Port. Without Target,
// the container listens on the chosen port too, which media servers need
// because they advertise their own port in ICE candidates.
type LANPort struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Target   int    `json:"target,omitempty"`
	Reason   string `json:"reason"`
}

// LANPortInventory is the reviewed, locked form of one LAN port. Env names
// both the Compose interpolation value and the container environment variable
// that carry the chosen port.
type LANPortInventory struct {
	Key      string `json:"key"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Target   int    `json:"target,omitempty"`
	Env      string `json:"env"`
	Reason   string `json:"reason"`
}

// Notice reports a Compose key the plan does not ship as written.
type Notice struct {
	Code    string `json:"code"`
	Service string `json:"service"`
	Key     string `json:"key"`
	Message string `json:"message"`
}

var lanPortKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// Gateway port keys belong to the identity gateway's own install ports.
var gatewayPortKeys = []string{"gateway_http", "gateway_https", "gateway_origin", "oidc_issuer"}

// LANPortContainer is the Compose container name prefix Container Manager
// registers a service's published ports under (docker_<prefix>-<n>.sc).
func LANPortContainer(r Request, service string) string {
	return r.ResourcePrefix + strings.ToLower(r.Package) + "-" + service
}

// LANPortEnv is the variable that carries a LAN port's chosen value.
func LANPortEnv(key string) string { return "SYNOPKGLAND_PORT_" + strings.ToUpper(key) }

func (l LANPortInventory) publish() string {
	target := "${" + l.Env + "}"
	if l.Target != 0 {
		target = strconv.Itoa(l.Target)
	}
	return "${" + l.Env + "}:" + target + "/" + l.Protocol
}

// planLANPorts validates one service's LAN ports against the install-port
// registration the CLI derived from the same declaration.
func planLANPorts(r Request, name string, policy ServicePolicy, host bool, egress string, seen map[string]bool) ([]LANPortInventory, error) {
	if len(policy.LANPorts) == 0 {
		return nil, nil
	}
	bad := func(format string, args ...any) error {
		return problem("COMPOSE_LAN_PORT_INVALID", "services.%s.lan_ports: %s", name, fmt.Sprintf(format, args...))
	}
	if host {
		return nil, bad("a host-network service listens on the NAS directly; publish LAN ports from a bridge service")
	}
	if egress != "internet" {
		return nil, bad("Docker publishes ports only through a non-internal bridge; declare egress: internet for this service")
	}
	var out []LANPortInventory
	for _, key := range slices.Sorted(maps.Keys(policy.LANPorts)) {
		l := policy.LANPorts[key]
		if !lanPortKey.MatchString(key) || slices.Contains(gatewayPortKeys, key) {
			return nil, bad("key %q must be 1-32 lowercase letters, digits or underscores, start with a letter and not name a gateway port", key)
		}
		if seen[key] {
			return nil, bad("key %q is declared twice", key)
		}
		seen[key] = true
		if l.Protocol != "tcp" && l.Protocol != "udp" {
			return nil, bad("%s protocol must be tcp or udp", key)
		}
		if !installsettings.ValidPort(l.Port) {
			return nil, bad("%s port must be 1024-65535 and not a DSM-reserved port", key)
		}
		if l.Target < 0 || l.Target > 65535 {
			return nil, bad("%s target must be a container port 1-65535", key)
		}
		reason := strings.TrimSpace(l.Reason)
		if reason == "" || len(l.Reason) > 160 || strings.ContainsFunc(l.Reason, func(c rune) bool { return c < 0x20 || c == 0x7f }) {
			return nil, bad("%s needs a reason of 1-160 printable characters that says who connects and why", key)
		}
		p, ok := r.InstallPorts[key]
		if !ok || p.Default != l.Port || p.Protocol != l.Protocol || (p.Conflict != "" && p.Conflict != installsettings.ConflictWarn) || p.Container != LANPortContainer(r, name) {
			return nil, bad("%s is not registered as an install port with the same default, protocol and container; use the matching CLI and SDK", key)
		}
		for other, o := range r.InstallPorts {
			if other != key && o.Protocol == l.Protocol && o.Default == l.Port {
				return nil, bad("%s default %d/%s is also the default of %s", key, l.Port, l.Protocol, other)
			}
		}
		out = append(out, LANPortInventory{Key: key, Port: l.Port, Protocol: l.Protocol, Target: l.Target, Env: LANPortEnv(key), Reason: reason})
	}
	if len(seen) > MaxLANPorts {
		return nil, problem("COMPOSE_LAN_PORT_INVALID", "a package may open at most %d LAN ports", MaxLANPorts)
	}
	return out, nil
}

// droppedKeyNotices names upstream keys the shipped document replaces, so a
// build never loses them silently. Ports that the Web ingress or a declared LAN
// port covers are not reported.
func droppedKeyNotices(r Request, s types.ServiceConfig, lan []LANPortInventory, rootContainer bool, isolated bool) []Notice {
	var notices []Notice
	var undeclared []string
	for _, p := range s.Ports {
		protocol := p.Protocol
		if protocol == "" {
			protocol = "tcp"
		}
		if r.Web != nil && r.Web.Service == s.Name && p.Target == r.Web.Port && protocol == "tcp" {
			continue
		}
		covered := false
		for _, l := range lan {
			target := l.Target
			if target == 0 {
				target = l.Port
			}
			if l.Protocol == protocol && int(p.Target) == target {
				covered = true
			}
		}
		if covered {
			continue
		}
		entry := strconv.FormatUint(uint64(p.Target), 10) + "/" + protocol
		if p.Published != "" {
			entry = p.Published + ":" + entry
		}
		if p.HostIP != "" {
			entry = p.HostIP + ":" + entry
		}
		undeclared = append(undeclared, entry)
	}
	if len(undeclared) > 0 {
		notices = append(notices, Notice{Code: "COMPOSE_PORTS_UNDECLARED", Service: s.Name, Key: "ports",
			Message: fmt.Sprintf("service %s publishes %s; the built package does not publish them. Declare each port the LAN needs under compose.services.%s.lan_ports, or remove it from the Compose file", s.Name, strings.Join(undeclared, ", "), s.Name)})
	}
	if s.ContainerName != "" {
		notices = append(notices, Notice{Code: "COMPOSE_KEY_REPLACED", Service: s.Name, Key: "container_name",
			Message: fmt.Sprintf("service %s container_name %q is not shipped; Container Manager names the container from the package project", s.Name, s.ContainerName)})
	}
	if s.User != "" && s.User != PackageUser {
		as := "the package account"
		if rootContainer {
			as = "container root (run_as: container-root)"
		}
		notices = append(notices, Notice{Code: "COMPOSE_KEY_REPLACED", Service: s.Name, Key: "user",
			Message: fmt.Sprintf("service %s user %q is replaced; it runs as %s", s.Name, s.User, as)})
	}
	if len(s.DNS) > 0 && isolated {
		notices = append(notices, Notice{Code: "COMPOSE_KEY_REPLACED", Service: s.Name, Key: "dns",
			Message: fmt.Sprintf("service %s dns is replaced because its egress is isolated", s.Name)})
	}
	return notices
}

// addLANPorts writes each service's LAN publications and port environment
// into the worker document. The values stay ${SYNOPKGLAND_PORT_<KEY>}
// placeholders: the installer writes the chosen port into the project .env,
// and the worker interpolates it, so container and published ports change together.
func addLANPorts(raw []byte, lan map[string][]LANPortInventory) ([]byte, error) {
	if len(lan) == 0 {
		return raw, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	child := func(m *yaml.Node, key string, kind yaml.Kind) (*yaml.Node, error) {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				if m.Content[i+1].Kind != kind {
					return nil, problem("COMPOSE_LAN_PORT_INVALID", "unexpected %s in the planned document", key)
				}
				return m.Content[i+1], nil
			}
		}
		n := &yaml.Node{Kind: kind}
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, n)
		return n, nil
	}
	quoted := func(v string) *yaml.Node {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: v}
	}
	services, err := child(doc.Content[0], "services", yaml.MappingNode)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(lan)) {
		s, err := child(services, name, yaml.MappingNode)
		if err != nil {
			return nil, err
		}
		ports, err := child(s, "ports", yaml.SequenceNode)
		if err != nil {
			return nil, err
		}
		env, err := child(s, "environment", yaml.MappingNode)
		if err != nil {
			return nil, err
		}
		if len(ports.Content) > 0 {
			return nil, problem("COMPOSE_LAN_PORT_INVALID", "service %s already publishes ports in the planned document", name)
		}
		for _, l := range lan[name] {
			for i := 0; i+1 < len(env.Content); i += 2 {
				if env.Content[i].Value == l.Env {
					return nil, problem("COMPOSE_ENV_INVALID", "service %s environment %s is reserved for its LAN port", name, l.Env)
				}
			}
			ports.Content = append(ports.Content, quoted(l.publish()))
			env.Content = append(env.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: l.Env}, quoted("${"+l.Env+"}"))
		}
	}
	return yaml.Marshal(&doc)
}

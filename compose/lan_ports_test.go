package compose

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/synopackageland/syno-pkg-land-sdk/installsettings"
	"go.yaml.in/yaml/v4"
)

const voiceProbe = `services:
  web:
    image: busybox:1.37.0
    command: [httpd, -f, -p, '8080']
    ports: ['8080:8080']
  livekit:
    image: livekit/livekit-server:v1.14.0
    container_name: livekit
    ports: ["7882:7882/udp", "7881:7881", "127.0.0.1:6789:6789"]
`

func lanRequest(t *testing.T) Request {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "compose.yaml"), []byte(voiceProbe), 0600); err != nil {
		t.Fatal(err)
	}
	return Request{Root: root, Package: "VoiceProbe", Files: []string{"compose.yaml"}, Network: Network{Egress: "isolated"},
		Web: &Web{Service: "web", Port: 8080},
		Services: map[string]ServicePolicy{"livekit": {Egress: "internet", LANPorts: map[string]LANPort{
			"rtc_udp": {Port: 7882, Protocol: "udp", Reason: "Browsers on the LAN send call audio to LiveKit"},
			"rtc_tcp": {Port: 7881, Protocol: "tcp", Reason: "WebRTC over TCP when UDP is blocked"},
		}}},
		InstallPorts: map[string]installsettings.Port{
			"gateway_http": {Default: 28000, Protocol: "tcp"},
			"rtc_udp":      {Default: 7882, Protocol: "udp", Conflict: installsettings.ConflictWarn, Container: "voiceprobe-livekit"},
			"rtc_tcp":      {Default: 7881, Protocol: "tcp", Conflict: installsettings.ConflictWarn, Container: "voiceprobe-livekit"},
		}}
}

func TestLANPortsPublishTheChosenPortAndLock(t *testing.T) {
	p, err := Build(context.Background(), lanRequest(t))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]struct {
			Ports       []string          `yaml:"ports"`
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(p.YAML), &doc); err != nil {
		t.Fatal(err)
	}
	live := doc.Services["livekit"]
	if !reflect.DeepEqual(live.Ports, []string{"${SYNOPKGLAND_PORT_RTC_TCP}:${SYNOPKGLAND_PORT_RTC_TCP}/tcp", "${SYNOPKGLAND_PORT_RTC_UDP}:${SYNOPKGLAND_PORT_RTC_UDP}/udp"}) {
		t.Fatalf("ports: %q", live.Ports)
	}
	if live.Environment["SYNOPKGLAND_PORT_RTC_UDP"] != "${SYNOPKGLAND_PORT_RTC_UDP}" || live.Environment["SYNOPKGLAND_PORT_RTC_TCP"] != "${SYNOPKGLAND_PORT_RTC_TCP}" {
		t.Fatalf("environment: %v", live.Environment)
	}
	if len(doc.Services["web"].Ports) != 0 || !strings.Contains(p.Override, "ports: !override") {
		t.Fatalf("web must stay unpublished: %q", doc.Services["web"].Ports)
	}
	lock, err := p.LockJSON()
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Services []Inventory `json:"services"`
	}
	if err := json.Unmarshal(lock, &decoded); err != nil {
		t.Fatal(err)
	}
	var got []LANPortInventory
	for _, s := range decoded.Services {
		got = append(got, s.LANPorts...)
	}
	want := []LANPortInventory{
		{Key: "rtc_tcp", Port: 7881, Protocol: "tcp", Env: "SYNOPKGLAND_PORT_RTC_TCP", Reason: "WebRTC over TCP when UDP is blocked"},
		{Key: "rtc_udp", Port: 7882, Protocol: "udp", Env: "SYNOPKGLAND_PORT_RTC_UDP", Reason: "Browsers on the LAN send call audio to LiveKit"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lock: %+v", got)
	}
	// The covered ports and the Web ingress port are not reported; the rest is.
	var codes []string
	for _, n := range p.Notices {
		codes = append(codes, n.Code+" "+n.Service+" "+n.Key)
		if n.Key == "ports" && (!strings.Contains(n.Message, "127.0.0.1:6789:6789/tcp") || strings.Contains(n.Message, "7882") || strings.Contains(n.Message, "8080")) {
			t.Fatalf("ports notice: %s", n.Message)
		}
	}
	if !reflect.DeepEqual(codes, []string{"COMPOSE_PORTS_UNDECLARED livekit ports", "COMPOSE_KEY_REPLACED livekit container_name"}) {
		t.Fatalf("notices: %q", codes)
	}
}

func TestLANPortFixedTargetKeepsTheContainerPort(t *testing.T) {
	r := lanRequest(t)
	l := r.Services["livekit"]
	l.LANPorts = map[string]LANPort{"rtc_udp": {Port: 7882, Protocol: "udp", Target: 7882, Reason: "media"}}
	r.Services["livekit"] = l
	delete(r.InstallPorts, "rtc_tcp")
	p, err := Build(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.YAML, `"${SYNOPKGLAND_PORT_RTC_UDP}:7882/udp"`) {
		t.Fatalf("fixed target: %s", p.YAML)
	}
}

func TestUndeclaredPortsAreReportedWithoutLANPorts(t *testing.T) {
	r := lanRequest(t)
	r.Services = map[string]ServicePolicy{}
	r.InstallPorts = nil
	p, err := Build(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.YAML, "ports:") {
		t.Fatalf("undeclared ports shipped: %s", p.YAML)
	}
	if len(p.Notices) == 0 || p.Notices[0].Code != "COMPOSE_PORTS_UNDECLARED" || !strings.Contains(p.Notices[0].Message, "7882:7882/udp, 7881:7881/tcp") {
		t.Fatalf("notices: %+v", p.Notices)
	}
}

func TestLANPortsRejectInvalidDeclarations(t *testing.T) {
	for name, change := range map[string]func(*Request){
		"isolated egress": func(r *Request) { l := r.Services["livekit"]; l.Egress = "isolated"; r.Services["livekit"] = l },
		"unregistered":    func(r *Request) { delete(r.InstallPorts, "rtc_udp") },
		"other default": func(r *Request) {
			r.InstallPorts["rtc_udp"] = installsettings.Port{Default: 7883, Protocol: "udp", Conflict: "warn", Container: "voiceprobe-livekit"}
		},
		"refusing policy": func(r *Request) {
			r.InstallPorts["rtc_udp"] = installsettings.Port{Default: 7882, Protocol: "udp", Container: "voiceprobe-livekit"}
		},
		"registered by port-config": func(r *Request) {
			r.InstallPorts["rtc_udp"] = installsettings.Port{Default: 7882, Protocol: "udp", Conflict: "warn"}
		},
		"gateway key": func(r *Request) {
			l := r.Services["livekit"]
			l.LANPorts = map[string]LANPort{"gateway_http": {Port: 7882, Protocol: "udp", Reason: "x"}}
			r.Services["livekit"] = l
		},
		"no reason": func(r *Request) {
			l := r.Services["livekit"]
			l.LANPorts["rtc_udp"] = LANPort{Port: 7882, Protocol: "udp", Reason: " "}
			r.Services["livekit"] = l
		},
		"reserved port": func(r *Request) {
			l := r.Services["livekit"]
			l.LANPorts["rtc_udp"] = LANPort{Port: 5353, Protocol: "udp", Reason: "x"}
			r.Services["livekit"] = l
		},
		"bad protocol": func(r *Request) {
			l := r.Services["livekit"]
			l.LANPorts["rtc_udp"] = LANPort{Port: 7882, Protocol: "sctp", Reason: "x"}
			r.Services["livekit"] = l
		},
		"duplicate default": func(r *Request) {
			r.InstallPorts["gateway_http"] = installsettings.Port{Default: 7881, Protocol: "tcp"}
		},
	} {
		r := lanRequest(t)
		change(&r)
		if _, err := Build(context.Background(), r); err == nil || !strings.Contains(err.Error(), "COMPOSE_LAN_PORT_INVALID") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

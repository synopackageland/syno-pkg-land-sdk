package installsettings

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnContainerProfileIsNotAConflict(t *testing.T) {
	answer := func(service string) string {
		return serviceToolFixture(t, "echo 'IsConflict: true Port: 7881 Protocol: tcp ServiceName: "+service+"'")
	}
	own := Port{Default: 7881, Protocol: "tcp", Conflict: ConflictWarn, Container: "voiceprobe-echo"}
	if err := checkPort(context.Background(), answer("voiceprobe-echo-1_tcp"), "VoiceProbe", "rtc_tcp", own, 7881); err != nil {
		t.Fatal(err)
	}
	for _, service := range []string{"other-echo-1_tcp", "voiceprobe-echo-x_tcp", "voiceprobe-echo-_tcp", "voiceprobe-echo-1", "voiceprobe-echo-1_udp", "voiceprobe-echoes-1_tcp", "synopkgland.Other.rtc-tcp"} {
		if err := checkPort(context.Background(), answer(service), "VoiceProbe", "rtc_tcp", own, 7881); !errors.Is(err, ErrPort) {
			t.Fatalf("%s: %v", service, err)
		}
	}
	if err := checkPort(context.Background(), answer("voiceprobe-echo-1_tcp"), "VoiceProbe", "rtc_tcp", Port{Default: 7881, Protocol: "tcp"}, 7881); !errors.Is(err, ErrPort) {
		t.Fatalf("a port-config port has no container profile: %v", err)
	}
}

func TestContainerPortsStayOutOfTheServiceFile(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "install"), 0700)
	os.WriteFile(filepath.Join(dir, "install/VoiceProbe.sc"), nil, 0644)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	cfg := PortConfig{Schema: 1, Package: "VoiceProbe", Ports: map[string]Port{
		"gateway_http": {Default: 28000, Protocol: "tcp"},
		"rtc_udp":      {Default: 7882, Protocol: "udp", Conflict: ConflictWarn, Container: "voiceprobe-echo"},
	}}
	if err := materializePorts(root, cfg, "VoiceProbe", []string{"gateway_http", "rtc_udp"}, map[string]int{"gateway_http": 28000, "rtc_udp": 17882}); err != nil {
		t.Fatal(err)
	}
	sc, _ := os.ReadFile(filepath.Join(dir, "install/VoiceProbe.sc"))
	if !strings.Contains(string(sc), "gateway-http") || strings.Contains(string(sc), "rtc") || strings.Contains(string(sc), "17882") {
		t.Fatalf("service file: %s", sc)
	}
	env, _ := os.ReadFile(filepath.Join(dir, "install/ports.env"))
	if !strings.Contains(string(env), "SYNOPKGLAND_PORT_RTC_UDP=17882") {
		t.Fatalf("environment: %s", env)
	}
}

func TestAPortAnotherServiceRegisteredIsNamed(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "SynologyMeet.sc"), []byte("[other]\ntitle=\"Other\"\n\n[chamber]\ntitle=\"Synology Meet Server\"\ndst.ports=\"27000:30000/udp,tcp\"\n"), 0644)
	if got := serviceTitle([]string{filepath.Join(dir, "missing"), dir}, "chamber"); got != "Synology Meet Server" {
		t.Fatal(got)
	}
	if got := serviceTitle([]string{dir}, "unknown"); got != "" {
		t.Fatal(got)
	}
	tool := serviceToolFixture(t, "echo 'IsConflict: true Port: 27882 Protocol: udp ServiceName: chamber'")
	lan := Port{Default: 17882, Protocol: "udp", Container: "voiceprobe-echo"}
	err := checkPort(context.Background(), tool, "VoiceProbe", "rtc_udp", lan, 27882)
	var conflict *PortConflictError
	if !errors.As(err, &conflict) || !errors.Is(err, ErrPort) || conflict.Service != "chamber" || conflict.Port != 27882 || conflict.Key != "rtc_udp" {
		t.Fatalf("%#v", err)
	}
	if !strings.Contains(err.Error(), `port 27882/udp (rtc_udp) is registered by the DSM service "chamber"`) {
		t.Fatal(err)
	}
	conflict.Title = "Synology Meet Server"
	if !strings.Contains(conflict.Error(), `"Synology Meet Server" (chamber)`) {
		t.Fatal(conflict.Error())
	}
}

// lanPortFixture declares one LAN port with the policy CLIs write since
// compose.LANPortConflictPolicy 2: no conflict policy, so a conflict refuses.
func lanPortFixture(t *testing.T) (string, string) {
	t.Helper()
	root, state := portFixture(t)
	cfg := PortConfig{Schema: 1, Package: "ExampleApp", Ports: map[string]Port{
		"rtc_udp": {Default: 17882, Protocol: "udp", Container: "exampleapp-media"},
	}, Files: map[string]string{}}
	raw, _ := json.Marshal(cfg)
	os.WriteFile(filepath.Join(root, "install/ports.json"), raw, 0600)
	return root, state
}

func registeredBy(ports ...int) portCheck {
	return func(_ context.Context, _, key string, p Port, n int) error {
		for _, port := range ports {
			if n == port {
				return &PortConflictError{Port: n, Protocol: p.Protocol, Key: key, Service: "chamber", Title: "Synology Meet Server"}
			}
		}
		return nil
	}
}

func TestLANPortAnotherServiceRegisteredIsRefusedWithItsName(t *testing.T) {
	root, state := lanPortFixture(t)
	t.Setenv("SYNOPKG_PKG_STATUS", "INSTALL")
	t.Setenv("pkgwizard_port_rtc_udp", "27882")
	err := preparePorts(root, "ExampleApp", state, registeredBy(27882))
	if !errors.Is(err, ErrPort) || !strings.Contains(err.Error(), `"Synology Meet Server" (chamber)`) || !strings.Contains(err.Error(), "1202") || !strings.Contains(err.Error(), "Choose another port for rtc_udp in the install wizard") {
		t.Fatal(err)
	}
	if _, e := os.Stat(filepath.Join(root, "install/ports.env")); !os.IsNotExist(e) {
		t.Fatal("a refused port must not be materialized")
	}
	// A free port installs.
	t.Setenv("pkgwizard_port_rtc_udp", "18882")
	if err := preparePorts(root, "ExampleApp", state, registeredBy(27882)); err != nil {
		t.Fatal(err)
	}
	// The earlier "warn" policy keeps the port, as before.
	root, state = lanPortFixture(t)
	cfg := PortConfig{Schema: 1, Package: "ExampleApp", Ports: map[string]Port{"rtc_udp": {Default: 17882, Protocol: "udp", Conflict: ConflictWarn, Container: "exampleapp-media"}}, Files: map[string]string{}}
	raw, _ := json.Marshal(cfg)
	os.WriteFile(filepath.Join(root, "install/ports.json"), raw, 0600)
	t.Setenv("pkgwizard_port_rtc_udp", "27882")
	if err := preparePortsWarn(root, "ExampleApp", state, registeredBy(27882), func(string) {}); err != nil {
		t.Fatal(err)
	}
}

func TestARetainedPortAnotherServiceTookStopsTheUpgradeAndGivesWayOnReinstall(t *testing.T) {
	root, state := lanPortFixture(t)
	t.Setenv("SYNOPKG_PKG_STATUS", "INSTALL")
	t.Setenv("pkgwizard_port_rtc_udp", "27882")
	if err := preparePorts(root, "ExampleApp", state, availablePort); err != nil {
		t.Fatal(err)
	}
	if err := RememberPorts(root, "ExampleApp", state); err != nil {
		t.Fatal(err)
	}
	// Another service registers the range; preupgrade's check names it, writes nothing,
	// and so does preinst.
	t.Setenv("SYNOPKG_PKG_STATUS", "UPGRADE")
	before, _ := os.ReadFile(filepath.Join(root, "install/ports.env"))
	if err := checkPorts(root, "ExampleApp", state, registeredBy(27882)); !errors.Is(err, ErrPort) || !strings.Contains(err.Error(), "Synology Meet Server") {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(root, "install/ports.env")); string(after) != string(before) {
		t.Fatal("check must not write")
	}
	if err := checkPorts(root, "ExampleApp", state, availablePort); err != nil {
		t.Fatal(err)
	}
	err := preparePorts(root, "ExampleApp", state, registeredBy(27882))
	if !errors.Is(err, ErrPort) || !strings.Contains(err.Error(), "kept from the installed version") || !strings.Contains(err.Error(), "uninstall ExampleApp in Package Center and keep its data") {
		t.Fatal(err)
	}
	// A reinstall over the kept data takes the wizard's choice instead.
	t.Setenv("SYNOPKG_PKG_STATUS", "INSTALL")
	t.Setenv("pkgwizard_port_rtc_udp", "18882")
	if err := preparePorts(root, "ExampleApp", state, registeredBy(27882)); err != nil {
		t.Fatal(err)
	}
	if values, _ := PortValues(root); values["rtc_udp"] != 18882 {
		t.Fatal(values)
	}
	// A retained port nobody else holds still wins over the wizard value.
	if err := RememberPorts(root, "ExampleApp", state); err != nil {
		t.Fatal(err)
	}
	t.Setenv("pkgwizard_port_rtc_udp", "19882")
	if err := preparePorts(root, "ExampleApp", state, registeredBy(27882)); err != nil {
		t.Fatal(err)
	}
	if values, _ := PortValues(root); values["rtc_udp"] != 18882 {
		t.Fatal(values)
	}
}

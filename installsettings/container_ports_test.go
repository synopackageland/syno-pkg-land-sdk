package installsettings

import (
	"context"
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

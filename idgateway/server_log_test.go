package idgateway

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
)

func serverLogFixture(t *testing.T) *SettingsCGI {
	h := settingsFixture(t)
	h.Config.ServerLog = &ServerLogConfig{Dir: t.TempDir(), Categories: []ServerLogCategory{{ID: "ai"}, {ID: "calls", Label: map[string]string{"en": "Calls", "de": "Anrufe"}, Description: map[string]string{"en": "Each call with its length"}}}}
	return h
}

func logDetailPost(h *SettingsCGI, action string, categories ...string) (int, string) {
	w := settingsPost(h, url.Values{"SynoToken": {"tok"}, "action": {action}, "format": {"json"}, "categories": categories}, "https://nas.example:5001", "id=s1", "en")
	return w.Code, w.Body.String()
}

func TestServerLogSwitchNeedsAnAdministrator(t *testing.T) {
	h := serverLogFixture(t)
	h.Membership = &independentRole{admin: false}
	if code, _ := logDetailPost(h, "log.detail.set", "ai"); code != 403 {
		t.Fatalf("non administrator: %d", code)
	}
	if _, err := os.Stat(filepath.Join(h.Config.ServerLog.Dir, "detail.json")); !os.IsNotExist(err) {
		t.Fatal("a non administrator changed the state")
	}
}

func TestServerLogSwitchWritesTheStateAndTheAuditLine(t *testing.T) {
	h := serverLogFixture(t)
	code, body := logDetailPost(h, "log.detail.set", "calls")
	var status serverlog.Status
	if code != 200 || json.Unmarshal([]byte(body), &status) != nil {
		t.Fatalf("set: %d %s", code, body)
	}
	if !status.Categories[1].On || status.Categories[0].On || status.Categories[1].Label["de"] != "Anrufe" || status.RemainingSeconds < 1790 {
		t.Fatalf("status: %+v", status)
	}
	raw, err := os.ReadFile(filepath.Join(h.Config.ServerLog.Dir, "detail.json"))
	if err != nil || !strings.Contains(string(raw), `"on":["calls"]`) {
		t.Fatalf("state: %s %v", raw, err)
	}
	audit, err := os.ReadFile(filepath.Join(h.Config.StateDir, serverLogAuditFile))
	if err != nil || !strings.Contains(string(audit), " INFO detail event=on cats=calls until=") || !strings.Contains(string(audit), "reason=admin by=operator\n") {
		t.Fatalf("audit: %q %v", audit, err)
	}
	if st, _ := os.Stat(filepath.Join(h.Config.StateDir, serverLogAuditFile)); st.Mode().Perm() != 0o600 {
		t.Fatal("audit log is not private")
	}

	// The page shows the checkboxes; another process follows the file.
	w := settingsPost(h, url.Values{"SynoToken": {"tok"}}, "https://nas.example:5001", "id=s1", "de")
	if page := w.Body.String(); !strings.Contains(page, `aria-describedby="log-calls" name="categories" value="calls" checked> Anrufe</label><br><small id="log-calls">Each call with its length</small>`) ||
		!strings.Contains(page, `value="ai"> KI</label><br><small id="log-ai">Modellaufrufe: Modell, Tokens und Dauer, ohne Prompts oder Antworten</small>`) || !strings.Contains(page, "Noch 30 Min. an") {
		t.Fatalf("page: %s", page)
	}
	if status.Categories[1].Description["en"] != "Each call with its length" || status.Categories[0].Description != nil {
		t.Fatalf("descriptions: %+v", status.Categories)
	}
	if code, body := logDetailPost(h, "log.detail.set", "other"); code != 400 {
		t.Fatalf("unknown category: %d %s", code, body)
	}
	if code, _ := logDetailPost(h, "log.detail.set"); code != 200 {
		t.Fatal("switch off")
	}
	audit, _ = os.ReadFile(filepath.Join(h.Config.StateDir, serverLogAuditFile))
	if !strings.Contains(string(audit), " INFO detail event=off reason=admin by=operator\n") {
		t.Fatalf("audit off: %q", audit)
	}
}

func TestServerLogSwitchIsRefusedWithoutAudit(t *testing.T) {
	h := serverLogFixture(t)
	if code, _ := logDetailPost(h, "log.detail.status"); code != 200 {
		t.Fatal("status")
	}
	if err := os.MkdirAll(filepath.Join(h.Config.StateDir, serverLogAuditFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if code, body := logDetailPost(h, "log.detail.set", "ai"); code != 503 || !strings.Contains(body, "audit") {
		t.Fatalf("unaudited change: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(h.Config.ServerLog.Dir, "detail.json")); !os.IsNotExist(err) {
		t.Fatal("the unaudited change was applied")
	}
}

func TestServerLogConfigIsValidated(t *testing.T) {
	dir := "/var/packages/Fixture/target/compose/serverlog"
	for _, tc := range []struct {
		name string
		cfg  ServerLogConfig
		ok   bool
	}{
		{"standard", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "ai"}}}, true},
		{"own with label", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "calls", Label: map[string]string{"en": "Calls"}}}}, true},
		{"other dir", ServerLogConfig{Dir: "/tmp/serverlog", Categories: []ServerLogCategory{{ID: "ai"}}}, false},
		{"no en label", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "calls", Label: map[string]string{"de": "Anrufe"}}}}, false},
		{"bad id", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "Calls"}}}, false},
		{"repeated", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "ai"}, {ID: "ai"}}}, false},
		{"unknown locale", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "ai", Label: map[string]string{"xx": "x"}}}}, false},
		{"description", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "ai", Description: map[string]string{"en": "Model calls", "de": "Modellaufrufe"}}}}, true},
		{"long description", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "ai", Description: map[string]string{"en": strings.Repeat("x", 161)}}}}, false},
		{"description locale", ServerLogConfig{Dir: dir, Categories: []ServerLogCategory{{ID: "ai", Description: map[string]string{"xx": "x"}}}}, false},
		{"none", ServerLogConfig{Dir: dir}, false},
	} {
		if err := tc.cfg.validate("Fixture"); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestServerLogAutomaticSwitchOffIsAudited(t *testing.T) {
	h := serverLogFixture(t)
	if code, _ := logDetailPost(h, "log.detail.set", "ai"); code != 200 {
		t.Fatal("set")
	}
	// The 30 minutes have passed when the gateway daemon looks next.
	path := filepath.Join(h.Config.ServerLog.Dir, "detail.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	state["until"] = "2020-01-01T00:00:00Z"
	raw, _ = json.Marshal(state)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	h.Config.switchServerLogOff()
	audit, _ := os.ReadFile(filepath.Join(h.Config.StateDir, serverLogAuditFile))
	lines := strings.Split(strings.TrimSpace(string(audit)), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "reason=admin by=operator") || !strings.HasSuffix(lines[1], " INFO detail event=off reason=expired") {
		t.Fatalf("audit: %q", lines)
	}
}

//go:build unix

package bridge

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
)

// A Node and a Python App process behind the runtime: an unexpected error is
// one kept line with the number the browser gets, a failure the App logged
// itself is its one line, and a category an administrator switches on makes
// the App's detail line appear.
func TestServerLogOfNativeApps(t *testing.T) {
	serverlog.SetOutput(nil)
	const methods = `"methods":["log.crash","log.logged","log.detail"],"server_log":{"categories":[{"id":"db"}]}`
	policy := `{"schema":1,"default":"administrators","methods":{"log.crash":"authenticated","log.logged":"authenticated","log.detail":"authenticated"}}`
	for _, lang := range []struct {
		name   string
		config func(t *testing.T) (string, map[string]string, Config)
	}{
		{"python", func(t *testing.T) (string, map[string]string, Config) {
			return `{"schema":1,"runtime":"python","entry":"app.py","mode":"exec",` + methods + `,"env":{"PYTHONPATH":"` + filepath.Join(root(t), "python") + `"}}`,
				map[string]string{"app.py": filepath.Join(root(t), "bridge/testdata/serverlog_app.py")},
				Config{Python: interpreter(t, "python3")}
		}},
		{"node", func(t *testing.T) (string, map[string]string, Config) {
			packages := t.TempDir()
			bin := filepath.Join(packages, "Node.js_v22/target/usr/local/bin")
			os.MkdirAll(bin, 0o700)
			os.Symlink(interpreter(t, "node"), filepath.Join(bin, "node"))
			return `{"schema":1,"runtime":"node","entry":"app.mjs","mode":"exec",` + methods + `,"node":{"package":"Node.js_v22"}}`,
				map[string]string{"app.mjs": filepath.Join(root(t), "bridge/testdata/serverlog_app.mjs")},
				Config{PackagesDir: packages}
		}},
	} {
		t.Run(lang.name, func(t *testing.T) {
			manifest, links, cfg := lang.config(t)
			cfg.AppDir, cfg.DataDir = appDir(t, manifest, policy, links), t.TempDir()
			user := runtimeFor(t, cfg)
			cfg.Auth = userAuth{api.Identity{User: "admin", Admin: true}}
			admin := runtimeFor(t, cfg)
			logFile := filepath.Join(cfg.DataDir, "serverlog", "server.log")
			linesWith := func(ref string) []string {
				raw, _ := os.ReadFile(logFile)
				var out []string
				for _, l := range strings.Split(string(raw), "\n") {
					if strings.Contains(l, "ref="+ref) {
						out = append(out, l)
					}
				}
				return out
			}
			type reply struct {
				Success bool
				Data    struct {
					On  bool
					Ref string
				}
				Error struct{ Code, Ref string }
			}
			call := func(h http.Handler, body string) reply {
				t.Helper()
				raw := serve(t, h, body, nil)
				var r reply
				if err := json.Unmarshal([]byte(raw), &r); err != nil {
					t.Fatalf("%s: %v", raw, err)
				}
				return r
			}

			crash := call(user, `{"method":"log.crash"}`)
			if crash.Error.Code != "internal" || crash.Error.Ref == "" {
				t.Fatalf("crash %+v", crash)
			}
			if got := linesWith(crash.Error.Ref); len(got) != 1 || !strings.Contains(got[0], "ERROR request op=log.crash code=internal") {
				t.Fatalf("crash lines %q", got)
			}

			logged := call(user, `{"method":"log.logged"}`)
			if logged.Error.Code != "internal" || logged.Error.Ref == "" {
				t.Fatalf("logged %+v", logged)
			}
			if got := linesWith(logged.Error.Ref); len(got) != 1 || !strings.Contains(got[0], "op=log.logged code=internal") || !strings.Contains(got[0], "cause=db.locked") {
				t.Fatalf("logged lines %q", got)
			}

			if r := call(user, `{"method":"log.detail.set","params":{"categories":["db"]}}`); r.Success || r.Error.Code != "admin_required" {
				t.Fatalf("set by a user %+v", r)
			}
			if r := call(user, `{"method":"log.detail"}`); !r.Success || r.Data.On || len(linesWith(r.Data.Ref)) != 0 {
				t.Fatalf("detail while off %+v", r)
			}
			if r := call(admin, `{"method":"log.detail.set","params":{"categories":["db"]}}`); !r.Success {
				t.Fatalf("set by an administrator %+v", r)
			}
			if audit, _ := os.ReadFile(filepath.Join(cfg.DataDir, ServerLogAuditFile)); !strings.Contains(string(audit), "event=on cats=db") || !strings.Contains(string(audit), "by=admin") {
				t.Fatalf("audit %q", audit)
			}
			r := call(user, `{"method":"log.detail"}`)
			if got := linesWith(r.Data.Ref); !r.Data.On || len(got) != 1 || !strings.Contains(got[0], "DETAIL db.query ref="+r.Data.Ref+" rows=3") {
				t.Fatalf("detail %+v, lines %q", r, got)
			}
			if raw, _ := os.ReadFile(logFile); strings.Contains(string(raw), "secret") {
				t.Fatalf("error text in the log:\n%s", raw)
			}
		})
	}
}

package taskscript

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise the previous template's shell with temporary package/runtime paths
// only. Readers still accept it for one template generation.
func TestLegacyControlRefusalLogsPackageAndRemovesRejectedCopies(t *testing.T) {
	for _, reason := range []string{"executor", "policy", "missing executor", "missing policy", "missing INFO", "missing anchor", "duplicate anchor", "invalid anchor", "stop policy"} {
		t.Run(reason, func(t *testing.T) {
			root := t.TempDir()
			pkg, state := filepath.Join(root, "package"), filepath.Join(root, "state")
			source, runtimeDir := filepath.Join(pkg, "target/executor"), filepath.Join(state, "runtime")
			for _, dir := range []string{source, runtimeDir, filepath.Join(pkg, "var/executor")} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path, text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0700); err != nil {
					t.Fatal(err)
				}
			}
			binary := "#!/bin/sh\necho executed >> \"$CALLS\"\n"
			policy := "{}\n"
			anchor := fmt.Sprintf("synopkgland_executor_sha256=\"%x\"\n", sha256.Sum256([]byte(binary)))
			wantLog := "digest"
			for _, dir := range []string{source, runtimeDir} {
				write(filepath.Join(dir, "executor"), binary)
				write(filepath.Join(dir, "policy.json"), policy)
			}
			// Anchor rejection happens before copying; even stale temporary files
			// from an earlier refusal must be removed, without touching live data.
			for _, file := range []string{".executor", ".policy.json", "keep"} {
				write(filepath.Join(runtimeDir, file), "retained")
			}
			action := "start"
			switch reason {
			case "executor":
				write(filepath.Join(source, "executor"), binary+"# tampered\n")
			case "policy":
				write(filepath.Join(source, "policy.json"), "tampered")
			case "missing executor", "missing policy":
				file := "executor"
				if reason == "missing policy" {
					file = "policy.json"
				}
				if err := os.Remove(filepath.Join(source, file)); err != nil {
					t.Fatal(err)
				}
			case "missing INFO":
				wantLog = "anchor"
			case "missing anchor":
				anchor, wantLog = "", "anchor"
			case "duplicate anchor":
				anchor, wantLog = anchor+anchor, "anchor"
			case "invalid anchor":
				anchor, wantLog = "synopkgland_executor_sha256=\"invalid\"\n", "anchor"
			case "stop policy":
				action = "stop"
				write(filepath.Join(runtimeDir, "policy.json"), "tampered")
			}
			write(filepath.Join(pkg, "INFO"), anchor)
			if reason == "missing INFO" {
				if err := os.Remove(filepath.Join(pkg, "INFO")); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(pkg, "var/executor/control"), action)
			tasks, err := Legacy("TestApp", fmt.Sprintf("%x", sha256.Sum256([]byte(policy))))
			if err != nil {
				t.Fatal(err)
			}
			script := strings.NewReplacer(
				"/var/packages/$p", pkg,
				"/usr/local/etc/synopkgland/$p", state,
				"-uid 0", fmt.Sprintf("-uid %d", os.Getuid()),
			).Replace(tasks[1].Script)
			if runtime.GOOS == "darwin" {
				script = strings.ReplaceAll(script, "sha256sum -c -", "shasum -a 256 -c -")
			}
			script = strings.Replace(script, "export PATH=/usr/bin:/bin\n", "export PATH=/usr/bin:/bin\nlogger(){ printf '%s\\n' \"$*\" >> \"$LOG\"; }\n", 1)
			path := filepath.Join(root, "control.sh")
			write(path, script)
			command := exec.Command("sh", path)
			command.Env = append(os.Environ(), "LOG="+filepath.Join(root, "log"), "CALLS="+filepath.Join(root, "calls"))
			if out, err := command.CombinedOutput(); err == nil {
				t.Fatalf("tampered input ran successfully: %s", out)
			}
			log, err := os.ReadFile(filepath.Join(root, "log"))
			if err != nil || string(log) != "-t synopkgland TestApp: "+wantLog+"\n" {
				t.Errorf("package log = %q, error %v", log, err)
			}
			for _, file := range []string{".executor", ".policy.json"} {
				if _, err := os.Lstat(filepath.Join(runtimeDir, file)); !os.IsNotExist(err) {
					t.Errorf("rejected %s survived: %v", file, err)
				}
			}
			for file, want := range map[string]string{"executor": binary, "policy.json": policy, "keep": "retained"} {
				if reason == "stop policy" && file == "policy.json" {
					want = "tampered"
				}
				if got, err := os.ReadFile(filepath.Join(runtimeDir, file)); err != nil || string(got) != want {
					t.Errorf("live %s changed: %q, %v", file, got, err)
				}
			}
			if _, err := os.Stat(filepath.Join(root, "calls")); !os.IsNotExist(err) {
				t.Errorf("executor ran after rejection: %v", err)
			}
		})
	}
}

// pinFixture is a package and a protected runtime under temporary paths, with
// executors that log how they were called instead of running.
type pinFixture struct {
	root, pkg, source, runtime, calls, log string
}

func newPinFixture(t *testing.T) pinFixture {
	t.Helper()
	root := t.TempDir()
	f := pinFixture{root: root, pkg: filepath.Join(root, "package"), runtime: filepath.Join(root, "state", "runtime"), calls: filepath.Join(root, "calls"), log: filepath.Join(root, "log")}
	f.source = filepath.Join(f.pkg, "target", "executor")
	for _, dir := range []string{f.source, f.runtime, filepath.Join(f.pkg, "var", "executor")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func executorScript(name string) string {
	return "#!/bin/sh\necho " + name + " \"$@\" >> \"$CALLS\"\n"
}

func (f pinFixture) write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0700); err != nil {
		t.Fatal(err)
	}
}

func digest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// run renders the current template for the pins and runs the task's script
// with the fixture's paths. It answers the calls the executors logged.
func (f pinFixture) run(t *testing.T, kind, action, pd, ed string) (string, error) {
	t.Helper()
	tasks, err := Generate("TestApp", pd, ed)
	if err != nil {
		t.Fatal(err)
	}
	task := tasks[0]
	if kind == "control" {
		task = tasks[1]
	}
	f.write(t, filepath.Join(f.pkg, "var", "executor", "control"), action)
	script := strings.NewReplacer(
		"/var/packages/$p", f.pkg,
		"/usr/local/etc/synopkgland/$p", filepath.Dir(f.runtime),
		"-uid 0", fmt.Sprintf("-uid %d", os.Getuid()),
	).Replace(task.Script)
	if runtime.GOOS == "darwin" {
		script = strings.ReplaceAll(script, "sha256sum -c -", "shasum -a 256 -c -")
	}
	script = strings.Replace(script, "export PATH=/usr/bin:/bin\n", "export PATH=/usr/bin:/bin\nlogger(){ printf '%s\\n' \"$*\" >> \"$LOG\"; }\n", 1)
	path := filepath.Join(f.root, kind+".sh")
	f.write(t, path, script)
	os.Remove(f.calls)
	command := exec.Command("sh", path)
	command.Env = append(os.Environ(), "LOG="+f.log, "CALLS="+f.calls)
	_, err = command.CombinedOutput()
	calls, _ := os.ReadFile(f.calls)
	return string(calls), err
}

// The current template pins the executor beside the policy: root runs only the
// pinned executor, whatever the package's INFO or files name.
func TestTasksRunOnlyThePinnedExecutor(t *testing.T) {
	approved, foreign, policy := executorScript("approved"), executorScript("foreign"), "{}\n"
	pd, ed := digest(policy), digest(approved)
	setup := func(t *testing.T, packaged string) pinFixture {
		f := newPinFixture(t)
		f.write(t, filepath.Join(f.runtime, "executor"), approved)
		f.write(t, filepath.Join(f.runtime, "policy.json"), policy)
		f.write(t, filepath.Join(f.source, "executor"), packaged)
		f.write(t, filepath.Join(f.source, "policy.json"), policy)
		// The INFO line no longer grants anything.
		f.write(t, filepath.Join(f.pkg, "INFO"), "synopkgland_executor_sha256=\""+digest(packaged)+"\"\n")
		return f
	}
	t.Run("boot keeps the approved runtime when the package brings another executor", func(t *testing.T) {
		f := setup(t, foreign)
		calls, err := f.run(t, "boot", "start", pd, ed)
		if err != nil || calls != "approved control start --package TestApp\n" {
			t.Fatalf("calls %q, error %v", calls, err)
		}
		if b, _ := os.ReadFile(filepath.Join(f.runtime, "executor")); string(b) != approved {
			t.Fatal("boot replaced the approved executor")
		}
	})
	t.Run("boot installs the package's copies when they are the approved ones", func(t *testing.T) {
		f := setup(t, foreign)
		f.write(t, filepath.Join(f.runtime, "executor.approved"), approved)
		calls, err := f.run(t, "boot", "start", pd, digest(foreign))
		if err != nil || calls != "foreign install-root --package TestApp\nforeign control start --package TestApp\n" {
			t.Fatalf("calls %q, error %v", calls, err)
		}
		if _, err := os.Lstat(filepath.Join(f.runtime, "executor.approved")); !os.IsNotExist(err) {
			t.Fatal("the previous approval's record survived")
		}
	})
	t.Run("boot refuses when neither the package nor the runtime has the pins", func(t *testing.T) {
		f := setup(t, foreign)
		f.write(t, filepath.Join(f.runtime, "executor"), foreign)
		calls, err := f.run(t, "boot", "start", pd, ed)
		if err == nil || calls != "" {
			t.Fatalf("calls %q, error %v", calls, err)
		}
		if b, _ := os.ReadFile(f.log); string(b) != "digest\n" {
			t.Fatalf("log %q", b)
		}
	})
	t.Run("boot purges with the verified runtime", func(t *testing.T) {
		f := setup(t, foreign)
		calls, err := f.run(t, "boot", "purge", pd, ed)
		if err != nil || calls != "approved control purge --package TestApp\n" {
			t.Fatalf("calls %q, error %v", calls, err)
		}
	})
	t.Run("control start with a foreign executor and the same policy keeps the approved one", func(t *testing.T) {
		f := setup(t, foreign)
		calls, err := f.run(t, "control", "start", pd, ed)
		if err != nil || calls != "approved control start --package TestApp\n" {
			t.Fatalf("calls %q, error %v", calls, err)
		}
		if b, _ := os.ReadFile(filepath.Join(f.runtime, "executor")); string(b) != approved {
			t.Fatal("control installed an executor other than the pinned one")
		}
		for _, staged := range []string{".executor", ".policy.json"} {
			if _, err := os.Lstat(filepath.Join(f.runtime, staged)); !os.IsNotExist(err) {
				t.Fatal("a rejected copy survived", staged)
			}
		}
	})
	t.Run("control start installs the newly approved executor", func(t *testing.T) {
		f := setup(t, foreign)
		f.write(t, filepath.Join(f.runtime, "executor.approved"), approved)
		f.write(t, filepath.Join(f.runtime, "withdrawn.json"), "{}")
		calls, err := f.run(t, "control", "start", pd, digest(foreign))
		if err != nil || calls != "foreign install-root --package TestApp\nforeign control start --package TestApp\n" {
			t.Fatalf("calls %q, error %v", calls, err)
		}
		if b, _ := os.ReadFile(filepath.Join(f.runtime, "executor")); string(b) != foreign {
			t.Fatal("the approved executor was not installed")
		}
		for _, record := range []string{"executor.approved", "withdrawn.json"} {
			if _, err := os.Lstat(filepath.Join(f.runtime, record)); !os.IsNotExist(err) {
				t.Fatal("the previous approval's record survived", record)
			}
		}
	})
	t.Run("control refuses when neither the package nor the runtime has the pins", func(t *testing.T) {
		f := setup(t, foreign)
		f.write(t, filepath.Join(f.runtime, "executor"), foreign)
		for _, action := range []string{"start", "stop", "purge"} {
			calls, err := f.run(t, "control", action, pd, ed)
			if err == nil || calls != "" {
				t.Fatalf("%s: calls %q, error %v", action, calls, err)
			}
		}
	})
	t.Run("control stop uses the verified runtime", func(t *testing.T) {
		f := setup(t, foreign)
		calls, err := f.run(t, "control", "stop", pd, ed)
		if err != nil || calls != "approved control stop --package TestApp\n" {
			t.Fatalf("calls %q, error %v", calls, err)
		}
	})
	t.Run("control purge without a runtime uses the verified package copy", func(t *testing.T) {
		f := setup(t, approved)
		os.Remove(filepath.Join(f.runtime, "executor"))
		os.Remove(filepath.Join(f.runtime, "policy.json"))
		calls, err := f.run(t, "control", "purge", pd, ed)
		if err != nil || calls != "approved control purge --package TestApp\n" {
			t.Fatalf("calls %q, error %v", calls, err)
		}
	})
}

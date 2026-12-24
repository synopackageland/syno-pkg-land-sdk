// Command plan is the SDK's build-time Compose tool. It communicates through
// bounded JSON stdin/stdout, never through a shell or Docker socket.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/runtimebudget"
	"io"
	"os"
	"path/filepath"

	"github.com/synopackageland/syno-pkg-land-sdk/compose"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/sharepreflight"
	"github.com/synopackageland/syno-pkg-land-sdk/sharedfolder"
	"syscall"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "diagnose" {
		if err := runDiagnosis(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "[COMPOSE_DIAGNOSIS_INVALID] Invalid diagnosis invocation")
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "preflight" || os.Args[1] == "share-check") {
		operation := preflight
		if os.Args[1] == "share-check" {
			operation = func() error {
				path, e := os.Executable()
				if e != nil {
					return e
				}
				return sharepreflight.Check(filepath.Dir(path), os.Getenv("SYNOPKG_PKGVAR"))
			}
		}
		if err := operation(); err != nil {
			message := err.Error()
			if errors.Is(err, sharedfolder.ErrPermissionPending) {
				message = "[shared_folder_permission] " + sharedfolder.Message(err, os.Getenv("SYNOPKG_DSM_LANGUAGE"))
			}
			fmt.Fprintln(os.Stderr, message)
			// DSM's installer displays this package-account hook log when available.
			if path := os.Getenv("SYNOPKG_TEMP_LOGFILE"); path != "" {
				if f, e := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0600); e == nil {
					fmt.Fprintln(f, message)
					f.Close()
				}
			}
			os.Exit(folderFailureExitCode(err))
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "replaced" {
		// postinst: name the services whose container this worker Up replaced.
		// One name per line; "*" when no earlier record exists.
		fs := flag.NewFlagSet("replaced", flag.ExitOnError)
		pkgvar := fs.String("pkgvar", os.Getenv("SYNOPKG_PKGVAR"), "DSM-owned package var")
		fs.Parse(os.Args[2:])
		executable, err := os.Executable()
		if err == nil {
			var names []string
			var known bool
			if names, known, err = compose.ReplacedServices(filepath.Dir(executable), *pkgvar); err == nil {
				if !known {
					names = []string{"*"}
				}
				for _, name := range names {
					fmt.Println(name)
				}
				return
			}
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(os.Args) > 1 && os.Args[1] == "sources" {
		fs := flag.NewFlagSet("sources", flag.ExitOnError)
		root := fs.String("root", "", "source directory")
		file := fs.String("file", "", "source file")
		env := fs.String("env", "", "optional interpolation env")
		fs.Parse(os.Args[2:])
		var envs []string
		if *env != "" {
			envs = []string{*env}
		}
		inputs, err := compose.SnapshotInputs(*root, []string{*file}, envs)
		if err != nil {
			json.NewEncoder(os.Stdout).Encode(map[string]string{"error": err.Error()})
			os.Exit(1)
		}
		json.NewEncoder(os.Stdout).Encode(inputs)
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "prepare" || os.Args[1] == "remember-ingress") {
		fs := flag.NewFlagSet("prepare", flag.ExitOnError)
		project := fs.String("project", "", "incoming Compose directory")
		pkg := fs.String("package", "", "package id")
		pkgvar := fs.String("pkgvar", "", "DSM-owned package var")
		fs.Parse(os.Args[2:])
		operation := compose.Prepare
		if os.Args[1] == "remember-ingress" {
			operation = compose.RememberIngress
		}
		if err := operation(*project, *pkg, *pkgvar); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(os.Stdin, os.Stdout); err != nil {
		json.NewEncoder(os.Stdout).Encode(map[string]string{"error": err.Error()})
		os.Exit(1)
	}
}

func run(in io.Reader, out io.Writer) error {
	var req compose.Request
	dec := json.NewDecoder(io.LimitReader(in, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return fmt.Errorf("[COMPOSE_REQUEST_INVALID] %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("[COMPOSE_REQUEST_INVALID] expected one JSON request")
	}
	ctx, cancel := context.WithTimeout(context.Background(), runtimebudget.Operation)
	defer cancel()
	p, err := compose.Build(ctx, req)
	if err != nil {
		return err
	}
	lock, err := p.LockJSON()
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		*compose.Plan
		Lock json.RawMessage `json:"lock"`
	}{p, lock})
}

// A recoverable folder status must not turn an install into a failed install.
func folderFailureExitCode(err error) int {
	var selection *sharedfolder.SelectionError
	if errors.Is(err, sharedfolder.ErrPermissionPending) || errors.As(err, &selection) {
		return 2
	}
	return 1
}

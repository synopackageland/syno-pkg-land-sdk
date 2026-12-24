package main

import (
	"encoding/json"
	"fmt"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/composeimages"
	"os"
	"path/filepath"
	"syscall"

	"github.com/synopackageland/syno-pkg-land-sdk/compose"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/containerpreflight"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/sharepreflight"
)

func preflight() error {
	return preflightWith(containerpreflight.Check, os.Executable)
}

func preflightWith(provider func() error, executablePath func() (string, error)) error {
	if err := provider(); err != nil {
		return err
	}
	executable, err := executablePath()
	if err != nil {
		return err
	}
	project := filepath.Dir(executable)
	incoming := os.Getenv("SYNOPKG_PKGINST_TEMP_DIR")
	// preinst: the docker-project worker loads shipped images after this hook.
	if incoming != "" && sameDirectory(project, filepath.Join(incoming, "compose")) {
		if err := compose.CheckArchiveSpace(project, compose.FreeBytes); err != nil {
			return err
		}
		// An upgrade leaves the installed version's shipped images; name each one.
		if pkg := incomingPackage(project); os.Getenv("SYNOPKG_PKG_STATUS") == "UPGRADE" && pkg != "" {
			record := filepath.Join(compose.PackageStateDirectory(pkg, os.Getenv("SYNOPKG_PKGVAR")), "daemon")
			for _, image := range compose.SupersededArchives(composeimages.ShippedImages(record, pkg), project) {
				message := compose.SupersededMessage(image)
				fmt.Fprintln(os.Stderr, message)
				// Package Center shows this file's text with the upgrade result.
				if path := os.Getenv("SYNOPKG_TEMP_LOGFILE"); path != "" {
					if f, e := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0600); e == nil {
						fmt.Fprintln(f, message)
						f.Close()
					}
				}
			}
		}
	}
	// Container Manager can remove profiles on STOP and recreate them in the
	// START worker. Waiting for those profiles here prevents that worker running.
	return preflightProject(project, incoming, os.Getenv("SYNOPKG_PKGVAR"))
}

func preflightProject(project, incoming, dataDir string) error {
	if err := preflightShares(project, incoming, dataDir); err != nil {
		return err
	}
	if incoming != "" && sameDirectory(project, filepath.Join(incoming, "compose")) {
		return nil
	}
	return compose.RefreshExternalOrigin(project, dataDir)
}

func preflightShares(project, incoming, dataDir string) error {
	// preinst runs the incoming tool before the account/config is installed.
	// Do not turn missing authorization into a failed install. The installed
	// tool checks again in prestart/start, including an INSTALL-marked start.
	if incoming != "" && sameDirectory(project, filepath.Join(incoming, "compose")) {
		return nil
	}
	return sharepreflight.Check(project, dataDir)
}

func sameDirectory(a, b string) bool {
	x, e := os.Stat(a)
	if e != nil {
		return false
	}
	y, e := os.Stat(b)
	return e == nil && os.SameFile(x, y)
}

// incomingPackage is the package the incoming lock belongs to.
func incomingPackage(project string) string {
	raw, err := os.ReadFile(filepath.Join(project, "compose.lock.json"))
	var lock struct {
		Package string `json:"package"`
	}
	if err != nil || len(raw) > 4<<20 || json.Unmarshal(raw, &lock) != nil {
		return ""
	}
	return lock.Package
}

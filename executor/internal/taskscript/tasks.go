// Package taskscript renders the canonical lifecycle scripts shared with the CLI.
package taskscript

import (
	_ "embed"
	"errors"
	"regexp"
	"strings"
)

//go:embed boot.sh
var boot string

//go:embed control.sh
var control string

//go:embed legacy/boot.sh
var legacyBoot string

//go:embed legacy/control.sh
var legacyControl string

type Task struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Header string `json:"header"`
	Script string `json:"script"`
}

var (
	packageRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{1,63}$`)
	digestRE  = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Generate renders the approval tasks, which pin the approved policy and
// executor digests.
func Generate(pkg, pd, ed string) ([]Task, error) {
	if !digestRE.MatchString(ed) {
		return nil, errors.New("task pins")
	}
	return render(pkg, pd, ed, boot, control)
}

// Legacy renders the previous template, which pins the policy digest only.
// Readers accept it for one template generation.
func Legacy(pkg, pd string) ([]Task, error) {
	return render(pkg, pd, "", legacyBoot, legacyControl)
}

func render(pkg, pd, ed, bootSource, controlSource string) ([]Task, error) {
	if !packageRE.MatchString(pkg) || !digestRE.MatchString(pd) {
		return nil, errors.New("task pins")
	}
	replace := strings.NewReplacer("@PACKAGE@", pkg, "@POLICY_DIGEST@", pd, "@EXECUTOR_DIGEST@", ed)
	tasks := []Task{}
	for i, source := range []string{bootSource, controlSource} {
		kind, limit := "boot", 1024
		if i == 1 {
			kind, limit = "control", 6000
		}
		script := replace.Replace(source)
		if len(script) > limit || strings.Contains(script, "%") {
			return nil, errors.New("task script")
		}
		tasks = append(tasks, Task{kind, pkg + " executor " + kind, "#!/bin/sh\n# synopkgland executor " + kind + "\n", script})
	}
	return tasks, nil
}

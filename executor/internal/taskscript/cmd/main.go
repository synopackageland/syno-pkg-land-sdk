// Canonical renderer used to check CLI/executor byte equivalence locally.
package main

import (
	"encoding/json"
	"github.com/synopackageland/syno-pkg-land-sdk/executor/internal/taskscript"
	"os"
)

func main() {
	var tasks []taskscript.Task
	var err error
	switch len(os.Args) {
	case 3:
		tasks, err = taskscript.Legacy(os.Args[1], os.Args[2])
	case 4:
		tasks, err = taskscript.Generate(os.Args[1], os.Args[2], os.Args[3])
	default:
		os.Exit(2)
	}
	if err != nil {
		os.Exit(1)
	}
	json.NewEncoder(os.Stdout).Encode(tasks)
}

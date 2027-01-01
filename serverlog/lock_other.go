//go:build !unix

package serverlog

import (
	"os"
	"time"
)

// lockDir is a no-op where the SDK runs only for development.
func lockDir(string) func() { return func() {} }

const noFollow = 0

func tryLock(*os.File, time.Duration) bool { return true }

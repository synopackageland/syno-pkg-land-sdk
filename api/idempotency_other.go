//go:build !unix

package api

import "os"

// Without Unix ownership the store refuses to run.
func ownedByProcess(os.FileInfo) bool { return false }

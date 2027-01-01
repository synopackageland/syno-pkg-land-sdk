//go:build !unix

package serverlog

// lockDir is a no-op where the SDK runs only for development.
func lockDir(string) func() { return func() {} }

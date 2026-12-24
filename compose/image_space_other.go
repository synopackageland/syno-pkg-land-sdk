//go:build !linux

package compose

import "errors"

// FreeBytes is only measured on the NAS; elsewhere nothing is established.
func FreeBytes(string) (uint64, error) { return 0, errors.New("free space is measured on Linux only") }

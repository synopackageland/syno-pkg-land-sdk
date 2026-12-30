//go:build !linux

package filewatch

import (
	"context"
	"errors"
)

// Watch needs Linux inotify; elsewhere only initial runs.
func Watch(_ context.Context, _ string, _ []string, _ func(), initial func()) error {
	if initial != nil {
		initial()
	}
	return errors.New("watching files needs Linux inotify")
}

package idgateway

import (
	"context"

	"github.com/synopackageland/syno-pkg-land-sdk/internal/filewatch"
)

// watchFile calls changed after the file name in dir is written, replaced by
// rename or removed, until ctx ends; see filewatch.Watch.
func watchFile(ctx context.Context, dir, name string, changed, initial func()) error {
	return filewatch.Watch(ctx, dir, []string{name}, changed, initial)
}

package serverlog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// MaxAuditFile is the size at which FileAudit's file moves to <path>.1 (one
// old file).
const MaxAuditFile = 256 << 10

// FileAudit is a ready audit hook for SetAudit, for an App without a
// database of its own: it appends one line per change to the private file
// path (0600, never through a link; its directory is made 0700): time, on
// or off, categories, until, reason and, for a person's change, by=<user>.
//
//	2027-01-01T09:00:00.000Z INFO detail event=on cats=db until=2027-01-01T09:30:00Z reason=admin by=admin
//	2027-01-01T09:30:01.000Z INFO detail event=off reason=expired
//
// The identity gateway of a container App and the bridge runtime use it.
func FileAudit(path string) func(context.Context, Audit) error {
	return func(_ context.Context, a Audit) error { return writeAudit(path, a) }
}

func writeAudit(path string, a Audit) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("audit log is not a regular file")
		}
		if st.Size() > MaxAuditFile {
			if err := os.Rename(path, path+".1"); err != nil {
				return err
			}
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|noFollow, 0o600)
	if err != nil {
		return err
	}
	line := a.At.UTC().Format("2006-01-02T15:04:05.000Z") + " INFO detail"
	if len(a.Categories) == 0 {
		line += " event=off"
	} else {
		line += " event=on cats=" + strings.Join(a.Categories, ",") + " until=" + a.Until.UTC().Format("2006-01-02T15:04:05Z")
	}
	line += " reason=" + a.Reason
	if a.User != "" {
		// An account name may hold a space or a backslash; an audit line keeps it, quoted.
		by := a.User
		if !Token(by) {
			by = strconv.Quote(by)
		}
		line += " by=" + by
	}
	_, err = f.WriteString(line + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

package directory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/dsm"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/filewatch"
)

// Config is the App's own setup.
type Config struct {
	// DataDir is the package's private data directory; the ledger and the
	// rate limit live in DataDir/directory.
	DataDir string
	// PackageID names the App for Access: SYNO.SDS.<PackageID>.Instance.
	PackageID string
	// EntryMode is the App's entry mode (dsm.EntryAdminOnly,
	// dsm.EntryAppPrivilege, or empty for every signed-in account).
	EntryMode string
}

// Service is the directory for one App. Its methods are safe for concurrent
// use, also across the App's processes.
type Service struct {
	cfg       Config
	dir       string
	passwd    string
	group     string
	synoinfo  string
	fileOwner uint32
	now       func() time.Time
	logf      func(format string, args ...any)

	// DSM boundaries; tests replace them.
	search       func(context.Context, dsm.DirectoryQuery) (dsm.DirectoryResult, error)
	lookupName   func(context.Context, dsm.PrincipalKind, dsm.AccountSource, string) (dsm.DirectoryEntry, bool, error)
	groupsByID   func(context.Context, []uint32) ([]dsm.DirectoryEntry, error)
	account      func(context.Context, string) (dsm.AccountInfo, error)
	appPrivilege func(context.Context, string, string, string) (bool, error)
}

// New returns the App's directory service.
func New(cfg Config) (*Service, error) {
	if !filepath.IsAbs(cfg.DataDir) {
		return nil, os.ErrInvalid
	}
	switch cfg.EntryMode {
	case "", dsm.EntryAdminOnly, dsm.EntryAppPrivilege:
	default:
		return nil, os.ErrInvalid
	}
	return &Service{
		cfg: cfg, dir: filepath.Join(cfg.DataDir, "directory"),
		passwd: "/etc/passwd", group: "/etc/group", synoinfo: "/etc/synoinfo.conf",
		now: time.Now, logf: log.Printf,
		search: dsm.SearchDirectory, lookupName: dsm.LookupDirectoryName, groupsByID: dsm.DirectoryGroups,
		account: dsm.LookupAccount, appPrivilege: dsm.AppPrivilege,
	}, nil
}

// fileStationApp is DSM's application id of File Station.
const fileStationApp = "SYNO.SDS.App.FileStation3.Instance"

// mayList is the one rule for who may search the directory or look up a
// name, DSM's own for its user list: an administrator may; anyone else only
// when the administrator shares the DSM user list with non-administrators
// (File Station > Settings) and DSM's Application Privileges let that person
// use File Station from addr. A setting that cannot be read, or reads
// anything but "yes", means not shared.
func (s *Service) mayList(ctx context.Context, c api.Caller, addr string) error {
	if !c.Authenticated() || c.User() == "" {
		return ErrNotShared
	}
	if c.Admin() {
		return nil
	}
	if !s.listShared() {
		return ErrNotShared
	}
	allowed, err := s.appPrivilege(ctx, c.User(), fileStationApp, addr)
	if err != nil {
		return ErrUnavailable
	}
	if !allowed {
		return ErrNotShared
	}
	return nil
}

// listShared reads File Station's "share the DSM user list" setting: the key
// enable_list_usergrp in DSM's settings file, "no" when absent. Only exactly
// one line enable_list_usergrp="yes" counts as shared.
func (s *Service) listShared() bool {
	f, err := os.Open(s.synoinfo)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || sys.Uid != s.fileOwner || !st.Mode().IsRegular() || st.Mode().Perm()&0o022 != 0 || st.Size() > 4<<20 {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4<<20))
	if err != nil {
		return false
	}
	values := []string{}
	for _, line := range strings.Split(string(raw), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.TrimSpace(key) == "enable_list_usergrp" {
			values = append(values, strings.TrimSpace(value))
		}
	}
	return len(values) == 1 && values[0] == `"yes"`
}

const rateFile = "rate.json"

type rateBucket struct {
	Start time.Time `json:"start"`
	Count int       `json:"count"`
}

// allow counts one search by caller and reports whether it is within
// SearchesPerMinute. Only a hash of the account name is stored.
func (s *Service) allow(caller string) error {
	sum := sha256.Sum256([]byte("directory\x00" + caller))
	key := hex.EncodeToString(sum[:])
	allowed := false
	err := s.transaction(rateFile, func(current []byte) ([]byte, error) {
		buckets := map[string]rateBucket{}
		if current != nil && json.Unmarshal(current, &buckets) != nil {
			buckets = map[string]rateBucket{}
		}
		now := s.now()
		for k, b := range buckets {
			if !now.Before(b.Start.Add(time.Minute)) || b.Start.After(now) {
				delete(buckets, k)
			}
		}
		b, ok := buckets[key]
		if !ok {
			b = rateBucket{Start: now}
		}
		if b.Count >= SearchesPerMinute {
			return nil, nil
		}
		b.Count++
		buckets[key] = b
		allowed = true
		return json.Marshal(buckets)
	})
	if err != nil {
		return ErrUnavailable
	}
	if !allowed {
		return ErrRateLimited
	}
	return nil
}

// Watch keeps the local ledger current while ctx lasts, for an App with a
// long-running process: it compares at start, then after every change of
// DSM's local passwd or group file, so even a short-lived account gets its
// own generation. Without Watch the comparison runs on each call.
func (s *Service) Watch(ctx context.Context) error {
	reconcile := func() {
		if _, err := s.local(); err != nil {
			s.logf("directory: local accounts could not be compared")
		}
	}
	return filewatch.Watch(ctx, filepath.Dir(s.passwd), []string{filepath.Base(s.passwd), filepath.Base(s.group)}, reconcile, reconcile)
}

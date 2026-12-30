package directory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	fileOwner uint32
	now       func() time.Time
	// confirmDelay spaces the re-read before a deletion is accepted;
	// afterRead and beforeConfirm are test hooks.
	confirmDelay  time.Duration
	afterRead     func()
	beforeConfirm func()
	logf          func(format string, args ...any)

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
		passwd: "/etc/passwd", group: "/etc/group",
		now: time.Now, logf: log.Printf, confirmDelay: deletionConfirmDelay,
		search: dsm.SearchDirectory, lookupName: dsm.LookupDirectoryName, groupsByID: dsm.DirectoryGroups,
		account: dsm.LookupAccount, appPrivilege: dsm.AppPrivilege,
	}, nil
}

// mayList is the one rule for who may search the directory or look up a
// name: every account that may use the App, checked fresh on each call. DSM
// must verify the account now, enabled and without an expiry (an LDAP account
// cannot be verified yet), and the App's entry mode must admit it: an
// administrator for admin-only, an administrator or an account DSM's
// Application Privileges allow from addr for app-privilege. This does not
// rely on the frontend, nor on the entry gate's short cache.
func (s *Service) mayList(ctx context.Context, c api.Caller, addr string) (rateKey string, err error) {
	rateKey = nameKey(c.User())
	if !c.Authenticated() || c.User() == "" {
		return rateKey, ErrNotAllowed
	}
	account, err := s.account(ctx, c.User())
	switch {
	case errors.Is(err, context.Canceled):
		return rateKey, err
	case errors.Is(err, dsm.ErrAccountNotFound):
		return rateKey, ErrNotAllowed
	case err != nil:
		return rateKey, ErrUnavailable
	case !account.Exists || account.Source == "":
		return rateKey, ErrNotAllowed
	}
	// From here the caller is a known account: count by who they are, so
	// another spelling or case of the same name shares one allowance.
	rateKey = identityKey(account)
	if account.Expired != "normal" {
		return rateKey, ErrNotAllowed
	}
	switch s.cfg.EntryMode {
	case dsm.EntryAdminOnly:
		if !account.Admin {
			return rateKey, ErrNotAllowed
		}
	case dsm.EntryAppPrivilege:
		if account.Admin {
			return rateKey, nil
		}
		allowed, err := s.appPrivilege(ctx, c.User(), s.appID(), addr)
		if err != nil {
			return rateKey, ErrUnavailable
		}
		if !allowed {
			return rateKey, ErrNotAllowed
		}
	}
	return rateKey, nil
}

// identityKey names a verified account by its source and DSM id, which every
// spelling DSM accepts for that account shares (for a domain account the id
// DSM maps from its SID).
func identityKey(a dsm.AccountInfo) string {
	return "id\x00" + string(a.Source) + "\x00" + strconv.FormatUint(uint64(a.UID), 10)
}

// nameKey names a caller DSM could not verify by the case-folded session
// name, so refused calls are limited too.
func nameKey(user string) string {
	return "name\x00" + strings.ToLower(user)
}

// appID is the App's DSM application id.
func (s *Service) appID() string { return "SYNO.SDS." + s.cfg.PackageID + ".Instance" }

const rateFile = "rate.json"

type rateBucket struct {
	Start time.Time `json:"start"`
	Count int       `json:"count"`
}

// allow counts one search by key (identityKey or nameKey) and reports
// whether it is within SearchesPerMinute. Only a hash of the key is stored.
func (s *Service) allow(who string) error {
	sum := sha256.Sum256([]byte("directory\x00" + who))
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

package dsm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/synopackageland/syno-pkg-land-sdk/internal/dsmverify"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/runtimebudget"
)

// PrincipalKind is a DSM account or group.
type PrincipalKind string

const (
	PrincipalUser  PrincipalKind = "user"
	PrincipalGroup PrincipalKind = "group"
)

const (
	// MaxDirectoryResults is the hard cap of one search, whatever Limit asks.
	MaxDirectoryResults = 25
	// MaxDirectoryQueryBytes bounds the search text.
	MaxDirectoryQueryBytes = 64

	maxDirectoryOutput = 256 << 10
	maxDirectoryName   = 511
)

var (
	// ErrDirectoryQuery means the search was refused before DSM was asked.
	ErrDirectoryQuery = errors.New("invalid DSM directory search")
	// ErrDirectoryUnavailable means no trustworthy result was obtained,
	// including on a platform without the native bridge. A deadline or
	// cancellation also matches context.DeadlineExceeded or context.Canceled.
	ErrDirectoryUnavailable = errors.New("DSM directory search unavailable")
)

// DirectoryQuery is one bounded search of account or group names.
type DirectoryQuery struct {
	Kind PrincipalKind
	// Text is matched as a case-insensitive substring of the account or group
	// name (not the display name). Wildcards have no meaning. 1 to 64 bytes of
	// UTF-8 without control characters.
	Text string
	// Sources to search, in this order: local, domain, LDAP. Empty means all.
	Sources []AccountSource
	// Limit is 1 to MaxDirectoryResults; 0 means MaxDirectoryResults.
	Limit int
}

// DirectoryEntry is one confirmed result. Nil pointers mean unknown, never
// zero or false.
type DirectoryEntry struct {
	Kind PrincipalKind
	// Name is DSM's account or group name, DOMAIN\name for a domain account.
	Name string
	// DisplayName is DSM's full name or the directory display name; empty when
	// it has none. Groups have none.
	DisplayName string
	// ID is the uid or gid. A uid alone does not identify a person over time.
	ID     uint32
	Source AccountSource
	// SID is the directory SID of a domain account or group, bound to ID
	// through winbind. Empty for local and LDAP results.
	SID string
	// Disabled reports whether DSM refuses a local account now (disabled or
	// expired). Nil for groups and for domain and LDAP accounts.
	Disabled *bool
	// Members is a local group's member count: listed members plus accounts
	// whose primary group it is. Nil for users and domain or LDAP groups.
	Members *int
}

// DirectoryResult is at most Limit entries. More reports that DSM found more
// matches than were returned. Omitted counts names DSM returned that NSS or
// winbind did not confirm; they are left out, never guessed.
type DirectoryResult struct {
	Entries []DirectoryEntry
	More    bool
	Omitted int
}

var directorySID = regexp.MustCompile(`^S-1-[0-9]{1,12}(-[0-9]{1,10}){1,14}$`)

// SearchDirectory asks DSM's native account database, as the package
// account, for names containing q.Text, and confirms each name through NSS.
// It never lists a whole directory: DSM returns at most Limit names per
// search and the total number of matches. It does not decide whether the
// caller may see the result; that is the caller's permission check.
//
// LDAP results and domain member servers are unverified: see
// docs/directory-search.md.
func SearchDirectory(ctx context.Context, q DirectoryQuery) (DirectoryResult, error) {
	sources, limit, err := checkDirectoryQuery(q)
	if err != nil {
		return DirectoryResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, runtimebudget.Remaining(ctx, runtimebudget.Operation))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return DirectoryResult{}, errors.Join(ErrDirectoryUnavailable, err)
	}
	out, err := nativeDirectorySearch(ctx, string(q.Kind), strings.Join(sources, ","), strconv.Itoa(limit), q.Text)
	// CommandContext commonly returns "signal: killed", not ctx.Err().
	if ctx.Err() != nil {
		return DirectoryResult{}, errors.Join(ErrDirectoryUnavailable, ctx.Err())
	}
	if err != nil {
		return DirectoryResult{}, dsmverify.At("directory_bridge", errors.Join(ErrDirectoryUnavailable, err))
	}
	return parseDirectoryResult(out, q.Kind, sources, limit)
}

func checkDirectoryQuery(q DirectoryQuery) ([]string, int, error) {
	if q.Kind != PrincipalUser && q.Kind != PrincipalGroup {
		return nil, 0, ErrDirectoryQuery
	}
	if len(q.Text) < 1 || len(q.Text) > MaxDirectoryQueryBytes || !utf8.ValidString(q.Text) {
		return nil, 0, ErrDirectoryQuery
	}
	for _, r := range q.Text {
		if r < 0x20 || r == 0x7f {
			return nil, 0, ErrDirectoryQuery
		}
	}
	limit := q.Limit
	if limit == 0 {
		limit = MaxDirectoryResults
	}
	if limit < 1 || limit > MaxDirectoryResults {
		return nil, 0, ErrDirectoryQuery
	}
	wanted := q.Sources
	if len(wanted) == 0 {
		wanted = []AccountSource{AccountSourceLocal, AccountSourceDomain, AccountSourceLDAP}
	}
	seen := map[AccountSource]bool{}
	for _, s := range wanted {
		if (s != AccountSourceLocal && s != AccountSourceDomain && s != AccountSourceLDAP) || seen[s] {
			return nil, 0, ErrDirectoryQuery
		}
		seen[s] = true
	}
	var sources []string
	for _, s := range []AccountSource{AccountSourceLocal, AccountSourceDomain, AccountSourceLDAP} {
		if seen[s] {
			sources = append(sources, string(s))
		}
	}
	return sources, limit, nil
}

func parseDirectoryResult(out []byte, kind PrincipalKind, sources []string, limit int) (DirectoryResult, error) {
	var wire struct {
		Total     *int `json:"total"`
		Collected *int `json:"collected"`
		Entries   []struct {
			Name     *string        `json:"name"`
			ID       *uint32        `json:"id"`
			Source   *AccountSource `json:"source"`
			Display  *string        `json:"display"`
			SID      *string        `json:"sid"`
			Disabled *bool          `json:"disabled"`
			Members  *int           `json:"members"`
		} `json:"entries"`
	}
	bad := DirectoryResult{}
	d := json.NewDecoder(bytes.NewReader(out))
	d.DisallowUnknownFields()
	if !utf8.Valid(out) || d.Decode(&wire) != nil || d.Decode(new(any)) != io.EOF ||
		wire.Total == nil || wire.Collected == nil || wire.Entries == nil ||
		*wire.Collected < 0 || *wire.Collected > limit || *wire.Total < *wire.Collected || len(wire.Entries) > *wire.Collected {
		return bad, ErrDirectoryUnavailable
	}
	requested := map[AccountSource]bool{}
	for _, s := range sources {
		requested[AccountSource(s)] = true
	}
	result := DirectoryResult{Entries: make([]DirectoryEntry, 0, len(wire.Entries)),
		More: *wire.Total > *wire.Collected, Omitted: *wire.Collected - len(wire.Entries)}
	for _, w := range wire.Entries {
		if w.Name == nil || w.ID == nil || w.Source == nil || w.Display == nil || !requested[*w.Source] ||
			*w.Name == "" || len(*w.Name) > maxDirectoryName || len(*w.Display) > maxDirectoryName ||
			*w.ID == ^uint32(0) || strings.ContainsFunc(*w.Name+*w.Display, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return bad, ErrDirectoryUnavailable
		}
		e := DirectoryEntry{Kind: kind, Name: *w.Name, ID: *w.ID, Source: *w.Source, Disabled: w.Disabled, Members: w.Members}
		domain := e.Source == AccountSourceDomain
		_, short, qualified := strings.Cut(e.Name, `\`)
		switch {
		case domain != qualified,
			domain != (w.SID != nil),
			w.SID != nil && !directorySID.MatchString(*w.SID),
			kind == PrincipalUser && (e.ID < 1024 || w.Members != nil || (e.Source == AccountSourceLocal) == (w.Disabled == nil)),
			kind == PrincipalGroup && (w.Disabled != nil || *w.Display != "" || (e.Source == AccountSourceLocal) != (w.Members != nil)),
			w.Members != nil && *w.Members < 0:
			return bad, ErrDirectoryUnavailable
		}
		if w.SID != nil {
			e.SID = *w.SID
		}
		// winbind reports the account name when a directory account has no
		// display name; that is not a display name.
		if *w.Display != e.Name && (!domain || !strings.EqualFold(*w.Display, short)) {
			e.DisplayName = *w.Display
		}
		result.Entries = append(result.Entries, e)
	}
	return result, nil
}

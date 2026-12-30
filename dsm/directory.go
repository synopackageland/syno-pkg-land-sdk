package dsm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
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
	// maxDirectoryWindow is how many names the bridge may look at per source
	// to put exact and leading matches first (its window plus whole full-name
	// matches).
	maxDirectoryWindow = 200 + MaxDirectoryResults
	maxDirectoryName   = 511
)

var (
	// ErrDirectoryQuery means the search was refused before DSM was asked.
	ErrDirectoryQuery = errors.New("invalid DSM directory search")
	// ErrDirectoryUnavailable means no requested source answered, including on
	// a platform without the native bridge. A deadline or cancellation also
	// matches context.DeadlineExceeded or context.Canceled.
	ErrDirectoryUnavailable = errors.New("DSM directory search unavailable")
)

// DirectoryQuery is one bounded search of account or group names.
type DirectoryQuery struct {
	Kind PrincipalKind
	// Text is matched as a case-insensitive substring of the account or group
	// name and, for local accounts, of the full name (see DirectorySource).
	// Wildcards have no meaning. 1 to 64 bytes of UTF-8 without control
	// characters.
	Text string
	// Sources to search: local, domain, LDAP. Empty means all. Results come
	// in that order.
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
	// expired). Nil for groups, for domain and LDAP accounts, and when DSM's
	// check gave no answer.
	Disabled *bool
	// Members is a local group's member count: listed members plus accounts
	// whose primary group it is. Nil for users and domain or LDAP groups.
	Members *int
}

// DirectorySource is how one requested source answered.
type DirectorySource struct {
	Source AccountSource
	// Searched is false when the source failed or ran out of time. Its
	// absence of results then means nothing, not "no match".
	Searched bool
	// DisplayNames is true when display names were matched as well as
	// account names. Only local accounts support it.
	DisplayNames bool
}

// DirectoryResult is at most Limit entries, local results first. More
// reports that the searched sources have more matches than were returned.
// Omitted counts names DSM returned that NSS or winbind did not confirm, or
// that were malformed; they are left out, never guessed. Sources has one
// element per requested source, in order.
type DirectoryResult struct {
	Entries []DirectoryEntry
	More    bool
	Omitted int
	Sources []DirectorySource
}

// Unsearched lists the requested sources that gave no answer.
func (r DirectoryResult) Unsearched() []AccountSource {
	var out []AccountSource
	for _, s := range r.Sources {
		if !s.Searched {
			out = append(out, s.Source)
		}
	}
	return out
}

var directorySID = regexp.MustCompile(`^S-1-[0-9]{1,12}(-[0-9]{1,10}){1,14}$`)

// directoryPart is one source's parsed bridge answer.
type directoryPart struct {
	entries      []DirectoryEntry
	total        int
	collected    int
	displayNames bool
}

// SearchDirectory asks DSM's native account database, as the package
// account, for names containing q.Text, and confirms each name through NSS.
// It never lists a whole directory: DSM returns at most Limit names per
// search and the total number of matches. It does not decide whether the
// caller may see the result; that is the caller's permission check.
//
// Each source is searched by its own bridge run. Domain and LDAP get four
// fifths of the remaining time, so local results still return when a
// directory server does not answer. The search fails only when no requested
// source answered.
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
	type answer struct {
		part directoryPart
		err  error
	}
	answers := make([]chan answer, len(sources))
	for i, source := range sources {
		answers[i] = make(chan answer, 1)
		go func(source string, out chan<- answer) {
			runCtx := ctx
			if source != string(AccountSourceLocal) {
				if deadline, ok := ctx.Deadline(); ok {
					var stop context.CancelFunc
					runCtx, stop = context.WithTimeout(ctx, time.Until(deadline)*4/5)
					defer stop()
				}
			}
			part, err := searchDirectorySource(runCtx, q, source, limit)
			out <- answer{part, err}
		}(source, answers[i])
	}
	result := DirectoryResult{Entries: []DirectoryEntry{}, Sources: make([]DirectorySource, len(sources))}
	var failures []error
	total, omitted := 0, 0
	var all []DirectoryEntry
	for i, source := range sources {
		a := <-answers[i]
		result.Sources[i] = DirectorySource{Source: AccountSource(source), Searched: a.err == nil, DisplayNames: a.err == nil && a.part.displayNames}
		if a.err != nil {
			failures = append(failures, a.err)
			continue
		}
		total += a.part.total
		omitted += a.part.collected - len(a.part.entries)
		all = append(all, a.part.entries...)
	}
	if len(failures) == len(sources) {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
		}
		return DirectoryResult{}, errors.Join(append([]error{ErrDirectoryUnavailable}, failures...)...)
	}
	// Exact and leading matches first, across sources; equal ranks keep
	// the source order (local, domain, LDAP).
	slices.SortStableFunc(all, func(a, b DirectoryEntry) int {
		return DirectoryMatchRank(a.Name, a.DisplayName, q.Text) - DirectoryMatchRank(b.Name, b.DisplayName, q.Text)
	})
	taken := min(limit, len(all))
	result.Entries = append(result.Entries, all[:taken]...)
	result.Omitted = omitted
	consumed := taken + omitted
	result.More = total > consumed
	return result, nil
}

func searchDirectorySource(ctx context.Context, q DirectoryQuery, source string, limit int) (directoryPart, error) {
	out, err := nativeDirectorySearch(ctx, string(q.Kind), source, strconv.Itoa(limit), q.Text)
	// CommandContext commonly returns "signal: killed", not ctx.Err().
	if ctx.Err() != nil {
		return directoryPart{}, errors.Join(ErrDirectoryUnavailable, ctx.Err())
	}
	if err != nil {
		return directoryPart{}, dsmverify.At("directory_bridge", errors.Join(ErrDirectoryUnavailable, err))
	}
	return parseDirectoryResult(out, q.Kind, AccountSource(source), limit)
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

type directoryWireEntry struct {
	Name     *string        `json:"name"`
	ID       *uint32        `json:"id"`
	Source   *AccountSource `json:"source"`
	Display  *string        `json:"display"`
	SID      *string        `json:"sid"`
	Disabled *bool          `json:"disabled"`
	Members  *int           `json:"members"`
}

// parseDirectoryResult reads one source's answer. A malformed envelope fails
// the source; a malformed entry is left out and counted as omitted.
func parseDirectoryResult(out []byte, kind PrincipalKind, source AccountSource, limit int) (directoryPart, error) {
	var wire struct {
		Total        *int              `json:"total"`
		Collected    *int              `json:"collected"`
		DisplayNames *bool             `json:"display_names"`
		Entries      []json.RawMessage `json:"entries"`
	}
	d := json.NewDecoder(bytes.NewReader(out))
	d.DisallowUnknownFields()
	if d.Decode(&wire) != nil || d.Decode(new(any)) != io.EOF ||
		wire.Total == nil || wire.Collected == nil || wire.DisplayNames == nil || wire.Entries == nil ||
		*wire.Collected < 0 || *wire.Collected > maxDirectoryWindow || *wire.Total < *wire.Collected || len(wire.Entries) > *wire.Collected || len(wire.Entries) > limit ||
		(*wire.DisplayNames && (kind != PrincipalUser || source != AccountSourceLocal)) {
		return directoryPart{}, ErrDirectoryUnavailable
	}
	part := directoryPart{entries: make([]DirectoryEntry, 0, len(wire.Entries)), total: *wire.Total,
		collected: *wire.Collected, displayNames: *wire.DisplayNames}
	for _, raw := range wire.Entries {
		if e, ok := parseDirectoryEntry(raw, kind, source); ok {
			part.entries = append(part.entries, e)
		}
	}
	return part, nil
}

func parseDirectoryEntry(raw json.RawMessage, kind PrincipalKind, source AccountSource) (DirectoryEntry, bool) {
	var w directoryWireEntry
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if !utf8.Valid(raw) || d.Decode(&w) != nil || w.Name == nil || w.ID == nil || w.Source == nil || w.Display == nil ||
		*w.Source != source || *w.Name == "" || len(*w.Name) > maxDirectoryName || len(*w.Display) > maxDirectoryName ||
		*w.ID == ^uint32(0) || strings.ContainsFunc(*w.Name+*w.Display, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return DirectoryEntry{}, false
	}
	e := DirectoryEntry{Kind: kind, Name: *w.Name, ID: *w.ID, Source: source, Disabled: w.Disabled, Members: w.Members}
	domain := source == AccountSourceDomain
	_, short, qualified := strings.Cut(e.Name, `\`)
	switch {
	case domain != qualified,
		domain != (w.SID != nil),
		w.SID != nil && !directorySID.MatchString(*w.SID),
		kind == PrincipalUser && (e.ID < 1024 || w.Members != nil || (source != AccountSourceLocal && w.Disabled != nil)),
		kind == PrincipalGroup && (w.Disabled != nil || *w.Display != "" || (source == AccountSourceLocal) != (w.Members != nil)),
		w.Members != nil && *w.Members < 0:
		return DirectoryEntry{}, false
	}
	if w.SID != nil {
		e.SID = *w.SID
	}
	// winbind reports the account name when a directory account has no
	// display name; that is not a display name.
	if *w.Display != e.Name && (!domain || !strings.EqualFold(*w.Display, short)) {
		e.DisplayName = *w.Display
	}
	return e, true
}

// DirectoryMatchRank orders results: 0 the whole name (or the part after
// DOMAIN\), 1 the whole display name, 2 the start of the name, 3 the start of
// the display name, 4 anywhere. Letters compare without case.
func DirectoryMatchRank(name, displayName, text string) int {
	_, bare, qualified := strings.Cut(name, `\`)
	if !qualified {
		bare = name
	}
	prefix := func(s string) bool { return len(s) >= len(text) && strings.EqualFold(s[:len(text)], text) }
	switch {
	case strings.EqualFold(name, text) || strings.EqualFold(bare, text):
		return 0
	case displayName != "" && strings.EqualFold(displayName, text):
		return 1
	case prefix(name) || prefix(bare):
		return 2
	case displayName != "" && prefix(displayName):
		return 3
	}
	return 4
}

// LookupDirectoryName confirms one exact account or group name in one source,
// the same way as a search result. found is false when that source has no
// such name; for a domain or LDAP source that is not proof of deletion.
func LookupDirectoryName(ctx context.Context, kind PrincipalKind, source AccountSource, name string) (entry DirectoryEntry, found bool, err error) {
	if (kind != PrincipalUser && kind != PrincipalGroup) || (source != AccountSourceLocal && source != AccountSourceDomain && source != AccountSourceLDAP) ||
		name == "" || len(name) > maxDirectoryName || !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return DirectoryEntry{}, false, ErrDirectoryQuery
	}
	ctx, cancel := context.WithTimeout(ctx, runtimebudget.Remaining(ctx, runtimebudget.Operation))
	defer cancel()
	out, err := nativeDirectorySearch(ctx, string(kind), string(source), "exact", name)
	if ctx.Err() != nil {
		return DirectoryEntry{}, false, errors.Join(ErrDirectoryUnavailable, ctx.Err())
	}
	if err != nil {
		return DirectoryEntry{}, false, dsmverify.At("directory_bridge", errors.Join(ErrDirectoryUnavailable, err))
	}
	part, err := parseDirectoryResult(out, kind, source, 1)
	switch {
	case err != nil:
		return DirectoryEntry{}, false, err
	case part.total == 0:
		return DirectoryEntry{}, false, nil
	case len(part.entries) != 1:
		return DirectoryEntry{}, false, ErrDirectoryUnavailable
	}
	return part.entries[0], true, nil
}

// MaxDirectoryGroupIDs bounds one DirectoryGroups call, as DSM bounds an
// account's groups.
const MaxDirectoryGroupIDs = 1024

// DirectoryGroups names group ids, such as an account's groups from
// LookupAccount. Local groups and domain groups bound to their SID are
// returned; any other id, including an LDAP group, is left out.
func DirectoryGroups(ctx context.Context, gids []uint32) ([]DirectoryEntry, error) {
	if len(gids) == 0 {
		return []DirectoryEntry{}, nil
	}
	if len(gids) > MaxDirectoryGroupIDs {
		return nil, ErrDirectoryQuery
	}
	args := []string{"gids"}
	for _, gid := range gids {
		if gid == ^uint32(0) {
			return nil, ErrDirectoryQuery
		}
		args = append(args, strconv.FormatUint(uint64(gid), 10))
	}
	ctx, cancel := context.WithTimeout(ctx, runtimebudget.Remaining(ctx, runtimebudget.Operation))
	defer cancel()
	out, err := nativeDirectorySearch(ctx, args...)
	if ctx.Err() != nil {
		return nil, errors.Join(ErrDirectoryUnavailable, ctx.Err())
	}
	if err != nil {
		return nil, dsmverify.At("directory_bridge", errors.Join(ErrDirectoryUnavailable, err))
	}
	return parseDirectoryGroups(out, gids)
}

func parseDirectoryGroups(out []byte, gids []uint32) ([]DirectoryEntry, error) {
	var wire struct {
		Total        *int              `json:"total"`
		Collected    *int              `json:"collected"`
		DisplayNames *bool             `json:"display_names"`
		Entries      []json.RawMessage `json:"entries"`
	}
	d := json.NewDecoder(bytes.NewReader(out))
	d.DisallowUnknownFields()
	if d.Decode(&wire) != nil || d.Decode(new(any)) != io.EOF || wire.Total == nil || wire.Collected == nil ||
		wire.DisplayNames == nil || *wire.DisplayNames || wire.Entries == nil ||
		*wire.Total != len(gids) || *wire.Collected != len(gids) || len(wire.Entries) > len(gids) {
		return nil, ErrDirectoryUnavailable
	}
	asked := map[uint32]bool{}
	for _, gid := range gids {
		asked[gid] = true
	}
	entries := []DirectoryEntry{}
	for _, raw := range wire.Entries {
		var peek struct {
			Source AccountSource `json:"source"`
		}
		if json.Unmarshal(raw, &peek) != nil || (peek.Source != AccountSourceLocal && peek.Source != AccountSourceDomain) {
			continue
		}
		if e, ok := parseDirectoryEntry(raw, PrincipalGroup, peek.Source); ok && asked[e.ID] {
			entries = append(entries, e)
		}
	}
	return entries, nil
}

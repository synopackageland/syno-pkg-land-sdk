package directory

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/dsm"
)

// Access is whether a person may open this App.
type Access string

const (
	AccessAllowed Access = "allowed"
	AccessRefused Access = "refused"
	// AccessUnknown: a group, a ref that no longer resolves, or no answer.
	AccessUnknown Access = "unknown"
)

// Entry is one search result.
type Entry struct {
	Ref         Ref
	DisplayName string
	// Disabled: DSM refuses this local account now. Nil when unknown
	// (domain and LDAP accounts) and for groups.
	Disabled *bool
	// Members: a local group's member count; nil when unknown.
	Members *int
	// Access is set only when the search asked for it.
	Access Access
}

// SearchQuery is one search or exact lookup.
type SearchQuery struct {
	// Text: at least MinQueryChars characters. A search matches part of the
	// name (and of a local account's full name); Exact matches one whole name.
	Text  string
	Exact bool
	// Kinds: users, groups or both (empty). Users come first.
	Kinds []dsm.PrincipalKind
	// Sources: empty means local, domain and LDAP.
	Sources []dsm.AccountSource
	// Limit: 1 to MaxResults; 0 means MaxResults.
	Limit int
	// Access also asks whether each user may open this App (costs DSM checks).
	Access bool
}

// SearchResult: Truncated means there are more matches than Entries.
// Unsearched lists sources that did not answer: their missing results mean
// nothing, not "no match". DisplayNames tells, per searched source, whether
// display names were matched as well as names.
type SearchResult struct {
	Entries      []Entry
	Truncated    bool
	Unsearched   []dsm.AccountSource
	DisplayNames map[dsm.AccountSource]bool
}

// Search finds users and groups for the caller, who must pass mayList.
// Each call counts against the caller's SearchesPerMinute, also when refused:
// by account (source and id) once DSM knows the account, so every spelling of
// one name shares one allowance, else by the case-folded session name.
// addr is the caller's client address (api.ClientAddress).
func (s *Service) Search(ctx context.Context, c api.Caller, addr string, q SearchQuery) (SearchResult, error) {
	kinds, sources, limit, err := checkSearch(q)
	if err != nil {
		return SearchResult{}, err
	}
	key, gate := s.mayList(ctx, c, addr)
	if errors.Is(gate, context.Canceled) {
		return SearchResult{}, gate
	}
	if err := s.allow(key); err != nil {
		return SearchResult{}, err
	}
	if gate != nil {
		return SearchResult{}, gate
	}
	result := SearchResult{Entries: []Entry{}, DisplayNames: map[dsm.AccountSource]bool{}}
	unsearched := map[dsm.AccountSource]bool{}
	searched := map[dsm.AccountSource]bool{}
	perKind := map[dsm.PrincipalKind][]dsm.DirectoryEntry{}
	for _, kind := range kinds {
		if q.Exact {
			for _, source := range sources {
				e, ok, err := s.lookupName(ctx, kind, source, q.Text)
				if err != nil {
					unsearched[source] = true
					continue
				}
				searched[source] = true
				if ok {
					perKind[kind] = append(perKind[kind], e)
				}
			}
			continue
		}
		r, err := s.search(ctx, dsm.DirectoryQuery{Kind: kind, Text: q.Text, Sources: sources, Limit: limit})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return SearchResult{}, err
			}
			for _, source := range sources {
				unsearched[source] = true
			}
			continue
		}
		result.Truncated = result.Truncated || r.More
		answered := []dsm.AccountSource{}
		for _, src := range r.Sources {
			if !src.Searched {
				unsearched[src.Source] = true
				continue
			}
			searched[src.Source] = true
			answered = append(answered, src.Source)
			if kind == dsm.PrincipalUser {
				result.DisplayNames[src.Source] = src.DisplayNames
			}
		}
		found := r.Entries
		if r.More {
			// DSM had more matches than it returned: an exact match may be
			// among them, so ask for it by name.
			found = append(s.exactMatches(ctx, kind, q.Text, answered, r.Entries), found...)
		}
		perKind[kind] = rank(found, q.Text)
	}
	for _, source := range sources {
		if unsearched[source] {
			result.Unsearched = append(result.Unsearched, source)
		} else if _, ok := result.DisplayNames[source]; !ok && searched[source] {
			result.DisplayNames[source] = false
		}
	}
	if len(searched) == 0 {
		return SearchResult{}, ErrUnavailable
	}
	users, groups := perKind[dsm.PrincipalUser], perKind[dsm.PrincipalGroup]
	// Keep room for groups when both kinds are asked for and groups match.
	userRoom := limit - min(GroupRoom, len(groups), limit)
	takeUsers := min(len(users), userRoom)
	takeGroups := min(len(groups), limit-takeUsers)
	if takeUsers < len(users) || takeGroups < len(groups) {
		result.Truncated = true
	}
	found := rank(append(append([]dsm.DirectoryEntry{}, users[:takeUsers]...), groups[:takeGroups]...), q.Text)
	entries, err := s.entries(found)
	if err != nil {
		// The local ledger is unavailable: local results cannot carry a
		// stable reference, so local counts as not searched.
		result.Unsearched = appendSource(result.Unsearched, dsm.AccountSourceLocal)
		delete(result.DisplayNames, dsm.AccountSourceLocal)
	}
	result.Entries = entries
	if q.Access {
		refs := make([]Ref, len(entries))
		for i, e := range entries {
			refs[i] = e.Ref
		}
		access, err := s.Access(ctx, refs, addr)
		if err != nil {
			return SearchResult{}, err
		}
		for i := range result.Entries {
			result.Entries[i].Access = access[i].Access
		}
	}
	s.logf("directory search: caller=%q results=%d query_chars=%d", c.User(), len(result.Entries), utf8.RuneCountInString(q.Text))
	return result, nil
}

// GroupRoom is how many places a search for users and groups keeps for
// matching groups.
const GroupRoom = 5

// rank orders entries: whole name, whole display name, start of the name,
// start of the display name, then the rest; equal ranks keep their order.
func rank(entries []dsm.DirectoryEntry, text string) []dsm.DirectoryEntry {
	slices.SortStableFunc(entries, func(a, b dsm.DirectoryEntry) int {
		return dsm.DirectoryMatchRank(a.Name, a.DisplayName, text) - dsm.DirectoryMatchRank(b.Name, b.DisplayName, text)
	})
	return entries
}

// exactMatches looks up the names that match text exactly in the answered
// sources and are not in have yet: the name itself (and, for domain
// accounts, DOMAIN\text for each domain seen), and for local accounts the
// accounts whose full name is text. At most a few lookups.
func (s *Service) exactMatches(ctx context.Context, kind dsm.PrincipalKind, text string, sources []dsm.AccountSource, have []dsm.DirectoryEntry) []dsm.DirectoryEntry {
	type ask struct {
		source dsm.AccountSource
		name   string
	}
	var asks []ask
	for _, source := range sources {
		switch source {
		case dsm.AccountSourceDomain:
			if strings.Contains(text, `\`) {
				asks = append(asks, ask{source, text})
				continue
			}
			domains := []string{}
			for _, e := range have {
				if domain, _, ok := strings.Cut(e.Name, `\`); ok && e.Source == source && !slices.Contains(domains, domain) && len(domains) < 5 {
					domains = append(domains, domain)
				}
			}
			for _, domain := range domains {
				asks = append(asks, ask{source, domain + `\` + text})
			}
		default:
			asks = append(asks, ask{source, text})
		}
		if source == dsm.AccountSourceLocal && kind == dsm.PrincipalUser {
			if st, err := s.local(); err == nil {
				for id, gecos := range st.gecos {
					e, ok := st.user(id)
					if ok && gecos != "" && strings.EqualFold(gecos, text) && len(asks) < 16 {
						asks = append(asks, ask{source, e.Name})
					}
				}
			}
		}
	}
	var out []dsm.DirectoryEntry
	for _, a := range asks {
		if slices.ContainsFunc(have, func(e dsm.DirectoryEntry) bool { return e.Source == a.source && strings.EqualFold(e.Name, a.name) }) ||
			slices.ContainsFunc(out, func(e dsm.DirectoryEntry) bool { return e.Source == a.source && strings.EqualFold(e.Name, a.name) }) {
			continue
		}
		if e, ok, err := s.lookupName(ctx, kind, a.source, a.name); err == nil && ok {
			out = append(out, e)
		}
	}
	return out
}

func appendSource(list []dsm.AccountSource, source dsm.AccountSource) []dsm.AccountSource {
	if slices.Contains(list, source) {
		return list
	}
	return append(list, source)
}

func checkSearch(q SearchQuery) ([]dsm.PrincipalKind, []dsm.AccountSource, int, error) {
	bad := api.BadRequest("invalid directory search")
	maxBytes := dsm.MaxDirectoryQueryBytes
	if q.Exact {
		maxBytes = 511
	}
	if !utf8.ValidString(q.Text) || len(q.Text) > maxBytes || strings.ContainsFunc(q.Text, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return nil, nil, 0, bad
	}
	if utf8.RuneCountInString(strings.TrimSpace(q.Text)) < MinQueryChars {
		return nil, nil, 0, ErrQueryTooShort
	}
	kinds := []dsm.PrincipalKind{dsm.PrincipalUser, dsm.PrincipalGroup}
	if len(q.Kinds) > 0 {
		kinds = nil
		for _, k := range []dsm.PrincipalKind{dsm.PrincipalUser, dsm.PrincipalGroup} {
			if slices.Contains(q.Kinds, k) {
				kinds = append(kinds, k)
			}
		}
		for _, k := range q.Kinds {
			if k != dsm.PrincipalUser && k != dsm.PrincipalGroup {
				return nil, nil, 0, bad
			}
		}
	}
	all := []dsm.AccountSource{dsm.AccountSourceLocal, dsm.AccountSourceDomain, dsm.AccountSourceLDAP}
	sources := all
	if len(q.Sources) > 0 {
		sources = nil
		for _, src := range all {
			if slices.Contains(q.Sources, src) {
				sources = append(sources, src)
			}
		}
		for _, src := range q.Sources {
			if !slices.Contains(all, src) {
				return nil, nil, 0, bad
			}
		}
	}
	limit := q.Limit
	if limit == 0 {
		limit = MaxResults
	}
	if limit < 1 || limit > MaxResults {
		return nil, nil, 0, bad
	}
	return kinds, sources, limit, nil
}

// entries gives each DSM result its Ref. Local results need the ledger; on
// failure they are dropped and the error returned with the other entries.
func (s *Service) entries(found []dsm.DirectoryEntry) ([]Entry, error) {
	var st *localState
	var localErr error
	out := make([]Entry, 0, len(found))
	for _, e := range found {
		ref := Ref{Kind: e.Kind, Source: e.Source, ID: e.ID, SID: e.SID, Name: e.Name}
		if e.Source == dsm.AccountSourceLocal {
			if st == nil && localErr == nil {
				st, localErr = s.local()
			}
			if localErr != nil {
				continue
			}
			current, ok := st.user(e.ID)
			if e.Kind == dsm.PrincipalGroup {
				current, ok = st.group(e.ID)
			}
			if !ok || current.Name != e.Name {
				continue
			}
			ref.Generation = st.generation(current)
		}
		if !ref.valid() {
			continue
		}
		out = append(out, Entry{Ref: ref, DisplayName: e.DisplayName, Disabled: e.Disabled, Members: e.Members})
	}
	return out, localErr
}

// State is what became of a stored Ref.
type State string

const (
	// StateSame: the same user or group, still there.
	StateSame State = "same"
	// StateChanged: the name or id now belongs to someone else, or the
	// account was renamed or created again. Never the same person to trust.
	StateChanged State = "changed"
	// StateGone: a local account or group that no longer exists.
	StateGone State = "gone"
	// StateUnknown: no trustworthy answer, such as an unreachable directory,
	// a domain or LDAP name that is not found, or a ledger that was reset.
	StateUnknown State = "unknown"
)

// Resolution is the state of one Ref. Current is the ref as it is now when
// State is same (a domain account may have a new name).
type Resolution struct {
	Ref     Ref
	State   State
	Current Ref
}

// Resolve tells what became of refs the App stored. It is not a directory
// lookup by a user and needs no permission; use it in the App's backend.
func (s *Service) Resolve(ctx context.Context, refs []Ref) ([]Resolution, error) {
	if len(refs) > MaxRefs {
		return nil, api.BadRequest("too many directory references")
	}
	out := make([]Resolution, len(refs))
	var st *localState
	var localErr error
	for i, r := range refs {
		out[i] = Resolution{Ref: r, State: StateUnknown}
		if !r.valid() {
			continue
		}
		switch r.Source {
		case dsm.AccountSourceLocal:
			if st == nil && localErr == nil {
				st, localErr = s.local()
			}
			if localErr == nil {
				out[i].State, out[i].Current = resolveLocal(st, r)
			}
		default:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			e, found, err := s.lookupName(ctx, r.Kind, r.Source, r.Name)
			if err != nil || !found {
				continue
			}
			current := Ref{Kind: r.Kind, Source: r.Source, ID: e.ID, SID: e.SID, Name: e.Name}
			if current.Is(r) {
				out[i].State, out[i].Current = StateSame, current
			} else {
				out[i].State = StateChanged
			}
		}
	}
	return out, nil
}

func resolveLocal(st *localState, r Ref) (State, Ref) {
	epoch, _, ok := r.epoch()
	if !ok || epoch != st.epoch {
		return StateUnknown, Ref{}
	}
	table, present, names := st.users, st.present, st.byName
	if r.Kind == dsm.PrincipalGroup {
		table, present, names = st.groups, st.gPresent, st.gNames
	}
	current, known := table[r.ID]
	switch {
	case known && !present[r.ID]:
		// Left the file, but the deletion is not confirmed yet.
		return StateUnknown, Ref{}
	case known:
		now := Ref{Kind: r.Kind, Source: r.Source, ID: r.ID, Name: current.Name, Generation: st.generation(current)}
		if now.Is(r) {
			return StateSame, now
		}
		return StateChanged, Ref{}
	}
	if _, taken := names[r.Name]; taken {
		return StateChanged, Ref{}
	}
	return StateGone, Ref{}
}

// CallerState is how far the signed-in caller can be trusted for sharing.
type CallerState string

const (
	CallerOK       CallerState = "ok"
	CallerDisabled CallerState = "disabled"
	// CallerUnknown: the account could not be verified now (including LDAP
	// accounts, which the SDK cannot verify yet).
	CallerUnknown CallerState = "unknown"
)

// Membership is the caller as a Ref and the groups they belong to now.
type Membership struct {
	State  CallerState
	Self   Ref
	Groups []Ref
}

// Memberships asks DSM, fresh on each call, who the caller is and which
// groups they belong to. Groups that cannot be named (including LDAP groups)
// are left out.
func (s *Service) Memberships(ctx context.Context, c api.Caller) (Membership, error) {
	unknown := Membership{State: CallerUnknown, Groups: []Ref{}}
	if !c.Authenticated() || c.User() == "" {
		return unknown, nil
	}
	account, err := s.account(ctx, c.User())
	if errors.Is(err, context.Canceled) {
		return Membership{}, err
	}
	if err != nil || !account.Exists {
		return unknown, nil
	}
	m := Membership{State: CallerOK, Groups: []Ref{}}
	if account.Expired != "normal" {
		m.State = CallerDisabled
	}
	var st *localState
	needLocal := account.Source == dsm.AccountSourceLocal
	groups, err := s.groupsByID(ctx, account.Groups)
	if err != nil {
		return unknown, nil
	}
	for _, g := range groups {
		needLocal = needLocal || g.Source == dsm.AccountSourceLocal
	}
	if needLocal {
		if st, err = s.local(); err != nil {
			return unknown, nil
		}
	}
	switch account.Source {
	case dsm.AccountSourceLocal:
		// DSM's own spelling of the name, not the session's.
		current, ok := st.user(account.UID)
		if !ok || !strings.EqualFold(current.Name, account.Username) {
			return unknown, nil
		}
		m.Self = Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceLocal, ID: account.UID, Name: current.Name, Generation: st.generation(current)}
	case dsm.AccountSourceDomain:
		e, found, err := s.lookupName(ctx, dsm.PrincipalUser, dsm.AccountSourceDomain, account.Username)
		if err != nil || !found || e.ID != account.UID || e.SID == "" {
			return unknown, nil
		}
		m.Self = Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceDomain, ID: e.ID, SID: e.SID, Name: e.Name}
	default:
		return unknown, nil
	}
	for _, g := range groups {
		ref := Ref{Kind: dsm.PrincipalGroup, Source: g.Source, ID: g.ID, SID: g.SID, Name: g.Name}
		if g.Source == dsm.AccountSourceLocal {
			current, ok := st.group(g.ID)
			if !ok || current.Name != g.Name {
				continue
			}
			ref.Generation = st.generation(current)
		}
		if ref.valid() {
			m.Groups = append(m.Groups, ref)
		}
	}
	if !m.Self.valid() {
		return unknown, nil
	}
	return m, nil
}

// MayAccess answers "may this caller see something shared with these refs":
// yes when one of shared is the caller or one of the caller's groups now.
// A caller who is disabled or cannot be verified gets no; so does a ref whose
// account was renamed, deleted or created again.
func (s *Service) MayAccess(ctx context.Context, c api.Caller, shared []Ref) (bool, error) {
	if len(shared) > MaxRefs {
		return false, api.BadRequest("too many directory references")
	}
	m, err := s.Memberships(ctx, c)
	if err != nil || m.State != CallerOK {
		return false, err
	}
	for _, r := range shared {
		if r.Is(m.Self) || slices.ContainsFunc(m.Groups, r.Is) {
			return true, nil
		}
	}
	return false, nil
}

// AccessResult is whether one Ref may open this App.
type AccessResult struct {
	Ref    Ref
	Access Access
}

// Access tells, for each user ref, whether that person may open this App
// from addr, by the App's entry mode and DSM's Application Privileges.
// Groups, refs that do not resolve as same, and missing answers are unknown;
// a disabled account is refused. DSM's IP rules make the answer valid for
// addr only.
func (s *Service) Access(ctx context.Context, refs []Ref, addr string) ([]AccessResult, error) {
	if len(refs) > MaxAccessRefs {
		return nil, api.BadRequest("too many directory references")
	}
	out := make([]AccessResult, len(refs))
	users := []int{}
	userRefs := []Ref{}
	for i, r := range refs {
		out[i] = AccessResult{Ref: r, Access: AccessUnknown}
		if r.Kind == dsm.PrincipalUser {
			users, userRefs = append(users, i), append(userRefs, r)
		}
	}
	resolved, err := s.Resolve(ctx, userRefs)
	if err != nil {
		return nil, err
	}
	app := s.appID()
	for j, res := range resolved {
		if res.State != StateSame {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		account, err := s.account(ctx, res.Current.Name)
		if err != nil || !account.Exists || account.UID != res.Current.ID {
			continue
		}
		i := users[j]
		if account.Expired != "normal" {
			out[i].Access = AccessRefused
			continue
		}
		switch s.cfg.EntryMode {
		case "":
			out[i].Access = AccessAllowed
		case dsm.EntryAdminOnly:
			out[i].Access = map[bool]Access{true: AccessAllowed, false: AccessRefused}[account.Admin]
		default:
			if account.Admin {
				out[i].Access = AccessAllowed
				continue
			}
			allowed, err := s.appPrivilege(ctx, account.Username, app, addr)
			if err == nil {
				out[i].Access = map[bool]Access{true: AccessAllowed, false: AccessRefused}[allowed]
			}
		}
	}
	return out, nil
}

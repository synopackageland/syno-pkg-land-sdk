// Package directory lets an App search DSM users and groups for a people
// picker, store the people and groups a user chose as stable references, and
// later ask who the signed-in caller is and whether something shared with
// those references is theirs.
//
// Every account that may use the App may search (see mayList). Resolve,
// Memberships, MayAccess and Access work on references the App stored itself
// and need no such permission. See docs/directory.md.
package directory

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/dsm"
)

// Errors an App's frontend may see; their codes are stable.
var (
	// ErrNotAllowed: the caller may not use the App now (disabled, expired,
	// not verifiable, or refused by the App's entry mode). The same answer for
	// every name, existing or not.
	ErrNotAllowed = &api.Error{Code: "directory_not_allowed", Message: "this account may not search the directory now"}
	// ErrRateLimited: more than SearchesPerMinute searches by one caller.
	ErrRateLimited = &api.Error{Code: "directory_rate_limited", Message: "too many searches; try again in a minute"}
	// ErrQueryTooShort: fewer than MinQueryChars characters.
	ErrQueryTooShort = &api.Error{Code: "directory_query_too_short", Message: "type at least 2 characters"}
	// ErrUnavailable: DSM gave no trustworthy answer.
	ErrUnavailable = &api.Error{Code: "directory_unavailable", Message: "the DSM directory could not be searched"}
	// ErrInvalidRef: a stored reference is not one the SDK wrote.
	ErrInvalidRef = errors.New("invalid directory reference")
)

const (
	// MinQueryChars is the shortest search, in characters (not bytes).
	MinQueryChars = 2
	// MaxResults is the most entries one search returns.
	MaxResults = dsm.MaxDirectoryResults
	// SearchesPerMinute bounds each caller's searches and exact lookups.
	SearchesPerMinute = 20
	// MaxRefs bounds one Resolve or MayAccess call.
	MaxRefs = 256
	// MaxAccessRefs bounds one Access call; each user costs DSM checks.
	MaxAccessRefs = 64

	refPrefix = "dsmref1."
)

// Ref identifies a DSM user or group over time. Store it as one opaque value
// (String, or JSON, which uses String) and compare refs only with Is.
//
//   - Local: uid or gid, name and a generation from the SDK's ledger, which
//     changes when the account is renamed, deleted or created again.
//   - Domain: the directory SID; the name is kept for display and lookup.
//   - LDAP: uid or gid and name only; no stable identifier was verified.
type Ref struct {
	Kind       dsm.PrincipalKind
	Source     dsm.AccountSource
	ID         uint32
	SID        string
	Generation string
	Name       string
}

var (
	refSID        = regexp.MustCompile(`^S-1-[0-9]{1,12}(-[0-9]{1,10}){1,14}$`)
	refGeneration = regexp.MustCompile(`^[0-9a-f]{32}\.[1-9][0-9]{0,18}$`)
)

func (r Ref) valid() bool {
	if (r.Kind != dsm.PrincipalUser && r.Kind != dsm.PrincipalGroup) || r.Name == "" || len(r.Name) > 511 ||
		!utf8.ValidString(r.Name) || strings.ContainsFunc(r.Name, func(c rune) bool { return c < 0x20 || c == 0x7f }) || r.ID == ^uint32(0) {
		return false
	}
	switch r.Source {
	case dsm.AccountSourceLocal:
		return r.SID == "" && refGeneration.MatchString(r.Generation)
	case dsm.AccountSourceDomain:
		return r.Generation == "" && refSID.MatchString(r.SID) && strings.Contains(r.Name, `\`)
	case dsm.AccountSourceLDAP:
		return r.SID == "" && r.Generation == ""
	}
	return false
}

// String is the ref's versioned text form, "dsmref1." and base64url JSON.
func (r Ref) String() string {
	raw, _ := json.Marshal([]any{r.Kind, r.Source, r.ID, r.SID, r.Generation, r.Name})
	return refPrefix + base64.RawURLEncoding.EncodeToString(raw)
}

// ParseRef reads a String; anything else is ErrInvalidRef.
func ParseRef(s string) (Ref, error) {
	payload, ok := strings.CutPrefix(s, refPrefix)
	if !ok || len(s) > 2048 {
		return Ref{}, ErrInvalidRef
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return Ref{}, ErrInvalidRef
	}
	var fields []json.RawMessage
	d := json.NewDecoder(bytes.NewReader(raw))
	if d.Decode(&fields) != nil || len(fields) != 6 {
		return Ref{}, ErrInvalidRef
	}
	var r Ref
	var id uint64
	for i, target := range []any{&r.Kind, &r.Source, &id, &r.SID, &r.Generation, &r.Name} {
		if json.Unmarshal(fields[i], target) != nil {
			return Ref{}, ErrInvalidRef
		}
	}
	if id >= 1<<32 {
		return Ref{}, ErrInvalidRef
	}
	r.ID = uint32(id)
	if !r.valid() || r.String() != s {
		return Ref{}, ErrInvalidRef
	}
	return r, nil
}

func (r Ref) MarshalText() ([]byte, error) {
	if !r.valid() {
		return nil, ErrInvalidRef
	}
	return []byte(r.String()), nil
}

func (r *Ref) UnmarshalText(text []byte) error {
	parsed, err := ParseRef(string(text))
	if err != nil {
		return err
	}
	*r = parsed
	return nil
}

// Is reports whether r and o name the same user or group: the same kind and
// source and, for local refs the same id, name and generation, for domain
// refs the same SID, for LDAP refs the same id and name.
func (r Ref) Is(o Ref) bool {
	if !r.valid() || !o.valid() || r.Kind != o.Kind || r.Source != o.Source {
		return false
	}
	switch r.Source {
	case dsm.AccountSourceLocal:
		return r.ID == o.ID && r.Name == o.Name && r.Generation == o.Generation
	case dsm.AccountSourceDomain:
		return strings.EqualFold(r.SID, o.SID)
	default:
		return r.ID == o.ID && r.Name == o.Name
	}
}

// epoch is the ledger a local generation came from.
func (r Ref) epoch() (string, uint64, bool) {
	epoch, n, ok := strings.Cut(r.Generation, ".")
	value, err := strconv.ParseUint(n, 10, 64)
	return epoch, value, ok && err == nil
}

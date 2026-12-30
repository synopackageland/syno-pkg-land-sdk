package dsm

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDirectorySearchRefusesInvalidQueriesBeforeDSM(t *testing.T) {
	for name, q := range map[string]DirectoryQuery{
		"kind":          {Kind: "person", Text: "al"},
		"empty":         {Kind: PrincipalUser, Text: ""},
		"long":          {Kind: PrincipalUser, Text: strings.Repeat("a", MaxDirectoryQueryBytes+1)},
		"control":       {Kind: PrincipalUser, Text: "a\nb"},
		"delete":        {Kind: PrincipalUser, Text: "a\x7f"},
		"utf8":          {Kind: PrincipalUser, Text: "a\xff"},
		"limit high":    {Kind: PrincipalUser, Text: "al", Limit: MaxDirectoryResults + 1},
		"limit low":     {Kind: PrincipalUser, Text: "al", Limit: -1},
		"source":        {Kind: PrincipalGroup, Text: "al", Sources: []AccountSource{"nis"}},
		"source repeat": {Kind: PrincipalGroup, Text: "al", Sources: []AccountSource{AccountSourceLocal, AccountSourceLocal}},
	} {
		if _, err := SearchDirectory(context.Background(), q); !errors.Is(err, ErrDirectoryQuery) {
			t.Errorf("%s: %v", name, err)
		}
	}
	sources, limit, err := checkDirectoryQuery(DirectoryQuery{Kind: PrincipalUser, Text: "ü", Sources: []AccountSource{AccountSourceLDAP, AccountSourceLocal}})
	if err != nil || strings.Join(sources, ",") != "local,ldap" || limit != MaxDirectoryResults {
		t.Fatal(sources, limit, err)
	}
}

func TestParseDirectoryResult(t *testing.T) {
	out := `{"total":4,"collected":3,"display_names":true,"entries":[` +
		`{"name":"alice","id":1026,"source":"local","display":"Alice Chen","sid":null,"disabled":false,"members":null},` +
		`{"name":"oddexp","id":1032,"source":"local","display":"Odd","sid":null,"disabled":null,"members":null}]}`
	p, err := parseDirectoryResult([]byte(out), PrincipalUser, AccountSourceLocal, 25)
	if err != nil || len(p.entries) != 2 || p.total != 4 || p.collected != 3 || !p.displayNames {
		t.Fatalf("%+v %v", p, err)
	}
	if a := p.entries[0]; a.Kind != PrincipalUser || a.Name != "alice" || a.ID != 1026 || a.Source != AccountSourceLocal ||
		a.DisplayName != "Alice Chen" || a.SID != "" || a.Disabled == nil || *a.Disabled || a.Members != nil {
		t.Fatalf("alice %+v", a)
	}
	if odd := p.entries[1]; odd.Disabled != nil {
		t.Fatalf("a failed expiry check is unknown: %+v", odd)
	}
	domain := `{"total":1,"collected":1,"display_names":false,"entries":[{"name":"EXAMPLE\\plain","id":2969567734,"source":"domain","display":"plain","sid":"S-1-5-21-1-2-3-1146","disabled":null,"members":null}]}`
	if p, err := parseDirectoryResult([]byte(domain), PrincipalUser, AccountSourceDomain, 25); err != nil || len(p.entries) != 1 ||
		p.entries[0].DisplayName != "" || p.entries[0].SID != "S-1-5-21-1-2-3-1146" {
		t.Fatalf("an account name is not a display name: %+v %v", p, err)
	}
	groups := `{"total":2,"collected":2,"display_names":false,"entries":[{"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":3}]}`
	if g, err := parseDirectoryResult([]byte(groups), PrincipalGroup, AccountSourceLocal, 25); err != nil || len(g.entries) != 1 ||
		g.entries[0].Members == nil || *g.entries[0].Members != 3 || g.entries[0].Kind != PrincipalGroup {
		t.Fatalf("%+v %v", g, err)
	}

	envelope := func(entries string) string {
		return `{"total":1,"collected":1,"display_names":false,"entries":[` + entries + `]}`
	}
	for name, tc := range map[string]struct {
		out    string
		kind   PrincipalKind
		source AccountSource
		limit  int
	}{
		"unknown field":         {`{"total":0,"collected":0,"display_names":false,"entries":[],"email":1}`, PrincipalUser, AccountSourceLocal, 25},
		"no display_names":      {`{"total":0,"collected":0,"entries":[]}`, PrincipalUser, AccountSourceLocal, 25},
		"trailing":              {envelope("") + "{}", PrincipalUser, AccountSourceLocal, 25},
		"over window":           {`{"total":300,"collected":300,"display_names":false,"entries":[]}`, PrincipalUser, AccountSourceLocal, 2},
		"over limit":            {`{"total":3,"collected":3,"display_names":false,"entries":[{},{},{}]}`, PrincipalUser, AccountSourceLocal, 2},
		"total below":           {`{"total":0,"collected":1,"display_names":false,"entries":[]}`, PrincipalUser, AccountSourceLocal, 25},
		"more than counted":     {`{"total":1,"collected":0,"display_names":false,"entries":[{}]}`, PrincipalUser, AccountSourceLocal, 25},
		"display names, domain": {`{"total":0,"collected":0,"display_names":true,"entries":[]}`, PrincipalUser, AccountSourceDomain, 25},
		"display names, group":  {`{"total":0,"collected":0,"display_names":true,"entries":[]}`, PrincipalGroup, AccountSourceLocal, 25},
	} {
		if _, err := parseDirectoryResult([]byte(tc.out), tc.kind, tc.source, tc.limit); !errors.Is(err, ErrDirectoryUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// One odd entry is left out and counted; it never fails the source.
	local := `"name":"alice","id":1026,"source":"local","display":"","sid":null,"disabled":false,"members":null`
	for name, tc := range map[string]struct {
		entry  string
		kind   PrincipalKind
		source AccountSource
	}{
		"unknown field":      {`{` + local + `,"email":"a@example.test"}`, PrincipalUser, AccountSourceLocal},
		"missing field":      {`{"name":"alice","id":1026,"source":"local","sid":null,"disabled":false,"members":null}`, PrincipalUser, AccountSourceLocal},
		"other source":       {`{` + local + `}`, PrincipalUser, AccountSourceDomain},
		"system uid":         {`{` + strings.Replace(local, "1026", "999", 1) + `}`, PrincipalUser, AccountSourceLocal},
		"sid on local":       {`{` + strings.Replace(local, `"sid":null`, `"sid":"S-1-5-21-1-2-3-4"`, 1) + `}`, PrincipalUser, AccountSourceLocal},
		"domain no sid":      {`{"name":"EXAMPLE\\dave","id":2969567732,"source":"domain","display":"","sid":null,"disabled":null,"members":null}`, PrincipalUser, AccountSourceDomain},
		"domain bad sid":     {`{"name":"EXAMPLE\\dave","id":2969567732,"source":"domain","display":"","sid":"S-1-5-x","disabled":null,"members":null}`, PrincipalUser, AccountSourceDomain},
		"domain unqualified": {`{"name":"dave","id":2969567732,"source":"domain","display":"","sid":"S-1-5-21-1","disabled":null,"members":null}`, PrincipalUser, AccountSourceDomain},
		"domain disabled":    {`{"name":"EXAMPLE\\dave","id":2969567732,"source":"domain","display":"","sid":"S-1-5-21-1","disabled":false,"members":null}`, PrincipalUser, AccountSourceDomain},
		"ldap disabled":      {`{"name":"erin","id":50001,"source":"ldap","display":"","sid":null,"disabled":false,"members":null}`, PrincipalUser, AccountSourceLDAP},
		"user members":       {`{` + strings.Replace(local, `"members":null`, `"members":2`, 1) + `}`, PrincipalUser, AccountSourceLocal},
		"group disabled":     {`{"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":true,"members":1}`, PrincipalGroup, AccountSourceLocal},
		"group display":      {`{"name":"staff","id":1001,"source":"local","display":"Staff","sid":null,"disabled":null,"members":1}`, PrincipalGroup, AccountSourceLocal},
		"local no count":     {`{"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":null}`, PrincipalGroup, AccountSourceLocal},
		"domain count":       {`{"name":"EXAMPLE\\team","id":7,"source":"domain","display":"","sid":"S-1-5-21-1","disabled":null,"members":4}`, PrincipalGroup, AccountSourceDomain},
		"negative count":     {`{"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":-1}`, PrincipalGroup, AccountSourceLocal},
		"control in name":    {`{` + strings.Replace(local, `"alice"`, `"al\u0007ice"`, 1) + `}`, PrincipalUser, AccountSourceLocal},
		"long name":          {`{` + strings.Replace(local, `"alice"`, `"`+strings.Repeat("a", maxDirectoryName+1)+`"`, 1) + `}`, PrincipalUser, AccountSourceLocal},
		"invalid id":         {`{` + strings.Replace(local, "1026", "4294967295", 1) + `}`, PrincipalUser, AccountSourceLocal},
		"not utf8":           {`{` + strings.Replace(local, "alice", "al\xffice", 1) + `}`, PrincipalUser, AccountSourceLocal},
		"not an object":      {`"alice"`, PrincipalUser, AccountSourceLocal},
	} {
		p, err := parseDirectoryResult([]byte(envelope(tc.entry)), tc.kind, tc.source, 25)
		if err != nil || len(p.entries) != 0 || p.collected != 1 {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
}

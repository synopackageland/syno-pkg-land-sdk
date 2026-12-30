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

const directoryFixtureJSON = `{"total":8,"collected":7,"entries":[` +
	`{"name":"alice","id":1026,"source":"local","display":"Alice Example","sid":null,"disabled":false,"members":null},` +
	`{"name":"carol","id":1028,"source":"local","display":"Carol","sid":null,"disabled":true,"members":null},` +
	`{"name":"EXAMPLE\\dave","id":2969567732,"source":"domain","display":"Dave Example","sid":"S-1-5-21-1-2-3-1145","disabled":null,"members":null},` +
	`{"name":"EXAMPLE\\plain","id":2969567734,"source":"domain","display":"plain","sid":"S-1-5-21-1-2-3-1146","disabled":null,"members":null},` +
	`{"name":"erin","id":50001,"source":"ldap","display":"Erin","sid":null,"disabled":null,"members":null}]}` + "\n"

func checkDirectoryFixtureUsers(t *testing.T, r DirectoryResult) {
	t.Helper()
	if len(r.Entries) != 5 || !r.More || r.Omitted != 2 {
		t.Fatalf("%+v", r)
	}
	alice, carol, dave, plain, erin := r.Entries[0], r.Entries[1], r.Entries[2], r.Entries[3], r.Entries[4]
	if alice.Kind != PrincipalUser || alice.Name != "alice" || alice.ID != 1026 || alice.Source != AccountSourceLocal ||
		alice.DisplayName != "Alice Example" || alice.SID != "" || alice.Disabled == nil || *alice.Disabled || alice.Members != nil {
		t.Fatalf("alice %+v", alice)
	}
	if carol.Disabled == nil || !*carol.Disabled {
		t.Fatalf("carol %+v", carol)
	}
	if dave.Source != AccountSourceDomain || dave.SID != "S-1-5-21-1-2-3-1145" || dave.DisplayName != "Dave Example" || dave.Disabled != nil {
		t.Fatalf("dave %+v", dave)
	}
	if plain.DisplayName != "" {
		t.Fatalf("an account name is not a display name: %+v", plain)
	}
	if erin.Source != AccountSourceLDAP || erin.Disabled != nil || erin.SID != "" {
		t.Fatalf("erin %+v", erin)
	}
}

func TestParseDirectoryResult(t *testing.T) {
	all := []string{"local", "domain", "ldap"}
	r, err := parseDirectoryResult([]byte(directoryFixtureJSON), PrincipalUser, all, 25)
	if err != nil {
		t.Fatal(err)
	}
	checkDirectoryFixtureUsers(t, r)
	groups := `{"total":3,"collected":3,"entries":[{"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":3},` +
		`{"name":"EXAMPLE\\team","id":2969567800,"source":"domain","display":"","sid":"S-1-5-21-1-2-3-1147","disabled":null,"members":null}]}`
	g, err := parseDirectoryResult([]byte(groups), PrincipalGroup, all, 25)
	if err != nil || len(g.Entries) != 2 || g.More || g.Omitted != 1 || g.Entries[0].Members == nil || *g.Entries[0].Members != 3 ||
		g.Entries[1].Members != nil || g.Entries[1].SID == "" || g.Entries[1].Kind != PrincipalGroup {
		t.Fatalf("%+v %v", g, err)
	}
	user := func(fields string) string {
		return `{"total":1,"collected":1,"entries":[{` + fields + `}]}`
	}
	local := `"name":"alice","id":1026,"source":"local","display":"","sid":null,"disabled":false,"members":null`
	if _, err := parseDirectoryResult([]byte(user(local)), PrincipalUser, all, 25); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		out     string
		kind    PrincipalKind
		sources []string
		limit   int
	}{
		"unknown field":      {user(local + `,"email":"a@example.test"`), PrincipalUser, all, 25},
		"missing field":      {user(`"name":"alice","id":1026,"source":"local","sid":null,"disabled":false,"members":null`), PrincipalUser, all, 1},
		"trailing":           {user(local) + "{}", PrincipalUser, all, 25},
		"over limit":         {`{"total":3,"collected":3,"entries":[]}`, PrincipalUser, all, 2},
		"total below":        {`{"total":0,"collected":1,"entries":[]}`, PrincipalUser, all, 25},
		"more than counted":  {`{"total":1,"collected":0,"entries":[{` + local + `}]}`, PrincipalUser, all, 25},
		"source not asked":   {user(local), PrincipalUser, []string{"domain"}, 25},
		"system uid":         {user(strings.Replace(local, "1026", "999", 1)), PrincipalUser, all, 25},
		"sid on local":       {user(strings.Replace(local, `"sid":null`, `"sid":"S-1-5-21-1-2-3-4"`, 1)), PrincipalUser, all, 25},
		"domain no sid":      {user(`"name":"EXAMPLE\\dave","id":2969567732,"source":"domain","display":"","sid":null,"disabled":null,"members":null`), PrincipalUser, all, 25},
		"domain bad sid":     {user(`"name":"EXAMPLE\\dave","id":2969567732,"source":"domain","display":"","sid":"S-1-5-x","disabled":null,"members":null`), PrincipalUser, all, 25},
		"domain unqualified": {user(`"name":"dave","id":2969567732,"source":"domain","display":"","sid":"S-1-5-21-1","disabled":null,"members":null`), PrincipalUser, all, 25},
		"user members":       {user(strings.Replace(local, `"members":null`, `"members":2`, 1)), PrincipalUser, all, 25},
		"ldap disabled":      {user(`"name":"erin","id":50001,"source":"ldap","display":"","sid":null,"disabled":false,"members":null`), PrincipalUser, all, 25},
		"domain disabled":    {user(`"name":"EXAMPLE\\dave","id":2969567732,"source":"domain","display":"","sid":"S-1-5-21-1","disabled":false,"members":null`), PrincipalUser, all, 25},
		"local unknown":      {user(strings.Replace(local, `"disabled":false`, `"disabled":null`, 1)), PrincipalUser, all, 25},
		"group disabled":     {user(`"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":true,"members":1`), PrincipalGroup, all, 25},
		"group display":      {user(`"name":"staff","id":1001,"source":"local","display":"Staff","sid":null,"disabled":null,"members":1`), PrincipalGroup, all, 25},
		"local no count":     {user(`"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":null`), PrincipalGroup, all, 25},
		"domain count":       {user(`"name":"EXAMPLE\\team","id":7,"source":"domain","display":"","sid":"S-1-5-21-1","disabled":null,"members":4`), PrincipalGroup, all, 25},
		"negative count":     {user(`"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":-1`), PrincipalGroup, all, 25},
		"control in name":    {user(strings.Replace(local, `"alice"`, `"al\u0007ice"`, 1)), PrincipalUser, all, 25},
		"invalid id":         {user(strings.Replace(local, "1026", "4294967295", 1)), PrincipalUser, all, 25},
		"not utf8":           {user(strings.Replace(local, "alice", "al\xffice", 1)), PrincipalUser, all, 25},
	} {
		if _, err := parseDirectoryResult([]byte(tc.out), tc.kind, tc.sources, tc.limit); !errors.Is(err, ErrDirectoryUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

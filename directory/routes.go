package directory

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/dsm"
)

// SearchMethod is the frontend's search route.
const SearchMethod = "nas.directory.search"

// Routes is the frontend's search route, for the App's api server.
func (s *Service) Routes() []api.Route {
	if s == nil {
		return nil
	}
	return []api.Route{api.HandleRequest(SearchMethod, s.handleSearch)}
}

// Option is one search result for the frontend, the shape of the UI kit's
// PeopleOption: key is the Ref's String.
type Option struct {
	Key         string            `json:"key"`
	Kind        dsm.PrincipalKind `json:"kind"`
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName,omitempty"`
	Source      dsm.AccountSource `json:"source"`
	Disabled    *bool             `json:"disabled,omitempty"`
	Members     *int              `json:"members,omitempty"`
	Access      Access            `json:"access,omitempty"`
}

// SearchAnswer is the route's result: the UI kit's { options, truncated },
// plus the sources that did not answer and whether display names were
// matched per source.
type SearchAnswer struct {
	Options      []Option                   `json:"options"`
	Truncated    bool                       `json:"truncated"`
	Unsearched   []dsm.AccountSource        `json:"unsearched"`
	DisplayNames map[dsm.AccountSource]bool `json:"displayNames"`
}

type searchParams struct {
	Query   string              `json:"query"`
	Exact   bool                `json:"exact"`
	Kinds   []dsm.PrincipalKind `json:"kinds"`
	Sources []dsm.AccountSource `json:"sources"`
	Limit   int                 `json:"limit"`
	Access  bool                `json:"access"`
}

func (s *Service) handleSearch(ctx context.Context, c api.Caller, r *http.Request, raw json.RawMessage) (any, error) {
	var p searchParams
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF {
		return nil, api.BadRequest("invalid directory search")
	}
	addr, err := api.ClientAddress(r)
	if err != nil {
		return nil, err
	}
	result, err := s.Search(ctx, c, addr, SearchQuery{Text: p.Query, Exact: p.Exact, Kinds: p.Kinds, Sources: p.Sources, Limit: p.Limit, Access: p.Access})
	if err != nil {
		return nil, err
	}
	return Answer(result), nil
}

// Answer converts a SearchResult to the frontend's shape.
func Answer(result SearchResult) SearchAnswer {
	answer := SearchAnswer{Options: make([]Option, 0, len(result.Entries)), Truncated: result.Truncated,
		Unsearched: append([]dsm.AccountSource{}, result.Unsearched...), DisplayNames: map[dsm.AccountSource]bool{}}
	for source, v := range result.DisplayNames {
		answer.DisplayNames[source] = v
	}
	for _, e := range result.Entries {
		o := Option{Key: e.Ref.String(), Kind: e.Ref.Kind, Name: e.Ref.Name, DisplayName: e.DisplayName, Source: e.Ref.Source, Members: e.Members, Access: e.Access}
		if e.Ref.Kind == dsm.PrincipalUser {
			o.Disabled = e.Disabled
		}
		answer.Options = append(answer.Options, o)
	}
	return answer
}

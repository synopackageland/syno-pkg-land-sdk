package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const onBehalfValue = `{"via":"controller","actor":"alice","ref":"op_123"}`

func withOnBehalf(value string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Add(OnBehalfHeader, value) }
}

// onBehalfRoutes records the Caller each call saw.
func onBehalfRoutes(seen *[]Caller) []Route {
	h := func(_ context.Context, c Caller, _ json.RawMessage) (any, error) {
		*seen = append(*seen, c)
		o, ok := c.OnBehalf()
		return map[string]any{"user": c.User(), "admin": c.Admin(), "on_behalf": ok, "text": o.String()}, nil
	}
	return []Route{Handle("demo.user", h), Handle("demo.admin", h), Handle("demo.ping", h)}
}

func TestOnBehalfIsRecordedForAnAdministrator(t *testing.T) {
	var seen []Caller
	srv := newTestServer(t, &fakeAuth{user: "admin", admin: true}, onBehalfRoutes(&seen)...)
	o, rec := observed(t, srv, `{"method":"demo.admin","params":{}}`, withOnBehalf(onBehalfValue))
	if !strings.Contains(rec.Body.String(), `"text":"via controller, confirmed by alice, ref op_123"`) {
		t.Fatalf("handler did not see the attribution: %s", rec.Body)
	}
	got, ok := seen[0].OnBehalf()
	if !ok || got != (OnBehalf{Via: "controller", Actor: "alice", Ref: "op_123"}) {
		t.Fatalf("Caller.OnBehalf = %+v %v", got, ok)
	}
	// The administrator's own session stays the identity: nothing changes who calls.
	if seen[0].User() != "admin" || !seen[0].Admin() {
		t.Fatalf("caller changed: %q admin=%v", seen[0].User(), seen[0].Admin())
	}
	if o.OnBehalf == nil || *o.OnBehalf != got || o.User != "admin" {
		t.Fatalf("Outcome = %+v", o)
	}
	if f := got.Fields(); f["on_behalf_via"] != "controller" || f["on_behalf_actor"] != "alice" || f["on_behalf_ref"] != "op_123" {
		t.Fatalf("Fields = %v", f)
	}
}

func TestOnBehalfIsIgnoredForOtherCallers(t *testing.T) {
	var seen []Caller
	srv := newTestServer(t, &fakeAuth{user: "bob"}, onBehalfRoutes(&seen)...)
	// Not parsed for a non-administrator: even a malformed value is ignored.
	for _, value := range []string{onBehalfValue, `not json`} {
		o, rec := observed(t, srv, `{"method":"demo.user","params":{}}`, withOnBehalf(value))
		if !strings.Contains(rec.Body.String(), `"on_behalf":false`) || o.OnBehalf != nil || o.Code != "" {
			t.Fatalf("%q: %s %+v", value, rec.Body, o)
		}
	}
	// A public route has no verified caller to attribute.
	var public []Caller
	pub := newTestServer(t, &fakeAuth{user: "admin", admin: true}, onBehalfRoutes(&public)...)
	_, env := post(t, pub, `{"method":"demo.ping","params":{}}`, withOnBehalf(onBehalfValue))
	if _, ok := public[0].OnBehalf(); !env.Success || ok {
		t.Fatal("public call carried an attribution")
	}
	// Without the header nothing is recorded.
	if _, ok := seen[0].OnBehalf(); ok {
		t.Fatal("non-administrator carried an attribution")
	}
	var zero Caller
	if _, ok := zero.OnBehalf(); ok {
		t.Fatal("zero Caller carried an attribution")
	}
}

func TestOnBehalfNeverChangesPermissions(t *testing.T) {
	var seen []Caller
	srv := newTestServer(t, &fakeAuth{user: "bob"}, onBehalfRoutes(&seen)...)
	// An attribution naming an administrator does not open an admin route.
	_, env := post(t, srv, `{"method":"demo.admin","params":{}}`, withOnBehalf(`{"via":"controller","actor":"admin"}`))
	if env.Error == nil || env.Error.Code != "admin_required" || len(seen) != 0 {
		t.Fatalf("non-administrator reached an admin route: %+v", env)
	}
	// And an administrator stays the administrator, with or without one.
	admin := newTestServer(t, &fakeAuth{user: "admin", admin: true}, onBehalfRoutes(&seen)...)
	_, env = post(t, admin, `{"method":"demo.admin","params":{}}`, withOnBehalf(`{"via":"controller","actor":"bob"}`))
	if !env.Success || seen[0].User() != "admin" || !seen[0].Admin() {
		t.Fatalf("%+v %q", env, seen[0].User())
	}
}

func TestMalformedOnBehalfRefusesAnAdministratorsRequest(t *testing.T) {
	cases := map[string][]string{
		"not json":         {`via=controller`},
		"array":            {`["controller","alice"]`},
		"missing actor":    {`{"via":"controller"}`},
		"missing via":      {`{"actor":"alice"}`},
		"unknown member":   {`{"via":"controller","actor":"alice","role":"admin"}`},
		"case variant":     {`{"VIA":"controller","actor":"alice"}`},
		"repeated member":  {`{"via":"controller","actor":"alice","actor":"bob"}`},
		"non-string":       {`{"via":"controller","actor":7}`},
		"uppercase via":    {`{"via":"Controller","actor":"alice"}`},
		"control in actor": {`{"via":"controller","actor":"ali\nce"}`},
		"bidi in actor":    {`{"via":"controller","actor":"ali‮ce"}`},
		"padded actor":     {`{"via":"controller","actor":" alice"}`},
		"long actor":       {`{"via":"controller","actor":"` + strings.Repeat("a", 129) + `"}`},
		"bad ref":          {`{"via":"controller","actor":"alice","ref":"op 1"}`},
		"empty ref":        {`{"via":"controller","actor":"alice","ref":""}`},
		"trailing data":    {onBehalfValue + `{}`},
		"too long":         {`{"via":"controller","actor":"alice","ref":"` + strings.Repeat("a", 128) + `"}` + strings.Repeat(" ", MaxOnBehalfBytes)},
		"repeated header":  {onBehalfValue, onBehalfValue},
	}
	for name, values := range cases {
		t.Run(name, func(t *testing.T) {
			var seen []Caller
			srv := newTestServer(t, &fakeAuth{user: "admin", admin: true}, onBehalfRoutes(&seen)...)
			_, env := post(t, srv, `{"method":"demo.admin","params":{}}`, func(r *http.Request) {
				for _, v := range values {
					r.Header.Add(OnBehalfHeader, v)
				}
			})
			if env.Error == nil || env.Error.Code != "bad_request" || len(seen) != 0 {
				t.Fatalf("accepted %q: %+v", values, env)
			}
		})
	}
	if _, ok := ParseOnBehalf(`{"actor":"Ålice Example","via":"x"}`); !ok {
		t.Fatal("refused a valid attribution without ref")
	}
}

func TestOnBehalfReachesBatchCalls(t *testing.T) {
	var seen []Caller
	srv := newTestServer(t, &fakeAuth{user: "admin", admin: true}, onBehalfRoutes(&seen)...)
	o, _ := observed(t, srv, `{"v":1,"calls":[{"method":"demo.admin","params":{}},{"method":"demo.user","params":{}}]}`, withOnBehalf(onBehalfValue))
	for _, c := range seen {
		if got, ok := c.OnBehalf(); !ok || got.Actor != "alice" {
			t.Fatalf("batch call without attribution: %+v", c)
		}
	}
	if len(seen) != 2 || o.OnBehalf == nil {
		t.Fatalf("%d calls, outcome %+v", len(seen), o)
	}
}

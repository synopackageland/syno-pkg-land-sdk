package api

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// OnBehalfHeader names who confirmed an administrator's call made through
// another system, for the App's audit only. Its value is one JSON object,
// {"via":"…","actor":"…","ref":"…"}; see OnBehalf.
const OnBehalfHeader = "X-Synopkgland-On-Behalf"

// MaxOnBehalfBytes bounds the OnBehalfHeader value.
const MaxOnBehalfBytes = 512

// OnBehalf is the audit attribution of a call an administrator's DSM session
// made for someone else: Via names the system that sent it (for example
// "controller"), Actor the person who confirmed it there, Ref that system's
// reference for the action (an operation or ticket ID).
//
// It is display and audit data only. The SDK accepts it only on a request it
// authenticated as a DSM administrator and never uses it for any decision:
// permissions, entry rules, ownership and the Caller's User stay those of the
// administrator's session. Actor is not verified by the SDK; it is what the
// administrator's system says.
type OnBehalf struct {
	Via   string `json:"via"`
	Actor string `json:"actor"`
	Ref   string `json:"ref,omitempty"`
}

var (
	onBehalfVia = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	onBehalfRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
)

// String is a one-line audit text: "via controller, confirmed by alice, ref op_123".
func (o OnBehalf) String() string {
	s := "via " + o.Via + ", confirmed by " + o.Actor
	if o.Ref != "" {
		s += ", ref " + o.Ref
	}
	return s
}

// Fields returns the attribution as audit fields: on_behalf_via,
// on_behalf_actor and, when set, on_behalf_ref.
func (o OnBehalf) Fields() map[string]any {
	fields := map[string]any{"on_behalf_via": o.Via, "on_behalf_actor": o.Actor}
	if o.Ref != "" {
		fields["on_behalf_ref"] = o.Ref
	}
	return fields
}

func validActor(s string) bool {
	if s == "" || len(s) > 128 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == utf8.RuneError || unicode.Is(unicode.Bidi_Control, r) {
			return false
		}
	}
	return s == strings.TrimSpace(s)
}

// ParseOnBehalf validates an OnBehalfHeader value: at most MaxOnBehalfBytes,
// one JSON object with no other members, via a lowercase token of up to 32
// characters, actor 1 to 128 bytes of printable UTF-8 without surrounding
// space, and ref, when present, up to 128 characters of [A-Za-z0-9._:-].
func ParseOnBehalf(value string) (OnBehalf, bool) {
	var o OnBehalf
	if value == "" || len(value) > MaxOnBehalfBytes || !utf8.ValidString(value) {
		return o, false
	}
	// Walk the tokens: names must be exact and unique, values strings, and
	// nothing may follow the object.
	d := json.NewDecoder(strings.NewReader(value))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return o, false
	}
	seen := map[string]bool{}
	for d.More() {
		t, err := d.Token()
		name, _ := t.(string)
		if err != nil || seen[name] {
			return OnBehalf{}, false
		}
		seen[name] = true
		t, err = d.Token()
		text, isString := t.(string)
		if err != nil || !isString {
			return OnBehalf{}, false
		}
		switch name {
		case "via":
			o.Via = text
		case "actor":
			o.Actor = text
		case "ref":
			o.Ref = text
		default:
			return OnBehalf{}, false
		}
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return OnBehalf{}, false
	}
	if _, err := d.Token(); err != io.EOF {
		return OnBehalf{}, false
	}
	if !onBehalfVia.MatchString(o.Via) || !validActor(o.Actor) || (seen["ref"] && !onBehalfRef.MatchString(o.Ref)) {
		return OnBehalf{}, false
	}
	return o, true
}

var invalidOnBehalf = BadRequest("invalid " + OnBehalfHeader + " header")

// onBehalfOf reads the header of a request authenticated as identity. A
// non-administrator's header is ignored and never parsed; an administrator's
// malformed or repeated header refuses the request.
func onBehalfOf(r *http.Request, identity Identity) (*OnBehalf, *Error) {
	values := r.Header.Values(OnBehalfHeader)
	if len(values) == 0 || !identity.Admin {
		return nil, nil
	}
	if len(values) > 1 {
		return nil, invalidOnBehalf
	}
	o, ok := ParseOnBehalf(values[0])
	if !ok {
		return nil, invalidOnBehalf
	}
	return &o, nil
}

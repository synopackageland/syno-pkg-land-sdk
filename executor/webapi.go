package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/synopackageland/syno-pkg-land-sdk/executor/internal/budget"
	"github.com/synopackageland/syno-pkg-land-sdk/executor/internal/wirelimits"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// maxWebAPIParams bounds the params object as encoded for synowebapi (no
// HTML escaping). Each param travels as one `key=value` argv string, and Linux
// refuses a single argv string over MAX_ARG_STRLEN (32 pages = 131072 bytes,
// NUL included). For `{"k":v}` the argument plus NUL is two bytes shorter than
// the object, so an object of at most 128 KiB always fits; a larger one could
// fail exec. Request frames for webapi.call grow by the same amount.
const maxWebAPIParams = 128 << 10
const maxWebAPIRequest = maxRequest + maxWebAPIParams
const maxWebAPIReply = wirelimits.MaxWebAPIReply
const webAPITimeout = budget.Operation

var webAPIName = regexp.MustCompile(`^SYNO\.[A-Za-z][A-Za-z0-9]*(\.[A-Za-z][A-Za-z0-9]*)*$`)
var webAPIMethod = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
var webAPIParam = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

func validWebAPINames(api, method string) bool {
	return webAPIName.MatchString(api) && webAPIMethod.MatchString(method)
}
func profileDigest(p WebAPIProfile) string { b, _ := json.Marshal(p); return hashBytes(b) }
func (p WebAPIProfile) allows(api, method string, version int) bool {
	if !validWebAPINames(api, method) {
		return false
	}
	for _, v := range p.APIs[api][method] {
		if v == version {
			return true
		}
	}
	return false
}
func validWebAPIProfiles(p Policy) bool {
	if len(p.WebAPI) > 32 || (len(p.WebAPI) > 0) != contains(p.Operations, "webapi.call") {
		return false
	}
	if len(p.WebAPI) > 0 && !contains(p.Operations, "delegate.create") {
		return false
	}
	total := 0
	for name, profile := range p.WebAPI {
		if profile.RawMaxBytes < 0 || profile.RawMaxBytes > maxWebAPIRaw {
			return false
		}
		if !destinationRE.MatchString(name) || name == "home" || strings.TrimSpace(profile.Purpose) == "" || len(profile.Purpose) > 1024 || strings.ContainsFunc(profile.Purpose, unicode.IsControl) || len(profile.APIs) == 0 {
			return false
		}
		for api, methods := range profile.APIs {
			if len(methods) == 0 {
				return false
			}
			for method, versions := range methods {
				if !validWebAPINames(api, method) || len(versions) == 0 {
					return false
				}
				seen := map[int]bool{}
				for _, v := range versions {
					total++
					if v < 1 || v > 65535 || seen[v] || total > 256 {
						return false
					}
					seen[v] = true
				}
			}
		}
	}
	return true
}
func isWebGrant(d Delegation) bool {
	return len(d.Ops) == 1 && d.Ops[0] == "webapi.call" && d.WebAPIProfileDigest != ""
}

// webGrantMatches reports whether a WebAPI grant can still act; each call
// also needs its tuple effective and consented.
func (e *Executor) webGrantMatches(d Delegation) bool {
	return isWebGrant(d) && contains(e.Policy.Operations, "webapi.call")
}

// pendingTuple answers the pending entry of a declared WebAPI tuple, or nil.
func (e *Executor) pendingTuple(profile, api, method string, version int) *PendingEntry {
	return e.pending(func(p PendingEntry) bool {
		return p.Kind == "webapi" && p.Profile == profile && (api == "" || (p.API == api && p.Method == method && p.Version == version))
	})
}

// fillGrantTuples records, for WebAPI grants made before grants recorded
// tuples, the tuples of the approved profile they were pinned to.
func fillGrantTuples(store *Store, approved Policy) error {
	grants, err := store.List()
	if err != nil {
		return err
	}
	for _, d := range grants {
		p, ok := approved.WebAPI[d.Scope]
		if !isWebGrant(d) || len(d.WebAPITuples) > 0 || !ok || d.WebAPIProfileDigest != profileDigest(p) {
			continue
		}
		d.WebAPITuples = profileTupleKeys(d.Scope, p)
		if err := store.Put(d); err != nil {
			return err
		}
	}
	return nil
}

func (e *Executor) createWebAPI(ctx context.Context, auth Auth, p Params, keys map[string]json.RawMessage) Response {
	long := p.Lifetime == "until-revoked"
	if len(p.Ops) != 1 || p.Ops[0] != "webapi.call" || p.Path != "" || p.DestinationKey != "" ||
		(long && (p.Job != "" || p.TTL != 0)) || (!long && (p.Lifetime != "" || !tokenRE.MatchString(p.Job) || p.TTL < 1 || p.TTL > 86400*30)) {
		return deny("INVALID_REQUEST")
	}
	for _, k := range []string{"path", "destination"} {
		if _, ok := keys[k]; ok {
			return deny("INVALID_REQUEST")
		}
	}
	if long {
		for _, k := range []string{"job_id", "ttl_seconds"} {
			if _, ok := keys[k]; ok {
				return deny("INVALID_REQUEST")
			}
		}
	}
	profile, ok := e.Policy.WebAPI[p.Scope]
	if !ok {
		if pending := e.pendingTuple(p.Scope, "", "", 0); pending != nil {
			return pendingDeny(pending)
		}
	}
	if !ok || !contains(e.Policy.Operations, "webapi.call") {
		return deny("POLICY_DENIED")
	}
	s, code := e.verified(ctx, auth)
	if code != "" {
		return deny(code)
	}
	s, code = e.privileged(ctx, s, s.Username, s.UID, false)
	if code != "" {
		return deny(code)
	}
	id := make([]byte, 32)
	if _, err := rand.Read(id); err != nil {
		return deny("INTERNAL")
	}
	d := Delegation{ID: hex.EncodeToString(id), Package: e.Policy.Package, Subject: s, Ops: p.Ops, Scope: p.Scope, Job: p.Job, Lifetime: p.Lifetime, WebAPIProfileDigest: profileDigest(profile), WebAPITuples: profileTupleKeys(p.Scope, profile)}
	d.ClientAddr, _ = clientAddress(ctx)
	if !long {
		d.Expires = e.Now().UTC().Add(time.Duration(p.TTL) * time.Second)
	}
	e.commitMu.Lock()
	defer e.commitMu.Unlock()
	disabled, err := e.Store.Disabled()
	if err != nil {
		return deny("STORAGE_ERROR")
	}
	if disabled {
		return deny("disabled")
	}
	// Consenting again keeps the user's active until-revoked grant of the
	// profile and renews its tuples.
	if long {
		grants, err := e.Store.List()
		if err != nil {
			return deny("STORAGE_ERROR")
		}
		for _, prior := range grants {
			if prior.Package == d.Package && sameIdentity(prior.Subject, s) && prior.Scope == d.Scope && prior.Lifetime == d.Lifetime && !prior.Revoked && e.webGrantMatches(prior) {
				prior.ClientAddr, prior.WebAPIProfileDigest, prior.WebAPITuples = d.ClientAddr, d.WebAPIProfileDigest, d.WebAPITuples
				if e.Store.Put(prior) != nil {
					return deny("STORAGE_ERROR")
				}
				return success(publicDelegation(prior))
			}
		}
	}
	if e.auditLocked(s, "delegate.create", d.ID, d.Scope, "admitting") != nil || e.Store.Put(d) != nil {
		return deny("STORAGE_ERROR")
	}
	return success(publicDelegation(d))
}

type webAPIRequest struct {
	ID           string          `json:"delegation_id"`
	Job          string          `json:"job_id,omitempty"`
	API          string          `json:"api"`
	Method       string          `json:"method"`
	Version      int             `json:"version"`
	Params       json.RawMessage `json:"params"`
	ResponseType string          `json:"response_type,omitempty"`
	ExpectedSize *int64          `json:"expected_size,omitempty"`
}

func rawWebAPIRequest(raw json.RawMessage) bool {
	var p webAPIRequest
	return json.Unmarshal(raw, &p) == nil && p.ResponseType == "raw"
}

// Preserve canonical wire/auth keys while package API payloads may use mixed
// case property names. Duplicate keys at every depth are still refused.
func strictWebJSON(raw []byte, out any, allowed string) error {
	if !utf8.Valid(raw) || !json.Valid(raw) || uniqueValue(json.NewDecoder(bytes.NewReader(raw)), false, false) != nil {
		return errors.New("WebAPI JSON")
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil || keys == nil {
		return errors.New("WebAPI object")
	}
	for key := range keys {
		if !contains(strings.Fields(allowed), key) {
			return errors.New("WebAPI key")
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("WebAPI decode")
	}
	return nil
}
func webAPIParams(raw json.RawMessage) (map[string]any, string) {
	if len(raw) > maxWebAPIParams {
		return nil, "REQUEST_TOO_LARGE"
	}
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, "INVALID_REQUEST"
	}
	var params map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&params) != nil || params == nil {
		return nil, "INVALID_REQUEST"
	}
	// Bound what synowebapi receives, not how the client chose to escape it.
	if canonical, err := webAPIJSON(params); err != nil || len(canonical) > maxWebAPIParams {
		return nil, "REQUEST_TOO_LARGE"
	}
	for k := range params {
		if !webAPIParam.MatchString(k) || strings.HasPrefix(k, "_") || webAPIControlParam(k) {
			return nil, "INVALID_REQUEST"
		}
	}
	return params, ""
}

// webAPIControlParam reports the only parameter names an App may not send.
// Every other name, including account, user, username, uid, password and
// token, is ordinary data for the approved API: the run-as identity is the
// runner argument, never a parameter. synowebapi matches its own argument
// keys exactly and case-insensitively, and a later duplicate replaces an
// earlier one, so an App value for these keys would replace the executor's.
func webAPIControlParam(key string) bool {
	switch strings.ToLower(key) {
	case "api", "method", "version":
		// synowebapi dispatch keys: a duplicate would call a tuple outside the approved profile.
		return true
	case "runner":
		// synowebapi run-as user: a duplicate would run the call as another DSM user or as root.
		return true
	case "outfile":
		// synowebapi writes the reply to this path as root; the executor sets it only for raw MIME.
		return true
	case "custom_event":
		// synowebapi argument key next to api/method/runner/outfile; never set by the executor.
		return true
	case "compound":
		// SYNO.Entry.Request runs each compound entry as its own API, outside the approved tuple.
		return true
	}
	return false
}

// webAPIJSON encodes WebAPI params without HTML escaping. json.Marshal turns
// each <, > and & into a six-byte \u escape; synowebapi decodes both forms to
// the same string (RFC 8259 section 7 requires escaping only '"', '\\' and
// control characters), so escaping only shrinks the usable HTML budget.
func webAPIJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

type webAPICaller interface {
	WebAPI(context.Context, string, string, string, int, map[string]any) (json.RawMessage, error)
}

func (e *Executor) callWebAPI(ctx context.Context, r Request) Response {
	var p webAPIRequest
	if strictJSON(r.Params, &p) != nil || !idRE.MatchString(p.ID) || (p.ResponseType != "" && p.ResponseType != "json" && p.ResponseType != "raw") {
		return deny("INVALID_REQUEST")
	}
	params, code := webAPIParams(p.Params)
	if code != "" {
		return deny(code)
	}
	e.commitMu.Lock()
	d, err := e.Store.Get(p.ID)
	e.commitMu.Unlock()
	if err != nil || d.Package != e.Policy.Package || d.Revoked || !e.webGrantMatches(d) || d.Job != p.Job || (d.Lifetime != "until-revoked" && !e.Now().Before(d.Expires)) {
		return deny("DELEGATION_DENIED")
	}
	if !e.Policy.WebAPI[d.Scope].allows(p.API, p.Method, p.Version) {
		if pending := e.pendingTuple(d.Scope, p.API, p.Method, p.Version); pending != nil {
			return pendingDeny(pending)
		}
		return deny("POLICY_DENIED")
	}
	if !contains(d.WebAPITuples, tupleKey(d.Scope, p.API, p.Method, p.Version, e.Policy.WebAPI[d.Scope])) {
		return deny("CONSENT_REQUIRED")
	}
	if p.ResponseType == "raw" && e.Policy.WebAPI[d.Scope].RawMaxBytes <= 0 {
		return deny("POLICY_DENIED")
	}
	if p.ExpectedSize != nil && (p.ResponseType != "raw" || *p.ExpectedSize < 0 || *p.ExpectedSize > e.Policy.WebAPI[d.Scope].RawMaxBytes) {
		return deny("INVALID_REQUEST")
	}
	if r.Auth.present() {
		caller, code := e.verified(ctx, r.Auth)
		if code != "" {
			return deny(code)
		}
		if caller.Username != d.Subject.Username || caller.UID != d.Subject.UID {
			return deny("DELEGATION_DENIED")
		}
	}
	ctx = withGrantAddress(ctx, r.Auth, d.ClientAddr)
	timeout := e.Policy.budgets().Duration("operation")
	if p.ResponseType == "raw" {
		timeout = e.Policy.budgets().Duration("operation")
		if p.ExpectedSize != nil {
			timeout = e.Policy.budgets().Duration("operation")
		}
		if d.Lifetime != "until-revoked" {
			timeout = min(timeout, d.Expires.Sub(e.Now()))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	s, code := e.eligible(ctx, d.Subject.Username, d.Subject.UID, false)
	if code != "" {
		return deny(code)
	}
	done, code := e.beginLegacy(d)
	if code != "" {
		return deny(code)
	}
	defer done()
	if p.ResponseType == "raw" {
		return e.callWebAPIRaw(ctx, s, d, p, params)
	}
	caller, ok := e.DSM.(webAPICaller)
	if !ok {
		return deny("WEBAPI_UNCERTAIN")
	}
	// Share the two bounded-output slots with raw transfers and root programs.
	if ctx.Value(webJSONSlotKey{}) == nil {
		if !e.rootSlot() {
			return deny("ROOT_BUSY")
		}
		defer e.rootSlotDone()
	}
	target := d.Scope + ":" + p.API + "/" + p.Method + "/" + strconv.Itoa(p.Version)
	e.commitMu.Lock()
	err = e.auditWebAPILocked(s, d, p, target, "admitting")
	e.commitMu.Unlock()
	if err != nil {
		return deny("STORAGE_ERROR")
	}
	out, err := caller.WebAPI(ctx, s.Username, p.API, p.Method, p.Version, params)
	result := "completed"
	var tooLarge *webAPIReplyTooLarge
	if len(out) > maxWebAPIReply && err == nil {
		err = &webAPIReplyTooLarge{len(out)}
	}
	if errors.As(err, &tooLarge) {
		result = "WEBAPI_REPLY_TOO_LARGE"
	} else if err != nil || !json.Valid(out) {
		result = "uncertain"
	}
	e.commitMu.Lock()
	auditErr := e.auditWebAPILocked(s, d, p, target, result)
	e.commitMu.Unlock()
	// Once dispatched, any missing reply is ambiguous: no automatic retries.
	if result == "uncertain" || auditErr != nil {
		return deny("WEBAPI_UNCERTAIN")
	}
	if tooLarge != nil {
		return Response{Code: "WEBAPI_REPLY_TOO_LARGE", Message: tooLarge.Error()}
	}
	return success(out)
}

// WebAPI is deliberately separate from files.*' fixed userCalls map. The
// executor admits the approved profile first; this adapter repeats the name
// format and control-parameter checks before constructing fixed argv.
func (d *liveDSM) WebAPI(ctx context.Context, runner, api, method string, version int, params map[string]any) (json.RawMessage, error) {
	raw, err := webAPIJSON(params)
	if err != nil {
		return nil, err
	}
	if runner == "" || !validWebAPINames(api, method) || version < 1 || version > 65535 {
		return nil, errors.New("WebAPI denied")
	}
	if _, code := webAPIParams(raw); code != "" {
		return nil, errors.New("WebAPI params")
	}
	args, err := webAPIArgs(api, method, strconv.Itoa(version), runner, params)
	if err != nil {
		return nil, err
	}
	out := &webJSONOutput{}
	if stream, ok := d.Command.(interface {
		Stream(context.Context, string, []string, io.Writer) error
	}); ok {
		// Production never uses Exec's generic 1 MiB output buffer.
		err = stream.Stream(context.WithValue(ctx, webJSONCommandKey{}, true), "/usr/syno/bin/synowebapi", args, out)
	} else {
		// Command adapters must bound their own capture. Used by fixtures.
		var b []byte
		b, err = d.Command.Exec(ctx, "/usr/syno/bin/synowebapi", args)
		if err == nil {
			_, err = out.Write(b)
		}
	}
	if err != nil {
		return nil, err
	}
	if err = validateWebJSON(out.buf); err != nil {
		return nil, err
	}
	return json.RawMessage(out.buf), nil
}

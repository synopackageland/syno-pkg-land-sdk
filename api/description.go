package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
)

// DescriptionMethod is the one authenticated discovery operation.
const DescriptionMethod = "synopkgland.describe"
const DescriptionFile = "synopkgland-api.json"

// WithDescription serves only the fixed discovery method using DSM auth, even
// outside a standalone App session. next retains all business/session guards.
// filename is a trusted private package path, never a request parameter.
// App-authored description files have no byte-size cap; request limits still
// apply to the incoming discovery request.
func WithDescription(next http.Handler, auth Authenticator, filename string) http.Handler {
	return withDescription(next, auth, false, func() ([]byte, *Error) {
		file, err := os.Open(filename)
		if err != nil {
			return nil, &Error{"unknown_method", "API description not installed"}
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return nil, &Error{"description_invalid", "API description unavailable"}
		}
		raw, err := io.ReadAll(file)
		if err != nil || !json.Valid(raw) {
			return nil, &Error{"description_invalid", "API description unavailable"}
		}
		return raw, nil
	})
}

// WithDescriptionData serves an immutable copy of trusted, prevalidated packaged
// metadata under the same DSM session, origin and entry guards as WithDescription.
// It is intended for metadata-only CGI entries; it never registers business routes.
func WithDescriptionData(next http.Handler, auth Authenticator, raw []byte) http.Handler {
	snapshot := bytes.Clone(raw)
	return withDescription(next, auth, true, func() ([]byte, *Error) {
		if !json.Valid(snapshot) {
			return nil, &Error{"description_invalid", "API description unavailable"}
		}
		return snapshot, nil
	})
}

func withDescription(next http.Handler, auth Authenticator, strictEntry bool, load func() ([]byte, *Error)) http.Handler {
	return &routeWrapper{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = arrived(r)
		if HTTPRouteMethod(next, r) != "" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != "POST" || r.URL.Query().Get("method") != "" {
			next.ServeHTTP(w, r)
			return
		}
		original := r.Body
		prefix, err := io.ReadAll(io.LimitReader(original, MaxRequestBytes+1))
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(prefix), original))
		var peek struct {
			Method string `json:"method"`
		}
		if err != nil || len(prefix) > MaxRequestBytes || json.Unmarshal(prefix, &peek) != nil || peek.Method != DescriptionMethod {
			next.ServeHTTP(w, r)
			return
		}
		defer original.Close()
		req, e := readRequest(w, r, MaxRequestBytes)
		if e != nil {
			writeError(w, e)
			return
		}
		if _, err := DSMSession(r); err != nil {
			writeError(w, asError(err))
			return
		}
		if auth == nil {
			writeError(w, &Error{"auth_unavailable", "DSM authentication unavailable"})
			return
		}
		if strictEntry && expectedEntryMode != "" {
			gate, ok := auth.(EntryAuthenticator)
			if !ok || gate.EntryMode() != expectedEntryMode {
				writeError(w, &Error{"auth_unavailable", "DSM entry policy differs from package build"})
				return
			}
		}
		_, err = authenticateEntry(auth, expectedEntryMode, r)
		switch {
		case errors.Is(err, ErrNoSession):
			writeError(w, &Error{"session_required", "sign in to DSM again"})
			return
		case errors.Is(err, ErrAdminRequired):
			writeError(w, adminRequired)
			return
		case errors.Is(err, ErrAppPrivilegeDenied):
			writeError(w, &Error{"app_privilege_denied", "App access denied"})
			return
		case err != nil:
			writeError(w, &Error{"auth_unavailable", "DSM authentication unavailable"})
			return
		}
		ifNoneMatch, ok := describeParams(req.Params)
		if !ok {
			writeError(w, BadRequest(`describe params must be {} or {"if_none_match":"<sha256>"}`))
			return
		}
		raw, loadErr := load()
		if loadErr != nil {
			writeError(w, loadErr)
			return
		}
		if ifNoneMatch != "" {
			var pin struct {
				SHA256 string `json:"sha256"`
			}
			if json.Unmarshal(raw, &pin) == nil && pin.SHA256 == ifNoneMatch {
				WriteData(w, DescribeNotModified{NotModified: true, SHA256: pin.SHA256})
				return
			}
		}

		WriteData(w, json.RawMessage(raw))
	}), next: next}
}

// DescribeNotModified answers a describe request whose if_none_match equals
// the installed description's sha256: the caller's cached copy is current.
type DescribeNotModified struct {
	NotModified bool   `json:"not_modified"`
	SHA256      string `json:"sha256"`
}

var describeDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// describeParams accepts {} (the full description) or {"if_none_match":
// "<sha256>"} (the full description unless the sha256 matches). The digest
// is the description's own top-level sha256, 64 lowercase hex digits.
func describeParams(raw json.RawMessage) (string, bool) {
	var params map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &params) != nil || params == nil {
		return "", false
	}
	if len(params) == 0 {
		return "", true
	}
	var digest string
	if len(params) != 1 || params["if_none_match"] == nil || json.Unmarshal(params["if_none_match"], &digest) != nil || !describeDigest.MatchString(digest) {
		return "", false
	}
	return digest, true
}

// DescribeRoutes exports actual routes with their effective central policy.
// Build tools call it before any handler/migration is run; transfers are marked so build tools can bind a fixed upload adapter.
func DescribeRoutes(raw []byte, routes ...Route) ([]map[string]string, error) {
	if err := checkAppPolicy(raw, routes); err != nil {
		return nil, err
	}
	p, err := parsePermissions(raw)
	if err != nil {
		return nil, err
	}
	registry, err := buildRegistry(routes)
	if err != nil {
		return nil, err
	}
	if err := validateHTTPRoutes(registry); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	out := []map[string]string{}
	for _, name := range names {
		r := registry[name]
		if _, owned := sdkPolicy(name); !owned && expectedPermissionsDigest != "" {
			if _, declared := p.methods[name]; !declared {
				return nil, errors.New("registered API method missing from permissions: " + name)
			}
		}
		kind := "json"
		if r.streamHandler != nil {
			kind = "transfer"
		}
		if r.httpHandler != nil {
			if _, declared := p.methods[name]; !declared || p.forMethod(name) == policyPublic {
				return nil, errors.New("HTTP route requires an explicit authenticated permission: " + name)
			}
			kind = "http"
		}
		if r.integration != (p.forMethod(name) == policyIntegration) {
			return nil, errors.New("integration permission and HandleIntegration must be used together: " + name)
		}
		if r.integration {
			kind = "integration"
		}

		rule := p.forMethod(name)
		if fixed, ok := sdkPolicy(name); ok {
			rule = fixed
		}
		permission := "administrators"
		if rule == policyUser {
			permission = "authenticated"
		}
		if rule == policyPublic {
			permission = "public"
		}
		if rule == policyIntegration {
			permission = IntegrationPermission
		}
		if expectedEntryMode == "admin-only" && !r.ceremony && rule != policyIntegration {
			permission = "administrators"
		}
		item := map[string]string{"method": name, "permission": permission, "kind": kind}
		if r.httpHandler != nil && !r.integration {
			item["prefix"] = r.httpPrefix
		}
		out = append(out, item)
	}
	return out, nil
}

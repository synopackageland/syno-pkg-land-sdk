package api

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/cyberphone/json-canonicalization/go/src/webpki.org/jsoncanonicalizer"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/synopackageland/syno-pkg-land-sdk/internal/ingresspath"
)

// The bundled descriptor schemas are byte-identical to the CLI's
// schema/synopkgland-api-v{1,2}.schema.json.
//
//go:embed descriptorschema/*.json
var descriptorSchemas embed.FS

// Descriptor is a validated synopkgland.api v1 or v2 description: the
// document the describe method serves and generated/synopkgland-api.json holds.
// It is metadata only and grants no caller authority.
type Descriptor struct {
	Format  string            `json:"format"`
	Version int               `json:"version"`
	Payload DescriptorPayload `json:"payload"`
	SHA256  string            `json:"sha256"`
}

// DescriptorPayload is the hashed part of a Descriptor. Commands keep their
// raw JSON: they are the ctl view the registry derives, not a second registry.
type DescriptorPayload struct {
	Package struct {
		ID          string `json:"id"`
		Version     string `json:"version"`
		DisplayName string `json:"displayName"`
	} `json:"package"`
	Aliases    []string `json:"aliases"`
	Provenance struct {
		DevelopedBy string `json:"developedBy"`
		Generator   string `json:"generator"`
	} `json:"provenance"`
	Entry     string `json:"entry"`
	Transport struct {
		Path string `json:"path"`
		Auth string `json:"auth"`
	} `json:"transport"`
	IngressPath string                       `json:"ingressPath,omitempty"`
	Ingress     *DescriptorIngress           `json:"ingress,omitempty"`
	Operations  map[string]Operation         `json:"operations,omitempty"`
	Commands    map[string]json.RawMessage   `json:"commands"`
	Bindings    map[string]DescriptorBinding `json:"bindings"`
	External    map[string]struct {
		Method string `json:"method"`
	} `json:"external,omitempty"`
	Defs map[string]json.RawMessage `json:"$defs,omitempty"`
}

// DescriptorIngress declares that the daemon ingress at Path (equal to
// ingressPath) serves the App's JSON RPC routes. Serves is always "rpc".
type DescriptorIngress struct {
	Path   string `json:"path"`
	Serves string `json:"serves"`
}

// DescriptorBinding is one allowlisted internal method.
type DescriptorBinding struct {
	Effect     string `json:"effect"`
	Permission string `json:"permission"`
}

// DescriptorError is a refused description. Message is the reason the CLI's
// validator gives for the same input (see api/testdata/descriptor-conformance.json).
type DescriptorError struct{ Message string }

func (e *DescriptorError) Error() string { return e.Message }

func descriptorInvalid(message string) error { return &DescriptorError{message} }

var (
	descriptorDigest  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	descriptorAlias   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)
	descriptorMethod  = regexp.MustCompile(`^([a-z][a-z0-9_]*\.)+[a-z][a-z0-9_]*$`)
	descriptorCLIPart = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	registryCLIPart   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
)

var descriptorSchemaSet = sync.OnceValues(func() (map[int]*jsonschema.Schema, error) {
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(nil)
	out := map[int]*jsonschema.Schema{}
	for _, version := range []int{1, 2} {
		name := fmt.Sprintf("synopkgland-api-v%d.schema.json", version)
		raw, err := descriptorSchemas.ReadFile("descriptorschema/" + name)
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		url := "https://synopkgland.invalid/schema/" + name
		if err := c.AddResource(url, doc); err != nil {
			return nil, err
		}
		if out[version], err = c.Compile(url); err != nil {
			return nil, err
		}
	}
	return out, nil
})

// ValidateDescriptor checks a synopkgland.api v1 or v2 description for an
// installed package exactly as the CLI's validateDescriptor does: format and
// version, the bundled JSON schema, package id and version, transport.path as
// the package's own fixed CGI, ingress, the operation registry, commands equal
// to what the registry derives, consistent bindings, flows and schemas, and
// the RFC 8785 (JCS) sha256. Version 3 (native-http) descriptions are
// validated by the nativehttp package and refused here.
func ValidateDescriptor(raw []byte, packageID, version string) (*Descriptor, error) {
	if _, err := jsoncanonicalizer.Transform(raw); err != nil {
		return nil, descriptorInvalid("Unsupported API description format.")
	}
	var top map[string]json.RawMessage
	var envelope struct {
		Format  string  `json:"format"`
		Version float64 `json:"version"`
		SHA256  string  `json:"sha256"`
	}
	var payloadProbe map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || json.Unmarshal(raw, &envelope) != nil ||
		envelope.Format != "synopkgland.api" || (envelope.Version != 1 && envelope.Version != 2 && envelope.Version != 3) ||
		top["payload"] == nil || json.Unmarshal(top["payload"], &payloadProbe) != nil || payloadProbe == nil ||
		!descriptorDigest.MatchString(envelope.SHA256) {
		return nil, descriptorInvalid("Unsupported API description format.")
	}
	if envelope.Version == 3 {
		return nil, descriptorInvalid("Native HTTP (v3) descriptions are validated by the nativehttp package.")
	}
	v := int(envelope.Version)
	schemas, err := descriptorSchemaSet()
	if err != nil {
		return nil, fmt.Errorf("descriptor schema: %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil || schemas[v].Validate(doc) != nil {
		return nil, descriptorInvalid("API description schema validation failed.")
	}
	d := &Descriptor{}
	if err := json.Unmarshal(raw, d); err != nil {
		return nil, descriptorInvalid("API description schema validation failed.")
	}
	p := &d.Payload
	if p.Package.ID != packageID || p.Package.Version != version {
		return nil, descriptorInvalid("API description does not match installed package identity/version.")
	}
	for _, alias := range p.Aliases {
		if !descriptorAlias.MatchString(alias) {
			return nil, descriptorInvalid("Invalid App aliases.")
		}
	}
	if (p.Transport.Auth != "dsm-session" && p.Transport.Auth != "dsm-app-session") || p.Transport.Path != "/webman/3rdparty/"+packageID+"/cgi/api.cgi" {
		return nil, descriptorInvalid("API endpoint must be the fixed CGI of its own package.")
	}
	_, hasIngressPath := payloadProbe["ingressPath"]
	if hasIngressPath && (!strings.HasSuffix(p.IngressPath, "/") || ingresspath.Problem(packageID, p.IngressPath) != nil) {
		return nil, descriptorInvalid("Invalid App ingress path.")
	}
	if p.Ingress != nil && (!hasIngressPath || p.Ingress.Path != p.IngressPath) {
		return nil, descriptorInvalid("Invalid App ingress declaration.")
	}
	switch {
	case p.Entry != "admin-only" && p.Entry != "app-privilege" && p.Entry != "policy",
		p.Provenance.DevelopedBy != "synopkgland" && p.Provenance.DevelopedBy != "third-party" && p.Provenance.DevelopedBy != "unknown":
		return nil, descriptorInvalid("Invalid API metadata.")
	}
	if p.Commands == nil || (v == 1 && len(p.Commands) < 1) || len(p.Commands) > 1024 {
		return nil, descriptorInvalid("Invalid command allowlist.")
	}
	if p.Bindings == nil {
		return nil, descriptorInvalid("Missing internal method bindings.")
	}
	if v == 2 {
		if err := validateDescriptorRegistry(payloadProbe); err != nil {
			return nil, err
		}
	}
	external := map[string]bool{}
	for _, entry := range p.External {
		b, ok := p.Bindings[entry.Method]
		if !ok || b.Permission != "administrators" || b.Effect != "destructive" || strings.HasPrefix(entry.Method, "identity.") || entry.Method == DescriptionMethod {
			return nil, descriptorInvalid("External entries require dedicated administrator bindings.")
		}
		external[entry.Method] = true
	}
	paths := map[string]bool{}
	for _, method := range sortedKeys(p.Commands) {
		var cmd descriptorCommand
		if len(method) > 128 || !descriptorMethod.MatchString(method) || json.Unmarshal(p.Commands[method], &cmd) != nil || !cmd.valid() {
			return nil, descriptorInvalid("Invalid command metadata.")
		}
		if validateDescriptorFlow(cmd.Effect, cmd.Flow, p.Bindings) != nil {
			return nil, descriptorInvalid("Invalid command flow or method bindings.")
		}
		if external[method] {
			return nil, descriptorInvalid("External entries cannot be ordinary commands or flow helpers.")
		}
		for _, helper := range cmd.Flow.methods() {
			if external[helper] {
				return nil, descriptorInvalid("External entries cannot be ordinary commands or flow helpers.")
			}
		}
		path := strings.Join(cmd.CLI, " ")
		if paths[path] {
			return nil, descriptorInvalid("Duplicate CLI command path.")
		}
		paths[path] = true
		for _, schema := range []json.RawMessage{cmd.ParamsSchema, cmd.ResultSchema} {
			if len(schema) > 0 && compileSafeSchema(schema, nil) != nil {
				return nil, descriptorInvalid("Invalid or unsafe parameter/result schema.")
			}
		}
	}
	if p.Transport.Auth == "dsm-app-session" {
		if _, ok := p.Bindings["identity.session"]; !ok {
			return nil, descriptorInvalid("Standalone session helpers must be allowlisted.")
		}
		if _, ok := p.Bindings["identity.logout"]; !ok {
			return nil, descriptorInvalid("Standalone session helpers must be allowlisted.")
		}
	}
	if sum, err := descriptorSHA256(top["payload"], payloadProbe); err != nil || sum != d.SHA256 {
		return nil, descriptorInvalid("API description hash mismatch.")
	}
	return d, nil
}

// descriptorSHA256 is the SHA-256 of the JCS form of {format, version,
// payload}, the version following from the payload as the CLI writes it.
func descriptorSHA256(payload json.RawMessage, fields map[string]json.RawMessage) (string, error) {
	version := 1
	if present(fields["execution"]) {
		version = 3
	} else if present(fields["operations"]) {
		version = 2
	}
	body, err := json.Marshal(map[string]any{"format": "synopkgland.api", "version": version, "payload": payload})
	if err != nil {
		return "", err
	}
	canonical, err := jsoncanonicalizer.Transform(body)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func present(raw json.RawMessage) bool {
	s := string(bytes.TrimSpace(raw))
	return s != "" && s != "null" && s != "false" && s != "0" && s != `""`
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// OperationFlow describes a fixed v2 client adapter for an App method.
type OperationFlow struct {
	Type        string   `json:"type"`
	Method      string   `json:"method"`
	Start       string   `json:"start"`
	Poll        string   `json:"poll"`
	Result      string   `json:"result"`
	JobID       string   `json:"jobId,omitempty"`
	IDParam     string   `json:"idParam,omitempty"`
	State       string   `json:"state,omitempty"`
	Done        []any    `json:"done,omitempty"`
	Failed      []any    `json:"failed,omitempty"`
	IntervalMs  *float64 `json:"intervalMs,omitempty"`
	TimeoutMs   *float64 `json:"timeoutMs,omitempty"`
	Items       string   `json:"items,omitempty"`
	OffsetParam string   `json:"offsetParam,omitempty"`
	CursorParam *string  `json:"cursorParam,omitempty"`
	NextCursor  *string  `json:"nextCursor,omitempty"`
	URLField    *string  `json:"urlField,omitempty"`
	LimitParam  string   `json:"limitParam,omitempty"`
	PageSize    *float64 `json:"pageSize,omitempty"`
	MaxPages    *float64 `json:"maxPages,omitempty"`
	FileParam   string   `json:"fileParam,omitempty"`
	ParentParam string   `json:"parentParam,omitempty"`
	NameParam   string   `json:"nameParam,omitempty"`
}

func (f OperationFlow) methods() []string {
	if f.Type == "job" {
		if f.Result != "" {
			return []string{f.Start, f.Poll, f.Result}
		}
		return []string{f.Start, f.Poll}
	}
	return []string{f.Method}
}

type descriptorCommand struct {
	Summary      *string         `json:"summary"`
	Effect       string          `json:"effect"`
	Permission   string          `json:"permission"`
	CLI          []string        `json:"cli"`
	ParamsSchema json.RawMessage `json:"paramsSchema"`
	ResultSchema json.RawMessage `json:"resultSchema"`
	Flow         OperationFlow   `json:"flow"`
}

func (c descriptorCommand) valid() bool {
	if _, ok := effectRank[c.Effect]; c.Summary == nil || !ok || !ctlPermission(c.Permission) || len(c.CLI) == 0 {
		return false
	}
	for _, part := range c.CLI {
		if !descriptorCLIPart.MatchString(part) {
			return false
		}
	}
	return true
}

func ctlPermission(p string) bool {
	return p == "public" || p == "authenticated" || p == "administrators"
}

func integer(v *float64, min, max float64) bool {
	return v != nil && *v == math.Trunc(*v) && *v >= min && *v <= max
}

// validateDescriptorFlow mirrors the CLI's validateFlow: a fixed adapter whose
// helper methods are allowlisted and never more permissive than the command.
func validateDescriptorFlow(effect string, f OperationFlow, bindings map[string]DescriptorBinding) error {
	switch f.Type {
	case "invoke", "job", "paginate", "ndjson", "upload", "download":
	default:
		return fmt.Errorf("unsupported flow")
	}
	for _, name := range f.methods() {
		b, ok := bindings[name]
		if !ok || !ctlPermission(b.Permission) || effectRank[effect] < effectRank[b.Effect] {
			return fmt.Errorf("binding/effect")
		}
	}
	switch f.Type {
	case "job":
		if f.JobID == "" || f.IDParam == "" || f.State == "" || len(f.Done) == 0 || f.Failed == nil ||
			!integer(f.IntervalMs, 10, 60000) || f.TimeoutMs != nil && !integer(f.TimeoutMs, *f.IntervalMs, 3600000) ||
			bindings[f.Poll].Effect != "read" || f.Result != "" && bindings[f.Result].Effect != "read" {
			return fmt.Errorf("job contract")
		}
	case "paginate":
		if effect != "read" || !f.validPagination() {
			return fmt.Errorf("pagination contract")
		}
	case "download":
		if effect != "read" || !f.validURLField() {
			return fmt.Errorf("download contract")
		}
	case "upload":
		if effect == "read" || f.FileParam == "" || f.ParentParam == "" || f.NameParam == "" {
			return fmt.Errorf("upload contract")
		}
	}
	return nil
}

func (f OperationFlow) validPagination() bool {
	field := func(value string) bool { return value != "" && len([]rune(value)) <= 1024 }
	offset := field(f.OffsetParam) && f.OffsetParam != f.LimitParam && f.CursorParam == nil && f.NextCursor == nil
	cursor := f.OffsetParam == "" && f.CursorParam != nil && field(*f.CursorParam) && *f.CursorParam != f.LimitParam &&
		f.NextCursor != nil && field(*f.NextCursor)
	return (offset || cursor) && field(f.Items) && field(f.LimitParam) &&
		integer(f.PageSize, 1, 1000) && integer(f.MaxPages, 1, 1000)
}

var urlFieldPath = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*(\.[A-Za-z_][A-Za-z0-9_-]*)*$`)

func (f OperationFlow) validURLField() bool {
	return f.URLField == nil || len(*f.URLField) <= 1024 && urlFieldPath.MatchString(*f.URLField)
}

// safeSchemaValue refuses external references, other dialects and nesting
// deeper than 32, like the CLI's safeSchema.
func safeSchemaValue(value any, depth int) error {
	if depth > 32 {
		return fmt.Errorf("schema too deep")
	}
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if key == "$ref" || key == "$dynamicRef" {
				if s, ok := item.(string); !ok || !strings.HasPrefix(s, "#") {
					return fmt.Errorf("external schema reference")
				}
			}
			if key == "$schema" && item != "https://json-schema.org/draft/2020-12/schema" {
				return fmt.Errorf("schema dialect")
			}
			if err := safeSchemaValue(item, depth+1); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range v {
			if err := safeSchemaValue(item, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// compileSafeSchema checks one params/result schema, with the shared
// definitions it uses added to its own $defs.
func compileSafeSchema(raw json.RawMessage, shared map[string]json.RawMessage) error {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	if err := safeSchemaValue(value, 0); err != nil {
		return err
	}
	if shared != nil {
		raw = expandSchema(raw, shared)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(nil)
	if err := c.AddResource("https://synopkgland.invalid/operation-schema", doc); err != nil {
		return err
	}
	_, err = c.Compile("https://synopkgland.invalid/operation-schema")
	return err
}

type registryOperationShape struct {
	Kind        *string         `json:"kind"`
	CLI         []string        `json:"cli"`
	LongRunning json.RawMessage `json:"longRunning"`
	Flow        OperationFlow   `json:"flow"`
}

// validateDescriptorRegistry checks a v2 payload's operation registry (the
// CLI's validateRegistry), that commands equal the ctl commands it derives,
// and that bindings match the operations.
func validateDescriptorRegistry(payload map[string]json.RawMessage) error {
	bad := descriptorInvalid("Invalid operation registry.")
	var reg operationRegistry
	var raws map[string]json.RawMessage
	if json.Unmarshal(payload["operations"], &reg.Operations) != nil || json.Unmarshal(payload["operations"], &raws) != nil ||
		reg.Operations == nil || len(reg.Operations) > 1024 {
		return bad
	}
	if payload["$defs"] != nil {
		if json.Unmarshal(payload["$defs"], &reg.Defs) != nil || reg.Defs == nil || len(reg.Defs) > 4096 {
			return bad
		}
		for _, def := range reg.Defs {
			var value any
			if json.Unmarshal(def, &value) != nil || safeSchemaValue(value, 0) != nil {
				return bad
			}
		}
	}
	reg.Format, reg.Version = "synopkgland.api", 2
	if validateSharedDefs(reg) != nil {
		return bad
	}
	shapes := map[string]registryOperationShape{}
	paths := map[string]bool{}
	for _, name := range sortedKeys(reg.Operations) {
		op := reg.Operations[name]
		var shape registryOperationShape
		if json.Unmarshal(raws[name], &shape) != nil {
			return bad
		}
		shapes[name] = shape
		if !descriptorMethod.MatchString(name) || len(name) > 128 || infrastructureOperation(name) ||
			strings.TrimSpace(op.Summary) == "" || len(op.Summary) > 1024 {
			return bad
		}
		if _, ok := effectRank[op.Effect]; !ok || !ctlPermission(op.Permission) && op.Permission != IntegrationPermission {
			return bad
		}
		if shape.Kind != nil && *shape.Kind != "rpc" && *shape.Kind != "ai" && *shape.Kind != "stream" {
			return bad
		}
		if len(shape.CLI) == 0 || len(shape.CLI) > 8 {
			return bad
		}
		for _, part := range shape.CLI {
			if !registryCLIPart.MatchString(part) {
				return bad
			}
		}
		if op.AI != AIHidden {
			path := strings.Join(shape.CLI, " ")
			if paths[path] {
				return bad
			}
			paths[path] = true
		}
		for _, schema := range []json.RawMessage{op.ParamsSchema, op.ResultSchema} {
			if !schemaObject(schema) || compileSafeSchema(schema, reg.Defs) != nil {
				return bad
			}
		}
		if lr := string(bytes.TrimSpace(shape.LongRunning)); lr != "" && lr != "true" && lr != "false" {
			return bad
		}
		if op.LongRunning && shape.Flow.Type != "job" {
			return bad
		}
		first := shape.Flow.Method
		if shape.Flow.Type == "job" {
			first = shape.Flow.Start
		}
		if first != name {
			return bad
		}
	}
	bindings := map[string]DescriptorBinding{}
	for name, op := range reg.Operations {
		bindings[name] = DescriptorBinding{Effect: op.Effect, Permission: op.Permission}
	}
	level := map[string]int{"public": 0, "authenticated": 1, "administrators": 2, IntegrationPermission: 3}
	for _, name := range sortedKeys(reg.Operations) {
		op, flow := reg.Operations[name], shapes[name].Flow
		if op.Permission == IntegrationPermission {
			if op.AI != AIHidden || flow.Type != "invoke" {
				return bad
			}
		} else {
			if validateDescriptorFlow(op.Effect, flow, bindings) != nil {
				return bad
			}
			for _, method := range flow.methods() {
				if level[op.Permission] < level[bindings[method].Permission] {
					return bad
				}
			}
		}
		if flow.Type == "download" && !op.validDownload() {
			return bad
		}
		if op.Preview != "" {
			preview, ok := reg.Operations[op.Preview]
			if !ok || preview.AI != AIPreview || preview.Effect != "read" {
				return bad
			}
		}
		if validateOperationClass(name, op, reg.Operations) != nil {
			return bad
		}
	}
	var commands map[string]any
	if json.Unmarshal(payload["commands"], &commands) != nil {
		return bad
	}
	expected, err := ctlCommandsJSON(raws, reg)
	if err != nil {
		return bad
	}
	if !sameCanonical(expected, commands) {
		return descriptorInvalid("Commands differ from the operation registry.")
	}
	var declared map[string]DescriptorBinding
	if json.Unmarshal(payload["bindings"], &declared) != nil {
		return bad
	}
	for name, op := range reg.Operations {
		b, ok := declared[name]
		if !ok || b.Effect != op.Effect || b.Permission != op.Permission {
			return descriptorInvalid("Operation binding mismatch.")
		}
	}
	for name := range declared {
		if _, ok := reg.Operations[name]; !ok && !infrastructureOperation(name) {
			return descriptorInvalid("Binding has no operation spec.")
		}
	}
	return nil
}

// ctlCommandsJSON derives the ctl commands like the CLI's ctlCommands: every
// operation except hidden and ctl-hidden ones, schemas made self-contained,
// and a gatewayed operation calling its gateway with the gateway's schemas.
func ctlCommandsJSON(raws map[string]json.RawMessage, reg operationRegistry) (map[string]any, error) {
	expanded := map[string]map[string]any{}
	for name, raw := range raws {
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		if reg.Defs != nil {
			for _, key := range []string{"paramsSchema", "resultSchema"} {
				var schema any
				if err := json.Unmarshal(expandSchema(reg.Operations[name].field(key), reg.Defs), &schema); err != nil {
					return nil, err
				}
				fields[key] = schema
			}
		}
		expanded[name] = fields
	}
	out := map[string]any{}
	for name, fields := range expanded {
		op := reg.Operations[name]
		if op.AI == AIHidden || op.CtlExposure() == "hidden" {
			continue
		}
		if op.Gateway != "" {
			gateway := expanded[op.Gateway]
			copied := map[string]any{}
			for k, v := range fields {
				copied[k] = v
			}
			copied["effect"] = gateway["effect"]
			copied["paramsSchema"] = gateway["paramsSchema"]
			copied["resultSchema"] = gateway["resultSchema"]
			copied["flow"] = map[string]any{"type": "invoke", "method": op.Gateway}
			fields = copied
		}
		out[name] = fields
	}
	return out, nil
}

func (op Operation) field(key string) json.RawMessage {
	if key == "paramsSchema" {
		return op.ParamsSchema
	}
	return op.ResultSchema
}

func sameCanonical(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	cx, err1 := jsoncanonicalizer.Transform(x)
	cy, err2 := jsoncanonicalizer.Transform(y)
	return err1 == nil && err2 == nil && bytes.Equal(cx, cy)
}

package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/cyberphone/json-canonicalization/go/src/webpki.org/jsoncanonicalizer"
)

type descriptorPatch struct {
	Path   string          `json:"path"`
	Value  json.RawMessage `json:"value"`
	Remove bool            `json:"remove"`
}

type descriptorCase struct {
	Name    string            `json:"name"`
	Base    string            `json:"base"`
	ID      string            `json:"id"`
	Version string            `json:"version"`
	Patch   []descriptorPatch `json:"patch"`
	Rehash  *bool             `json:"rehash"`
	Error   *string           `json:"error"`
}

// applyPatch sets or removes one JSON pointer target.
func applyPatch(t *testing.T, doc any, patch descriptorPatch) {
	t.Helper()
	parts := strings.Split(patch.Path[1:], "/")
	for i, part := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
	}
	node := doc
	for _, part := range parts[:len(parts)-1] {
		switch v := node.(type) {
		case map[string]any:
			node = v[part]
		case []any:
			node = v[mustIndex(t, part)]
		}
	}
	last := parts[len(parts)-1]
	var value any
	if !patch.Remove {
		if err := json.Unmarshal(patch.Value, &value); err != nil {
			t.Fatal(err)
		}
	}
	switch v := node.(type) {
	case map[string]any:
		if patch.Remove {
			delete(v, last)
		} else {
			v[last] = value
		}
	case []any:
		v[mustIndex(t, last)] = value
	default:
		t.Fatalf("patch %s: no container", patch.Path)
	}
}

func mustIndex(t *testing.T, s string) int {
	var i int
	if err := json.Unmarshal([]byte(s), &i); err != nil {
		t.Fatal(err)
	}
	return i
}

func TestValidateDescriptorConformance(t *testing.T) {
	raw, err := os.ReadFile("testdata/descriptor-conformance.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Package struct{ ID, Version string } `json:"package"`
		Bases   map[string]json.RawMessage `json:"bases"`
		Cases   []descriptorCase           `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("no conformance cases")
	}
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			var doc any
			if err := json.Unmarshal(fixture.Bases[c.Base], &doc); err != nil {
				t.Fatal(err)
			}
			for _, patch := range c.Patch {
				applyPatch(t, doc, patch)
			}
			if c.Rehash == nil || *c.Rehash {
				top := doc.(map[string]any)
				delete(top, "sha256")
				body, _ := json.Marshal(top)
				canonical, err := jsoncanonicalizer.Transform(body)
				if err != nil {
					t.Fatal(err)
				}
				sum := sha256.Sum256(canonical)
				top["sha256"] = hex.EncodeToString(sum[:])
			}
			body, _ := json.Marshal(doc)
			id, version := fixture.Package.ID, fixture.Package.Version
			if c.ID != "" {
				id = c.ID
			}
			if c.Version != "" {
				version = c.Version
			}
			d, err := ValidateDescriptor(body, id, version)
			if c.Error == nil {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				if d.Payload.Package.ID != id || d.SHA256 == "" {
					t.Fatalf("parsed descriptor %+v", d.Payload.Package)
				}
				return
			}
			var refused *DescriptorError
			if !errors.As(err, &refused) || refused.Message != *c.Error {
				t.Fatalf("want %q, got %v", *c.Error, err)
			}
		})
	}
}

func TestValidateDescriptorRefusesDuplicateKeysAndNativeHTTP(t *testing.T) {
	for _, raw := range []string{
		`{"format":"synopkgland.api","format":"synopkgland.api","version":2,"payload":{},"sha256":"` + strings.Repeat("0", 64) + `"}`,
		`{"format":"synopkgland.api","version":3,"payload":{},"sha256":"` + strings.Repeat("0", 64) + `"}`,
		`not json`,
	} {
		if _, err := ValidateDescriptor([]byte(raw), "ExampleApp", "1"); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestDescriptorSchemasMatchPublishedSpec(t *testing.T) {
	bundled, err := descriptorSchemas.ReadFile("descriptorschema/synopkgland-api-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := os.ReadFile("../spec/api/v1/synopkgland-api-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bundled, spec) {
		t.Fatal("spec/api/v1 schema differs from api/descriptorschema; copy the CLI schema to both")
	}
}

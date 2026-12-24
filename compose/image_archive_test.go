package compose

import (
	"context"
	"encoding/json"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/composeimages"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func archiveRequest(t *testing.T, config []byte) Request {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "compose.yaml"), []byte("services:\n  app:\n    image: example.invalid/private/app:1.0\n"), 0600)
	return Request{Root: root, Package: "VoiceProbe", Files: []string{"compose.yaml"}, Network: Network{Egress: "isolated"},
		ResolveImages: true, Architecture: "x86_64",
		Services: map[string]ServicePolicy{"app": {ImageArchive: &ImageArchive{ConfigDigest: contentDigest(config), Config: config, UnpackedBytes: 1 << 30}}}}
}

var amd64Config = []byte(`{"architecture":"amd64","os":"linux","config":{"User":"1000","Volumes":{"/data":{}}}}`)

func TestArchivedImageIsTaggedPinnedAndNeverPulled(t *testing.T) {
	r := archiveRequest(t, amd64Config)
	p, err := Build(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.TrimPrefix(contentDigest(amd64Config), "sha256:")
	tag := "synopkgland.local/voiceprobe/app:" + digest
	s := p.Effective.Services["app"]
	if s.Image != tag || s.PullPolicy != "never" || !strings.Contains(p.YAML, "pull_policy: never") {
		t.Fatalf("service: %s %s", s.Image, s.PullPolicy)
	}
	if len(p.ImageProofs) != 0 {
		t.Fatalf("a registry proof was made: %v", p.ImageProofs)
	}
	img := p.Images[0]
	if !img.Archive || !img.Pinned || img.Reference != tag || img.Source != "example.invalid/private/app:1.0" || img.ConfigDigest != "sha256:"+digest || img.UnpackedBytes != 1<<30 {
		t.Fatalf("image: %+v", img)
	}
	// The image's VOLUME gets a declared named volume, as for registry images.
	found := false
	for _, v := range s.Volumes {
		found = found || v.Target == "/data"
	}
	if !found {
		t.Fatalf("volumes: %+v", s.Volumes)
	}
	lock, _ := p.LockJSON()
	if !strings.Contains(string(lock), `"archive": true`) || strings.Contains(string(lock), `"config":`) {
		t.Fatalf("lock: %s", lock)
	}
}

func TestArchivedImageRejectsMismatches(t *testing.T) {
	for name, change := range map[string]func(*Request){
		"digest": func(r *Request) { r.Services["app"].ImageArchive.ConfigDigest = "sha256:" + strings.Repeat("0", 64) },
		"arch":   func(r *Request) { r.Architecture = "aarch64" },
		"no config": func(r *Request) {
			r.Services["app"].ImageArchive.Config, r.Services["app"].ImageArchive.ConfigDigest = nil, ""
		},
		"not linux": func(r *Request) {
			c := []byte(`{"architecture":"amd64","os":"windows"}`)
			*r.Services["app"].ImageArchive = ImageArchive{ConfigDigest: contentDigest(c), Config: c}
		},
	} {
		r := archiveRequest(t, amd64Config)
		a := *r.Services["app"].ImageArchive
		r.Services["app"] = ServicePolicy{ImageArchive: &a}
		change(&r)
		if _, err := Build(context.Background(), r); err == nil || !strings.Contains(err.Error(), "COMPOSE_IMAGE_ARCHIVE_INVALID") {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// A check before an architecture is chosen plans an unresolved tag.
	r := archiveRequest(t, amd64Config)
	r.ResolveImages, r.Architecture = false, ""
	r.Services["app"] = ServicePolicy{ImageArchive: &ImageArchive{}}
	p, err := Build(context.Background(), r)
	if err != nil || p.Effective.Services["app"].Image != "synopkgland.local/voiceprobe/app:unresolved" {
		t.Fatal(err)
	}
}

func TestArchiveSpaceCheck(t *testing.T) {
	dir := t.TempDir()
	lock, _ := json.Marshal(map[string]any{"images": []Image{{Archive: true, UnpackedBytes: 1_350_000_000}, {Reference: "x"}}})
	os.WriteFile(filepath.Join(dir, "compose.lock.json"), lock, 0600)
	freeSpace := func(n uint64) func(string) (uint64, error) { return func(string) (uint64, error) { return n, nil } }
	if err := CheckArchiveSpace(dir, freeSpace(2_000_000_000)); err == nil || !strings.Contains(err.Error(), "COMPOSE_IMAGE_SPACE") || !strings.Contains(err.Error(), "2.7 GB") {
		t.Fatalf("too little space: %v", err)
	}
	if err := CheckArchiveSpace(dir, freeSpace(3_000_000_000)); err != nil {
		t.Fatal(err)
	}
	if err := CheckArchiveSpace(dir, func(string) (uint64, error) { return 0, os.ErrNotExist }); err != nil {
		t.Fatalf("an unreadable store must not block: %v", err)
	}
}

func TestShippedImagesAreNotRegistryChecked(t *testing.T) {
	dir := t.TempDir()
	lock, _ := json.Marshal(map[string]any{"schema": 1, "package": "VoiceProbe", "images": []Image{{Service: "app", Reference: "synopkgland.local/voiceprobe/app:abc", Pinned: true, Archive: true}}})
	os.WriteFile(filepath.Join(dir, "compose.lock.json"), lock, 0600)
	hosts, err := lockedRegistryHosts(dir)
	if err != nil || len(hosts) != 0 {
		t.Fatalf("hosts %v, %v", hosts, err)
	}
}

func TestSupersededArchivesNameTheKeptTags(t *testing.T) {
	incoming := t.TempDir()
	tag := func(c string) string { return "synopkgland.local/voiceprobe/app:" + strings.Repeat(c, 64) }
	write := func(images ...Image) {
		raw, _ := json.Marshal(map[string]any{"images": images})
		os.WriteFile(filepath.Join(incoming, "compose.lock.json"), raw, 0600)
	}
	installed := []composeimages.Shipped{{Service: "app", Reference: tag("a"), UnpackedBytes: 1_350_000_000}, {Service: "x", Reference: "not-a-shipped-tag"}}
	write(Image{Service: "app", Reference: tag("c"), Pinned: true, Archive: true})
	got := SupersededArchives(installed, incoming)
	if len(got) != 1 || got[0].Reference != tag("a") {
		t.Fatalf("superseded: %+v", got)
	}
	if m := SupersededMessage(got[0]); !strings.Contains(m, tag("a")) || !strings.Contains(m, "1.4 GB") || !strings.Contains(m, "shares with the new image take no extra space") {
		t.Fatal(m)
	}
	write(Image{Service: "app", Reference: tag("a"), Pinned: true, Archive: true})
	if got := SupersededArchives(installed, incoming); len(got) != 0 {
		t.Fatalf("same image is not superseded: %+v", got)
	}
}

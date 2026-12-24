package compose

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/distribution/reference"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/composeimages"
)

// ArchiveRegistry is the registry part of every archived image's tag. It is a
// reserved name that no registry answers, so a missing image fails instead of
// pulling something else, and the shipped service also sets pull_policy: never.
const ArchiveRegistry = "synopkgland.local"

// ImageArchive is a service image that ships inside the package as a
// docker-save archive. DSM's docker-project worker loads it (preload-image)
// before it creates the project, so the NAS needs no registry or sign-in.
// Config is the image's config blob; its SHA-256 is the image ID.
type ImageArchive struct {
	ConfigDigest string `json:"config_digest,omitempty"`
	Config       []byte `json:"config,omitempty"`
	// UnpackedBytes is the archive's size without compression, for the
	// installer's free-space check.
	UnpackedBytes int64 `json:"unpacked_bytes,omitempty"`
}

var archiveDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

// ArchiveTag is the package-unique tag an archived image is loaded under:
// synopkgland.local/<project>/<service>:<config digest hex>. Without a
// digest (a check before any architecture is chosen) the tag ends in :unresolved.
func ArchiveTag(project, service, configDigest string) string {
	tag := "unresolved"
	if archiveDigest.MatchString(configDigest) {
		tag = strings.TrimPrefix(configDigest, "sha256:")
	}
	return ArchiveRegistry + "/" + project + "/" + strings.ToLower(service) + ":" + tag
}

// planImageArchive validates an archived image and returns its tag and the
// metadata its config declares. A build (ResolveImages) needs the config.
func planImageArchive(r Request, project, service string, a *ImageArchive) (string, ImageMetadata, error) {
	bad := func(format string, args ...any) (string, ImageMetadata, error) {
		return "", ImageMetadata{}, problem("COMPOSE_IMAGE_ARCHIVE_INVALID", "services.%s.image_archive: "+format, append([]any{service}, args...)...)
	}
	tag := ArchiveTag(project, service, a.ConfigDigest)
	if _, err := reference.ParseNormalizedNamed(tag); err != nil {
		return bad("service name %q cannot form an image repository; use lowercase letters, digits and single separators", service)
	}
	if a.ConfigDigest == "" && len(a.Config) == 0 {
		if r.ResolveImages {
			return bad("a build needs the archive's image config for %s", r.Architecture)
		}
		return tag, ImageMetadata{}, nil
	}
	if !archiveDigest.MatchString(a.ConfigDigest) || contentDigest(a.Config) != a.ConfigDigest {
		return bad("the image config does not match its digest")
	}
	var c imageConfig
	if json.Unmarshal(a.Config, &c) != nil || c.OS != "linux" || (r.Architecture != "" && c.Architecture != imageArchitecture(r.Architecture)) {
		return bad("the archive holds a %s/%s image, not linux/%s", c.OS, c.Architecture, imageArchitecture(r.Architecture))
	}
	meta := ImageMetadata{User: c.Config.User}
	for path := range c.Config.Volumes {
		meta.Volumes = append(meta.Volumes, path)
	}
	return tag, meta, nil
}

// DockerDataRoots are where Container Manager keeps images, newest first.
var DockerDataRoots = []string{"/var/packages/ContainerManager/var/docker", "/var/packages/Docker/var/docker"}

// CheckArchiveSpace refuses an installation whose shipped images cannot be
// loaded: the volume of Container Manager's image store needs about twice the
// unpacked images free (loading writes the layers, then registers them); the
// archive itself is already on disk. A half-loaded image cannot start, so this
// is a stop. An unreadable store establishes nothing; the load is final.
func CheckArchiveSpace(project string, free func(string) (uint64, error)) error {
	raw, err := os.ReadFile(filepath.Join(project, "compose.lock.json"))
	if err != nil || len(raw) > 4<<20 {
		return nil
	}
	var lock struct {
		Images []Image `json:"images"`
	}
	if json.Unmarshal(raw, &lock) != nil {
		return nil
	}
	var need uint64
	for _, image := range lock.Images {
		if image.Archive && image.UnpackedBytes > 0 {
			need += 2 * uint64(image.UnpackedBytes)
		}
	}
	if need == 0 {
		return nil
	}
	for _, root := range DockerDataRoots {
		have, err := free(root)
		if err != nil {
			continue
		}
		if have < need {
			return problem("COMPOSE_IMAGE_SPACE", "loading this App's images needs about %s free on the volume of Container Manager's image store (%s); %s are free. Free space there and install again.", sizeText(int64(need)), root, sizeText(int64(have)))
		}
		return nil
	}
	return nil
}

// SupersededArchives lists the shipped images the installation ran (from
// its retained image record) that the incoming version no longer uses.
// Container Manager keeps them after the upgrade; the package cannot remove an
// image, so the installer names them. DSM removes the installed payload before
// an upgrade's preinst, so the record in package var is the only source.
func SupersededArchives(installed []composeimages.Shipped, incomingProject string) []Image {
	raw, err := os.ReadFile(filepath.Join(incomingProject, "compose.lock.json"))
	if err != nil || len(raw) > 4<<20 {
		return nil
	}
	var lock struct {
		Images []Image `json:"images"`
	}
	if json.Unmarshal(raw, &lock) != nil {
		return nil
	}
	current := map[string]bool{}
	for _, image := range lock.Images {
		current[image.Reference] = true
	}
	var old []Image
	for _, s := range installed {
		if !current[s.Reference] && archiveTagPattern.MatchString(s.Reference) {
			old = append(old, Image{Service: s.Service, Reference: s.Reference, Pinned: true, Archive: true, UnpackedBytes: s.UnpackedBytes})
		}
	}
	return old
}

var archiveTagPattern = regexp.MustCompile(`^synopkgland\.local/[a-z0-9._/-]+:[a-f0-9]{64}$`)

// SupersededMessage is the installation log line for one kept image.
func SupersededMessage(image Image) string {
	return fmt.Sprintf("COMPOSE_IMAGE_SUPERSEDED: Container Manager keeps the previous image of service %s, %s (about %s unpacked; layers it shares with the new image take no extra space). Remove it in Container Manager > Image when you no longer need it.", image.Service, image.Reference, sizeText(image.UnpackedBytes))
}

func sizeText(n int64) string {
	if n >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%d MB", (n+999_999)/1e6)
}

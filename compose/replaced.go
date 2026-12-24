package compose

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"go.yaml.in/yaml/v4"
)

// ServiceRecord is the file in the package's var folder that keeps the
// fingerprint of each service as the worker last brought it up.
const ServiceRecord = "compose-services.json"

var envReference = regexp.MustCompile(`\$\$|\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// ServiceFingerprints hashes each service of the shipped Compose file with the
// values of the project's .env substituted, the definition Container Manager's
// worker runs. A service whose fingerprint changes gets a new container on the
// next worker Up: Compose creates it under a temporary name and renames it.
func ServiceFingerprints(project string) (map[string]string, error) {
	raw, err := readSmall(filepath.Join(project, "docker-compose.yml"))
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	if b, err := readSmall(filepath.Join(project, ".env")); err == nil {
		scan := bufio.NewScanner(bytes.NewReader(b))
		for scan.Scan() {
			if k, v, ok := strings.Cut(scan.Text(), "="); ok && !strings.HasPrefix(k, "#") {
				env[strings.TrimSpace(k)] = v
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, problem("COMPOSE_MODEL_INVALID", "the shipped Compose file is not a mapping")
	}
	root := doc.Content[0]
	out := map[string]string{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "services" || root.Content[i+1].Kind != yaml.MappingNode {
			continue
		}
		services := root.Content[i+1]
		for j := 0; j+1 < len(services.Content); j += 2 {
			b, err := yaml.Marshal(services.Content[j+1])
			if err != nil {
				return nil, err
			}
			text := envReference.ReplaceAllStringFunc(string(b), func(m string) string {
				if m == "$$" {
					return m
				}
				name := m[2 : len(m)-1]
				if v, ok := env[name]; ok {
					return "${" + name + "=" + v + "}"
				}
				return m
			})
			sum := sha256.Sum256([]byte(text))
			out[services.Content[j].Value] = hex.EncodeToString(sum[:])
		}
	}
	if len(out) == 0 {
		return nil, problem("COMPOSE_MODEL_INVALID", "the shipped Compose file has no services")
	}
	return out, nil
}

// ReplacedServices compares the current fingerprints with the record the
// previous installation left in pkgvar, then stores the current ones. It
// returns the services present before and now whose definition changed; known
// is false when there was no readable record (a package built before the
// record existed, or a first installation).
func ReplacedServices(project, pkgvar string) (replaced []string, known bool, err error) {
	if os.Getuid() == 0 || os.Getuid() != os.Geteuid() {
		return nil, false, problem("COMPOSE_ROOT_FORBIDDEN", "the service record is kept by the package account")
	}
	if !filepath.IsAbs(pkgvar) {
		return nil, false, problem("COMPOSE_PKGVAR_INVALID", "invalid package var folder")
	}
	now, err := ServiceFingerprints(project)
	if err != nil {
		return nil, false, err
	}
	path := filepath.Join(pkgvar, ServiceRecord)
	var before map[string]string
	if b, e := readSmall(path); e == nil && json.Unmarshal(b, &before) == nil && before != nil {
		known = true
		for name, sum := range now {
			if old, ok := before[name]; ok && old != sum {
				replaced = append(replaced, name)
			}
		}
		slices.Sort(replaced)
	}
	b, err := json.Marshal(now)
	if err != nil {
		return nil, false, err
	}
	f, err := os.CreateTemp(pkgvar, ".compose-services-")
	if err != nil {
		return nil, false, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(b, '\n')); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	return replaced, known, err
}

func readSmall(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, problem("COMPOSE_SOURCE_UNSAFE", "not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, 4<<20+1))
	if err == nil && len(b) > 4<<20 {
		err = problem("COMPOSE_SOURCE_UNSAFE", "file too large")
	}
	return b, err
}

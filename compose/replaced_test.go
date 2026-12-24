package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeProject(t *testing.T, dir, compose, env string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(compose), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0600); err != nil {
		t.Fatal(err)
	}
}

const replacedBase = `name: app
services:
    web:
        image: synopkgland.local/app/web:aaa
        user: ${SYNOPKGLAND_UID}:${SYNOPKGLAND_GID}
    media:
        image: docker.io/library/busybox@sha256:111
        command: [sh, -c, 'exec server --port "$${SYNOPKGLAND_PORT_RTC_UDP}"']
        ports:
            - "${SYNOPKGLAND_PORT_RTC_UDP}:${SYNOPKGLAND_PORT_RTC_UDP}/udp"
`

func TestReplacedServicesFollowsDefinitionAndEnvironment(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the record is written by the package account")
	}
	project, pkgvar := t.TempDir(), t.TempDir()
	env := "SYNOPKGLAND_UID=1026\nSYNOPKGLAND_GID=100\nSYNOPKGLAND_PORT_RTC_UDP=7882\n"
	step := func(compose, env string) ([]string, bool) {
		t.Helper()
		writeProject(t, project, compose, env)
		names, known, err := ReplacedServices(project, pkgvar)
		if err != nil {
			t.Fatal(err)
		}
		return names, known
	}
	if names, known := step(replacedBase, env); known || names != nil {
		t.Fatalf("first install: %v %v", names, known)
	}
	if names, known := step(replacedBase, env); !known || len(names) != 0 {
		t.Fatalf("nothing changed: %v %v", names, known)
	}
	changedImage := replacedBase[:0] + `name: app
services:
    web:
        image: synopkgland.local/app/web:bbb
        user: ${SYNOPKGLAND_UID}:${SYNOPKGLAND_GID}
    media:
        image: docker.io/library/busybox@sha256:111
        command: [sh, -c, 'exec server --port "$${SYNOPKGLAND_PORT_RTC_UDP}"']
        ports:
            - "${SYNOPKGLAND_PORT_RTC_UDP}:${SYNOPKGLAND_PORT_RTC_UDP}/udp"
    added:
        image: docker.io/library/busybox@sha256:222
`
	if names, _ := step(changedImage, env); !reflect.DeepEqual(names, []string{"web"}) {
		t.Fatalf("one image changed, one service added: %v", names)
	}
	// A LAN port chosen on the NAS changes only the .env.
	if names, _ := step(changedImage, "SYNOPKGLAND_UID=1026\nSYNOPKGLAND_GID=100\nSYNOPKGLAND_PORT_RTC_UDP=17882\n"); !reflect.DeepEqual(names, []string{"media"}) {
		t.Fatalf("port changed: %v", names)
	}
}

func TestReplacedServicesIgnoresAnUnreadableRecord(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the record is written by the package account")
	}
	project, pkgvar := t.TempDir(), t.TempDir()
	writeProject(t, project, replacedBase, "")
	if err := os.WriteFile(filepath.Join(pkgvar, ServiceRecord), []byte("not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if names, known, err := ReplacedServices(project, pkgvar); err != nil || known || names != nil {
		t.Fatalf("%v %v %v", names, known, err)
	}
	if _, known, _ := ReplacedServices(project, pkgvar); !known {
		t.Fatal("the record was not rewritten")
	}
}

package directory

import (
	"os"
	"testing"
)

// Read-only device check: run as a package account on a NAS with
// DIRECTORY_DEVICE_DATA set to an empty private directory. It reads DSM's
// local account files and the user-list setting; it changes nothing on DSM.
func TestDeviceLocalAccountFiles(t *testing.T) {
	data := os.Getenv("DIRECTORY_DEVICE_DATA")
	if data == "" {
		t.Skip("device runner only")
	}
	s, err := New(Config{DataDir: data, PackageID: "Device"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.local()
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.local()
	if err != nil || again.epoch != st.epoch || len(st.users) == 0 || len(st.groups) == 0 {
		t.Fatal("ledger not stable", err)
	}
	for id, e := range st.users {
		if again.users[id] != e {
			t.Fatal("generation changed without an account change")
		}
	}
	t.Logf("users=%d groups=%d shared=%v", len(st.users), len(st.groups), s.listShared())
}

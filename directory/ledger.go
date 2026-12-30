package directory

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// transaction runs fn on the JSON file name in the service's private
// directory under an exclusive lock, so the processes of one App (CGI
// requests, a daemon) never interleave. fn receives the current bytes (nil
// when missing) and returns the bytes to store, or nil to leave the file.
func (s *Service) transaction(name string, fn func(current []byte) ([]byte, error)) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(s.dir, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(s.dir, name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	path := filepath.Join(s.dir, name)
	current, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		current, err = nil, nil
	}
	if err != nil {
		return err
	}
	next, err := fn(current)
	if err != nil || next == nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(next); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// localAccount is one line of DSM's local passwd or group file.
type localAccount struct {
	name string
	id   uint32
}

// readLocal reads a root-owned local account file that others cannot write.
// Any doubt is an error: a partial file must never look like a deletion.
func (s *Service) readLocal(path string) ([]localAccount, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !st.Mode().IsRegular() || st.Mode().Perm()&0o022 != 0 || !ok || sys.Uid != s.fileOwner || st.Size() > 64<<20 {
		return nil, fmt.Errorf("untrusted local account file %s", path)
	}
	var out []localAccount
	seen := map[string]bool{}
	lines := bufio.NewScanner(f)
	lines.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for lines.Scan() {
		line := lines.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) < 4 || fields[0] == "" {
			return nil, fmt.Errorf("malformed local account file %s", path)
		}
		id, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil || id == 1<<32-1 || seen[fields[0]] {
			return nil, fmt.Errorf("malformed local account file %s", path)
		}
		seen[fields[0]] = true
		out = append(out, localAccount{name: fields[0], id: uint32(id)})
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

const ledgerFile = "ledger.json"

type ledgerEntry struct {
	Name string `json:"name"`
	Gen  uint64 `json:"gen"`
}

type ledger struct {
	Version int                    `json:"version"`
	Epoch   string                 `json:"epoch"`
	Next    uint64                 `json:"next"`
	Users   map[string]ledgerEntry `json:"users"`
	Groups  map[string]ledgerEntry `json:"groups"`
}

func (l *ledger) valid() bool {
	if l.Version != 1 || len(l.Epoch) != 32 || l.Users == nil || l.Groups == nil || l.Next < 1 {
		return false
	}
	if _, err := hex.DecodeString(l.Epoch); err != nil {
		return false
	}
	for _, table := range []map[string]ledgerEntry{l.Users, l.Groups} {
		for id, e := range table {
			if n, err := strconv.ParseUint(id, 10, 32); err != nil || strconv.FormatUint(n, 10) != id || e.Name == "" || e.Gen < 1 || e.Gen >= l.Next {
				return false
			}
		}
	}
	return true
}

// localState is the local accounts and groups with their generations.
type localState struct {
	epoch  string
	users  map[uint32]ledgerEntry
	groups map[uint32]ledgerEntry
	byName map[string]uint32 // users
	gNames map[string]uint32 // groups
}

func (st *localState) generation(e ledgerEntry) string {
	return st.epoch + "." + strconv.FormatUint(e.Gen, 10)
}

// local reconciles the ledger with DSM's local passwd and group files and
// returns the result. Every account keeps its generation while its id and
// name stay together; a new id, a new name for an id, or an id that came back
// after it was missing gets a new generation. A missing or damaged ledger is
// replaced by a new epoch: refs from the old one resolve as unknown.
func (s *Service) local() (*localState, error) {
	users, err := s.readLocal(s.passwd)
	if err != nil {
		return nil, err
	}
	groups, err := s.readLocal(s.group)
	if err != nil {
		return nil, err
	}
	var st *localState
	err = s.transaction(ledgerFile, func(current []byte) ([]byte, error) {
		var l ledger
		if current == nil || json.Unmarshal(current, &l) != nil || !l.valid() {
			if current != nil {
				s.logf("directory: the local account ledger was damaged; older local references now resolve as unknown")
			}
			epoch := make([]byte, 16)
			if _, err := rand.Read(epoch); err != nil {
				return nil, err
			}
			l = ledger{Version: 1, Epoch: hex.EncodeToString(epoch), Next: 1, Users: map[string]ledgerEntry{}, Groups: map[string]ledgerEntry{}}
		}
		old, _ := json.Marshal(l)
		l.Users = reconcile(&l, l.Users, users)
		l.Groups = reconcile(&l, l.Groups, groups)
		st = &localState{epoch: l.Epoch, users: map[uint32]ledgerEntry{}, groups: map[uint32]ledgerEntry{}, byName: map[string]uint32{}, gNames: map[string]uint32{}}
		for id, e := range l.Users {
			n, _ := strconv.ParseUint(id, 10, 32)
			st.users[uint32(n)], st.byName[e.Name] = e, uint32(n)
		}
		for id, e := range l.Groups {
			n, _ := strconv.ParseUint(id, 10, 32)
			st.groups[uint32(n)], st.gNames[e.Name] = e, uint32(n)
		}
		next, err := json.Marshal(l)
		if err != nil || bytes.Equal(next, old) && current != nil && bytes.Equal(bytes.TrimSpace(current), old) {
			return nil, err
		}
		return next, nil
	})
	if err != nil {
		return nil, err
	}
	return st, nil
}

func reconcile(l *ledger, table map[string]ledgerEntry, current []localAccount) map[string]ledgerEntry {
	next := make(map[string]ledgerEntry, len(current))
	for _, a := range current {
		id := strconv.FormatUint(uint64(a.id), 10)
		if e, ok := table[id]; ok && e.Name == a.name {
			next[id] = e
			continue
		}
		next[id] = ledgerEntry{Name: a.name, Gen: l.Next}
		l.Next++
	}
	return next
}

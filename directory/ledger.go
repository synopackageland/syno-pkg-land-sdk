package directory

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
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

// localAccount is one line of DSM's local passwd or group file. gecos is the
// full name of a passwd line.
type localAccount struct {
	name  string
	id    uint32
	gecos string
}

// snapshot is one read of a local account file. complete means the read
// cannot have caught a write half way: the file ends with a newline, and its
// inode, size and times were the same before and after reading. A file that
// does not end with a newline loses its last, partial line.
type snapshot struct {
	accounts []localAccount
	raw      []byte
	complete bool
}

// readLocal reads a root-owned local account file that others cannot write.
// Any other doubt is an error.
func (s *Service) readLocal(path string) (snapshot, error) {
	f, err := os.Open(path)
	if err != nil {
		return snapshot{}, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return snapshot{}, err
	}
	sys, ok := before.Sys().(*syscall.Stat_t)
	if !before.Mode().IsRegular() || before.Mode().Perm()&0o022 != 0 || !ok || sys.Uid != s.fileOwner || before.Size() > 64<<20 {
		return snapshot{}, fmt.Errorf("untrusted local account file %s", path)
	}
	raw, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		return snapshot{}, err
	}
	after, err := f.Stat()
	if err != nil {
		return snapshot{}, err
	}
	named, err := os.Stat(path)
	if err != nil {
		return snapshot{}, err
	}
	snap := snapshot{raw: raw, complete: os.SameFile(before, named) && sameTimes(before, after) && sameTimes(before, named) &&
		before.Size() == int64(len(raw)) && after.Size() == int64(len(raw)) && (len(raw) == 0 || raw[len(raw)-1] == '\n')}
	text := string(raw)
	if !strings.HasSuffix(text, "\n") {
		if i := strings.LastIndexByte(text, '\n'); i >= 0 {
			text = text[:i+1]
		} else {
			text = ""
		}
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) < 4 || fields[0] == "" {
			return snapshot{}, fmt.Errorf("malformed local account file %s", path)
		}
		id, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil || id == 1<<32-1 || seen[fields[0]] {
			return snapshot{}, fmt.Errorf("malformed local account file %s", path)
		}
		seen[fields[0]] = true
		a := localAccount{name: fields[0], id: uint32(id)}
		if len(fields) >= 7 {
			a.gecos = fields[4]
		}
		snap.accounts = append(snap.accounts, a)
	}
	return snap, nil
}

func sameTimes(a, b os.FileInfo) bool {
	x, okA := a.Sys().(*syscall.Stat_t)
	y, okB := b.Sys().(*syscall.Stat_t)
	return okA && okB && a.ModTime().Equal(b.ModTime()) && changeTime(x) == changeTime(y) && x.Ino == y.Ino && a.Size() == b.Size()
}

// deletionConfirmDelay spaces the second read that must agree before an
// account that left a local file is accepted as deleted.
const deletionConfirmDelay = 100 * time.Millisecond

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
// users and groups hold every ledger entry, also those kept while a
// disappearance is not confirmed; present tells which are in the files now.
type localState struct {
	epoch    string
	users    map[uint32]ledgerEntry
	groups   map[uint32]ledgerEntry
	present  map[uint32]bool // users
	gPresent map[uint32]bool // groups
	byName   map[string]uint32
	gNames   map[string]uint32
	gecos    map[uint32]string
}

func (st *localState) generation(e ledgerEntry) string {
	return st.epoch + "." + strconv.FormatUint(e.Gen, 10)
}

// user and group return a present entry.
func (st *localState) user(id uint32) (ledgerEntry, bool) {
	e, ok := st.users[id]
	return e, ok && st.present[id]
}

func (st *localState) group(id uint32) (ledgerEntry, bool) {
	e, ok := st.groups[id]
	return e, ok && st.gPresent[id]
}

// local reconciles the ledger with DSM's local passwd and group files and
// returns the result. The files are read under the ledger's lock, so no
// process writes a ledger from an older read. Every account keeps its
// generation while its id and name stay together; a new id, a new name for an
// id, or an id that came back after it was deleted gets a new generation.
// An account that left a file counts as deleted only when the read was
// complete and a second read a moment later agrees; until then it is kept,
// and resolves as unknown. A missing or damaged ledger is replaced by a new
// epoch: refs from the old one resolve as unknown.
func (s *Service) local() (*localState, error) {
	var st *localState
	err := s.transaction(ledgerFile, func(current []byte) ([]byte, error) {
		users, err := s.readLocal(s.passwd)
		if err != nil {
			return nil, err
		}
		groups, err := s.readLocal(s.group)
		if err != nil {
			return nil, err
		}
		if s.afterRead != nil {
			s.afterRead()
		}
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
		var userPresent, groupPresent map[uint32]bool
		l.Users, userPresent, err = s.reconcile(&l, l.Users, users, s.passwd)
		if err != nil {
			return nil, err
		}
		l.Groups, groupPresent, err = s.reconcile(&l, l.Groups, groups, s.group)
		if err != nil {
			return nil, err
		}
		st = &localState{epoch: l.Epoch, users: map[uint32]ledgerEntry{}, groups: map[uint32]ledgerEntry{}, present: userPresent, gPresent: groupPresent,
			byName: map[string]uint32{}, gNames: map[string]uint32{}, gecos: map[uint32]string{}}
		for id, e := range l.Users {
			n, _ := strconv.ParseUint(id, 10, 32)
			st.users[uint32(n)] = e
		}
		for id, e := range l.Groups {
			n, _ := strconv.ParseUint(id, 10, 32)
			st.groups[uint32(n)] = e
		}
		for _, a := range users.accounts {
			st.byName[a.name], st.gecos[a.id] = a.id, a.gecos
		}
		for _, a := range groups.accounts {
			st.gNames[a.name] = a.id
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

// reconcile gives each account of snap its generation and drops a ledger
// entry only for a confirmed deletion. It returns the new table and which ids
// are present now.
func (s *Service) reconcile(l *ledger, table map[string]ledgerEntry, snap snapshot, path string) (map[string]ledgerEntry, map[uint32]bool, error) {
	next := make(map[string]ledgerEntry, len(snap.accounts))
	present := make(map[uint32]bool, len(snap.accounts))
	for _, a := range snap.accounts {
		id := strconv.FormatUint(uint64(a.id), 10)
		present[a.id] = true
		if e, ok := table[id]; ok && e.Name == a.name {
			next[id] = e
			continue
		}
		next[id] = ledgerEntry{Name: a.name, Gen: l.Next}
		l.Next++
	}
	missing := false
	for id := range table {
		if _, ok := next[id]; !ok {
			missing = true
			break
		}
	}
	if !missing {
		return next, present, nil
	}
	confirmed := false
	if snap.complete {
		if s.beforeConfirm != nil {
			s.beforeConfirm()
		}
		time.Sleep(s.confirmDelay)
		again, err := s.readLocal(path)
		if err != nil {
			return nil, nil, err
		}
		confirmed = again.complete && bytes.Equal(again.raw, snap.raw)
	}
	if !confirmed {
		for id, e := range table {
			if _, ok := next[id]; !ok {
				next[id] = e
			}
		}
	}
	return next, present, nil
}

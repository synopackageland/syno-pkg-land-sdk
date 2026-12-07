package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"sort"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/secret"
)

// IdempotencyKeyHeader lets a client retry a write call without running it
// twice. See Server.EnableIdempotency.
const IdempotencyKeyHeader = "Idempotency-Key"

// IdempotentReplayedHeader answers "false" on a call the SDK ran and stored
// under an Idempotency-Key and "true" on a stored reply. It is absent when
// the SDK did not apply the key (a read method, an App without
// EnableIdempotency, or an older SDK).
const IdempotentReplayedHeader = "Idempotent-Replayed"

// Idempotency bounds.
const (
	// IdempotencyTTL is how long a stored reply answers a repeated key.
	IdempotencyTTL = 24 * time.Hour
	// MaxIdempotencyEntries bounds the stored keys of one App; the oldest
	// finished entries go first when it is reached.
	MaxIdempotencyEntries = 1024
	// MaxIdempotencyResultBytes bounds one stored reply. A larger reply is
	// kept only as its size and SHA-256; a repeat answers
	// idempotency_result_too_large with them.
	MaxIdempotencyResultBytes = 64 << 10
	// idempotencyLease is how long after the request deadline a running
	// entry still counts as in progress, before it is reported unknown.
	idempotencyLease = time.Minute
)

var idempotencyKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// IdempotencyStore keeps Idempotency-Key replies in a private directory of
// the App, normally "idempotency" in the package's data directory. One file
// per caller and key: creating it claims the key, so concurrent processes
// (CGI and daemon ingress) run a key once. It is created on first use with
// mode 0700 and refused when it is a symlink, belongs to another account or
// is readable by one.
type IdempotencyStore struct {
	dir        string
	now        func() time.Time
	ttl        time.Duration
	maxEntries int
}

// NewIdempotencyStore keeps replies in dir.
func NewIdempotencyStore(dir string) *IdempotencyStore {
	return &IdempotencyStore{dir: dir, now: time.Now, ttl: IdempotencyTTL, maxEntries: MaxIdempotencyEntries}
}

var errUnsafeIdempotencyDir = errors.New("idempotency store is not private to the package account")

type idempotencyRecord struct {
	Version   int       `json:"v"`
	User      string    `json:"user"`
	Method    string    `json:"method"`
	Params    string    `json:"params"`
	Created   time.Time `json:"created"`
	LeaseEnds time.Time `json:"lease_ends"`
	Done      bool      `json:"done"`
	// Reply is the complete response body the first call wrote.
	Reply json.RawMessage `json:"reply,omitempty"`
	// ReplyBytes and ReplySHA256 describe a reply too large to keep.
	ReplyBytes  int    `json:"reply_bytes,omitempty"`
	ReplySHA256 string `json:"reply_sha256,omitempty"`
}

// idempotencyClaim is the outcome of begin: either the caller runs the call
// and finishes the claim, or replay holds the answer.
type idempotencyClaim struct {
	store  *IdempotencyStore
	name   string
	record idempotencyRecord
}

func (s *IdempotencyStore) open() (*os.Root, error) {
	if err := os.Mkdir(s.dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(s.dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 || !ownedByProcess(info) {
		return nil, errUnsafeIdempotencyDir
	}
	return os.OpenRoot(s.dir)
}

func idempotencyName(user, key string) string {
	sum := sha256.Sum256([]byte(user + "\x00" + key))
	return hex.EncodeToString(sum[:]) + ".json"
}

func readIdempotencyRecord(root *os.Root, name string) (idempotencyRecord, error) {
	var rec idempotencyRecord
	f, err := root.Open(name)
	if err != nil {
		return rec, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return rec, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || !ownedByProcess(info) {
		return rec, errUnsafeIdempotencyDir
	}
	raw, err := io.ReadAll(io.LimitReader(f, 2*MaxIdempotencyResultBytes))
	if err != nil {
		return rec, err
	}
	if json.Unmarshal(raw, &rec) != nil || rec.Version != 1 {
		return rec, errors.New("idempotency record unreadable")
	}
	return rec, nil
}

func writeIdempotencyRecord(root *os.Root, name string, rec idempotencyRecord, exclusive bool) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if exclusive {
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(raw)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = root.Remove(name)
		}
		return err
	}
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	tmp := "." + hex.EncodeToString(nonce) + ".tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}

func (s *IdempotencyStore) expired(rec idempotencyRecord, now time.Time) bool {
	return now.Sub(rec.Created) >= s.ttl
}

// begin claims key for user's call of method with the params digest, or
// returns the stored answer of an earlier call with the same key.
func (s *IdempotencyStore) begin(ctx context.Context, user, method, key, params string) (*idempotencyClaim, *Error) {
	if err := secret.RefusePersistence(ctx); err != nil {
		return nil, &Error{"idempotency_unavailable", "this request cannot be stored for an Idempotency-Key"}
	}
	root, err := s.open()
	if err != nil {
		return nil, idempotencyUnavailable
	}
	defer root.Close()
	now := s.now().UTC()
	lease := now.Add(DefaultRequestTimeout)
	if d, ok := ctx.Deadline(); ok {
		lease = d.UTC()
	}
	name := idempotencyName(user, key)
	rec := idempotencyRecord{Version: 1, User: user, Method: method, Params: params, Created: now, LeaseEnds: lease.Add(idempotencyLease)}
	for attempt := 0; attempt < 2; attempt++ {
		if attempt == 0 {
			s.prune(root, now)
		}
		err := writeIdempotencyRecord(root, name, rec, true)
		if err == nil {
			return &idempotencyClaim{store: s, name: name, record: rec}, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, idempotencyUnavailable
		}
		prior, err := readIdempotencyRecord(root, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, idempotencyUnavailable
		}
		if s.expired(prior, now) {
			_ = root.Remove(name)
			continue
		}
		if prior.User != user || prior.Method != method || prior.Params != params {
			return nil, &Error{"idempotency_conflict", "this Idempotency-Key was already used for a different call; use a new key"}
		}
		if !prior.Done {
			if now.Before(prior.LeaseEnds) {
				return nil, &Error{"idempotency_in_progress", "a call with this Idempotency-Key is still running; retry later"}
			}
			return nil, &Error{"idempotency_unknown", "an earlier call with this Idempotency-Key ended without a recorded reply; check the App before retrying with a new key"}
		}
		return &idempotencyClaim{store: s, name: name, record: prior}, nil
	}
	return nil, idempotencyUnavailable
}

var idempotencyUnavailable = &Error{"idempotency_unavailable", "the Idempotency-Key store is unavailable; retry later"}

// finish stores the reply of a call that ran under the claim.
func (c *idempotencyClaim) finish(reply []byte) {
	root, err := c.store.open()
	if err != nil {
		return
	}
	defer root.Close()
	rec := c.record
	rec.Done = true
	if len(reply) <= MaxIdempotencyResultBytes && json.Valid(reply) {
		rec.Reply = json.RawMessage(reply)
	} else {
		sum := sha256.Sum256(reply)
		rec.ReplyBytes, rec.ReplySHA256 = len(reply), hex.EncodeToString(sum[:])
	}
	_ = writeIdempotencyRecord(root, c.name, rec, false)
}

// prune removes entries last written more than the TTL ago and, at the
// entry limit, the least recently written ones that cannot still be
// running. It reads only directory metadata; begin checks a record's own
// creation time before it answers from it.
func (s *IdempotencyStore) prune(root *os.Root, now time.Time) {
	dir, err := root.Open(".")
	if err != nil {
		return
	}
	entries, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return
	}
	type entry struct {
		name     string
		modified time.Time
	}
	var kept []entry
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name, age := e.Name(), now.Sub(info.ModTime())
		switch {
		case name[0] == '.':
			if age > time.Hour {
				_ = root.Remove(name)
			}
		case age >= s.ttl:
			_ = root.Remove(name)
		default:
			kept = append(kept, entry{name, info.ModTime()})
		}
	}
	if len(kept) < s.maxEntries {
		return
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].modified.Before(kept[j].modified) })
	settled := now.Add(-DefaultRequestTimeout - idempotencyLease)
	for i := 0; i < len(kept) && len(kept)-i >= s.maxEntries && kept[i].modified.Before(settled); i++ {
		_ = root.Remove(kept[i].name)
	}
}

// writeReplay answers with the stored reply of the claim's first call.
func (c *idempotencyClaim) writeReplay(w http.ResponseWriter) {
	w.Header().Set(IdempotentReplayedHeader, "true")
	rec := c.record
	if rec.Reply == nil {
		writeError(w, WithDetails(&Error{"idempotency_result_too_large", "the first call with this Idempotency-Key finished, but its reply was too large to keep"},
			map[string]any{"bytes": rec.ReplyBytes, "sha256": rec.ReplySHA256}))
		return
	}
	var envelope struct {
		Error *BatchError `json:"error"`
	}
	if json.Unmarshal(rec.Reply, &envelope) == nil && envelope.Error != nil {
		noteCode(w, envelope.Error.Code)
	}
	// Storing compacts the reply and drops the encoder's final newline.
	writePayload(w, http.StatusOK, append(append([]byte(nil), rec.Reply...), '\n'))
}

// EnableIdempotency honors IdempotencyKeyHeader on the App's write methods
// (operation effect "write" or "destructive"), storing replies in store. It
// needs the operation effects, so the Server must come from
// NewServerWithOperations. Without it the header is ignored, as by SDKs
// before 0.53.80.
//
// A signed-in caller's first call with a key runs and its reply, success or
// refusal, is stored with the caller, the method and the SHA-256 of the
// canonical params for IdempotencyTTL. A repeat by the same caller with the
// same key, method and params answers that reply without running the
// handler, with IdempotentReplayedHeader "true". A different method or params
// is refused with idempotency_conflict. Read methods, public calls without a
// signed-in caller and SDK methods ignore the key. Transfer, raw HTTP and
// response-writing methods with a key are refused, as is a batch with a key
// that includes a write.
func (s *Server) EnableIdempotency(store *IdempotencyStore) error {
	if store == nil || store.dir == "" {
		return errors.New("api.EnableIdempotency needs a store directory")
	}
	if s.effects == nil {
		return errors.New("api.EnableIdempotency needs a server from NewServerWithOperations")
	}
	s.idempotency = store
	return nil
}

func (s *Server) writes(method string) bool {
	effect := s.effects[method]
	return effect == "write" || effect == "destructive"
}

// idempotencyKeyOf returns the request's key when the SDK applies one to
// method, or an error for a key it must refuse.
func (s *Server) idempotencyKeyOf(r *http.Request, method string, caller Caller) (string, *Error) {
	values := r.Header.Values(IdempotencyKeyHeader)
	if s.idempotency == nil || len(values) == 0 || !s.writes(method) || !caller.Authenticated() {
		return "", nil
	}
	if len(values) > 1 || !idempotencyKey.MatchString(values[0]) {
		return "", BadRequest("invalid " + IdempotencyKeyHeader + " header")
	}
	return values[0], nil
}

func operationEffects(registry []byte) (map[string]string, error) {
	var doc operationRegistry
	if err := json.Unmarshal(registry, &doc); err != nil {
		return nil, err
	}
	effects := make(map[string]string, len(doc.Operations))
	for name, op := range doc.Operations {
		effects[name] = op.Effect
	}
	return effects, nil
}

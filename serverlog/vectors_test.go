package serverlog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The vectors are shared with the Node and Python runtimes
// (node/test/serverlog.test.ts, python/tests/test_serverlog.py), so the
// three cannot drift.
type vectors struct {
	Tokens [][2]any `json:"tokens"`
	Keys   [][2]any `json:"keys"`
	Causes [][2]any `json:"causes"`
	Refs   [][2]any `json:"refs"`
	Lines  []struct {
		Time, Level, Event, Want string
		Pairs                    [][2]any
	} `json:"lines"`
	Folding []struct {
		Name  string
		Steps []struct {
			At                                  int64
			Call, Op, Ref, Cause, Code, WantRef string
			Version, Reason                     string
			MS, DownMS                          int64
			Failures                            int
			Pairs                               [][2]any
		}
		Want []string
	} `json:"folding"`
	DetailState struct {
		Now, Boot string
		Declared  []string
		ByteLimit int64 `json:"byte_limit"`
		Cases     []struct {
			Name string
			File *string
			Want []string
		}
	} `json:"detail_state"`
}

func loadVectors(t *testing.T) vectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	// Field names with underscores.
	var named struct {
		Folding []struct {
			Steps []struct {
				WantRef string `json:"want_ref"`
				DownMS  int64  `json:"down_ms"`
			}
		}
	}
	if err := json.Unmarshal(raw, &named); err != nil {
		t.Fatal(err)
	}
	for i := range v.Folding {
		for j := range v.Folding[i].Steps {
			v.Folding[i].Steps[j].WantRef = named.Folding[i].Steps[j].WantRef
			v.Folding[i].Steps[j].DownMS = named.Folding[i].Steps[j].DownMS
		}
	}
	return v
}

// goValue turns a JSON value into what an App passes: integers as int64.
func goValue(v any) any {
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return i
		}
		f, _ := n.Float64()
		return f
	}
	return v
}

func goPairs(p [][2]any) []any {
	out := make([]any, 0, 2*len(p))
	for _, kv := range p {
		out = append(out, kv[0], goValue(kv[1]))
	}
	return out
}

func TestVectorsValues(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.Tokens {
		if got := Token(c[0].(string)); got != c[1].(bool) {
			t.Errorf("Token(%q) = %v", c[0], got)
		}
	}
	for _, c := range v.Keys {
		if got := validKey(c[0].(string)); got != c[1].(bool) {
			t.Errorf("key %q = %v", c[0], got)
		}
	}
	for _, c := range v.Causes {
		if got := validCause(c[0].(string)); got != c[1].(bool) {
			t.Errorf("cause %q = %v", c[0], got)
		}
	}
	for _, c := range v.Refs {
		if _, got := ParseRef(c[0].(string)); got != c[1].(bool) {
			t.Errorf("ParseRef(%q) = %v", c[0], got)
		}
	}
	for _, c := range v.Lines {
		at, err := time.Parse(time.RFC3339Nano, c.Time)
		if err != nil {
			t.Fatal(err)
		}
		l := newLine(at, c.Level, c.Event)
		l.pairs(goPairs(c.Pairs))
		if got := string(l.bytes()); got != c.Want+"\n" {
			t.Errorf("line\n got %q\nwant %q", got, c.Want)
		}
	}
	for i := 0; i < 20; i++ {
		if _, ok := ParseRef(string(NewRef())); !ok {
			t.Fatal("NewRef made a number ParseRef refuses")
		}
	}
}

func TestVectorsFolding(t *testing.T) {
	v := loadVectors(t)
	base := time.Date(2027, 1, 1, 9, 30, 0, 0, time.UTC)
	oldClock := clock
	defer func() { clock = oldClock; SetOutput(nil); folds = newFolder() }()
	for _, c := range v.Folding {
		var out bytes.Buffer
		SetOutput(&out)
		folds = newFolder()
		for _, s := range c.Steps {
			now := base.Add(time.Duration(s.At) * time.Millisecond)
			clock = func() time.Time { return now }
			ctx := context.Background()
			if s.Ref != "" {
				ctx = WithRef(ctx, Ref(s.Ref))
			}
			var got Ref
			switch s.Call {
			case "job_failed":
				got = JobFailed(ctx, s.Op, Cause(errors.New("x"), s.Cause))
			case "slow_action":
				got = SlowAction(ctx, s.Op, time.Duration(s.MS)*time.Millisecond, goPairs(s.Pairs)...)
			case "failed":
				got = Failed(ctx, s.Op, s.Code, s.Cause)
			case "job_recovered":
				JobRecovered(ctx, s.Op, time.Duration(s.DownMS)*time.Millisecond, s.Failures)
			case "job_finished":
				JobFinished(ctx, s.Op, time.Duration(s.MS)*time.Millisecond, goPairs(s.Pairs)...)
			case "started":
				Started(s.Version)
			case "stopped":
				Stopped(s.Reason)
			case "flush":
				Flush()
			default:
				t.Fatalf("%s: unknown call %q", c.Name, s.Call)
			}
			if s.WantRef != "" && string(got) != s.WantRef {
				t.Errorf("%s: at %d ref %s, want %s", c.Name, s.At, got, s.WantRef)
			}
		}
		Flush()
		if got := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n"); !slices.Equal(got, c.Want) {
			t.Errorf("%s:\n got %q\nwant %q", c.Name, got, c.Want)
		}
	}
}

func TestVectorsDetailState(t *testing.T) {
	v := loadVectors(t).DetailState
	now, err := time.Parse(time.RFC3339, v.Now)
	if err != nil {
		t.Fatal(err)
	}
	var cats []Category
	for _, id := range v.Declared {
		cats = append(cats, Category{ID: id, Label: map[string]string{"en": id}})
	}
	for _, c := range v.Cases {
		dir := t.TempDir()
		if c.File != nil {
			if err := os.WriteFile(filepath.Join(dir, stateFile), []byte(*c.File), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		d := Declare(cats...)
		d.SetByteLimit(v.ByteLimit)
		d.dir, d.boot, d.now = dir, v.Boot, func() time.Time { return now }
		s := d.load(true)
		got := []string{}
		if d.offReason(s) == "" {
			for _, x := range d.list {
				if x.On() {
					got = append(got, x.id)
				}
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, c.Want) {
			t.Errorf("%s: on %v, want %v", c.Name, got, c.Want)
		}
	}
}

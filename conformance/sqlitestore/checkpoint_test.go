package sqlitestore_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/sqlitestore"
)

type checkpoints struct {
	mu    sync.Mutex
	stats []sqlitestore.CheckpointStats
}

func (c *checkpoints) observe(v sqlitestore.CheckpointStats) {
	c.mu.Lock()
	c.stats = append(c.stats, v)
	c.mu.Unlock()
}

// await waits for a checkpoint that matches ok.
func (c *checkpoints) await(t *testing.T, ok func(sqlitestore.CheckpointStats) bool) sqlitestore.CheckpointStats {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		for _, v := range c.stats {
			if ok(v) {
				c.mu.Unlock()
				return v
			}
		}
		c.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t.Fatalf("no matching checkpoint in %+v", c.stats)
	return sqlitestore.CheckpointStats{}
}

func insertBlobs(t *testing.T, s *sqlitestore.Store, n int, durability sqlitestore.Durability) {
	t.Helper()
	for i := range n {
		if err := s.WriteWith(t.Context(), sqlitestore.WriteOptions{Durability: durability},
			func(ctx context.Context, tx sqlitestore.Tx) error {
				_, err := tx.ExecContext(ctx, "INSERT INTO blobs (body) VALUES (?)", strings.Repeat(fmt.Sprint(i%10), 8192))
				return err
			}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBackgroundCheckpointRunsOutsideTheWriter(t *testing.T) {
	var seen checkpoints
	s := openStore(t, sqlitestore.Options{BackgroundCheckpoint: true, AutoCheckpointPages: 16,
		Durability: sqlitestore.Full, ObserveCheckpoint: seen.observe})
	ctx := t.Context()
	if err := exec(ctx, s, "CREATE TABLE blobs (id INTEGER PRIMARY KEY, body BLOB)"); err != nil {
		t.Fatal(err)
	}
	writer := func(want map[string]int) {
		t.Helper()
		if err := s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
			for name, v := range want {
				if got := pragma(t, ctx, tx, name); got != v {
					return fmt.Errorf("writer %s = %d, want %d", name, got, v)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Commits never checkpoint, and FULL durability is unchanged.
	writer(map[string]int{"wal_autocheckpoint": 0, "synchronous": 2})
	insertBlobs(t, s, 64, sqlitestore.Full)
	v := seen.await(t, func(v sqlitestore.CheckpointStats) bool {
		return v.Mode == "PASSIVE" && v.Err == nil && v.CheckpointedFrames > 0
	})
	if v.Groups == 0 || v.Duration < 0 || v.Started.IsZero() {
		t.Fatalf("checkpoint stats = %+v", v)
	}
	// Exclusive work cannot leave the writer checkpointing on commit.
	if err := s.Exclusive(ctx, func(ctx context.Context, conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, "PRAGMA wal_autocheckpoint=1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	writer(map[string]int{"wal_autocheckpoint": 0})
	var rows int
	if err := s.Reader.QueryRowContext(ctx, "SELECT count(*) FROM blobs").Scan(&rows); err != nil || rows != 64 {
		t.Fatalf("rows = %d, %v", rows, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	seen.mu.Lock()
	after := len(seen.stats)
	seen.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	seen.mu.Lock()
	defer seen.mu.Unlock()
	if len(seen.stats) != after {
		t.Fatal("checkpointer ran after Close")
	}
}

func TestBackgroundCheckpointTruncatesAnIdleOversizedWAL(t *testing.T) {
	var seen checkpoints
	s := openStore(t, sqlitestore.Options{BackgroundCheckpoint: true, AutoCheckpointPages: 1,
		JournalSizeLimit: 4096, ObserveCheckpoint: seen.observe})
	ctx := t.Context()
	if err := exec(ctx, s, "CREATE TABLE blobs (id INTEGER PRIMARY KEY, body BLOB)"); err != nil {
		t.Fatal(err)
	}
	insertBlobs(t, s, 40, sqlitestore.Normal)
	// After a burst every frame is in the database and the WAL file is over
	// the limit: TRUNCATE empties it, and SQLite reports no frames left.
	seen.await(t, func(v sqlitestore.CheckpointStats) bool {
		return v.Mode == "TRUNCATE" && v.Err == nil && !v.Busy && v.LogFrames == 0
	})
}

func TestDefaultStoreCheckpointsOnCommit(t *testing.T) {
	s := openStore(t, sqlitestore.Options{ObserveCheckpoint: func(sqlitestore.CheckpointStats) {
		t.Error("checkpointer ran without BackgroundCheckpoint")
	}})
	if err := s.Write(t.Context(), func(ctx context.Context, tx sqlitestore.Tx) error {
		if got := pragma(t, ctx, tx, "wal_autocheckpoint"); got != 1000 {
			return fmt.Errorf("wal_autocheckpoint = %d", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A reader that always holds the newest snapshot keeps the writer from
// starting the WAL over, so SQLite's frame count grows across checkpoints
// that each copy only what the last groups added. The interval follows the
// added frames: it keeps growing instead of falling to one group.
func TestBackgroundCheckpointIntervalFollowsAddedFrames(t *testing.T) {
	var seen checkpoints
	s := openStore(t, sqlitestore.Options{BackgroundCheckpoint: true, AutoCheckpointPages: 64, ObserveCheckpoint: seen.observe})
	ctx := t.Context()
	if err := exec(ctx, s, "CREATE TABLE blobs (id INTEGER PRIMARY KEY, body BLOB)"); err != nil {
		t.Fatal(err)
	}
	reader, err := s.Reader.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	pin := func() {
		_, _ = reader.ExecContext(ctx, "ROLLBACK")
		var n int
		if _, err := reader.ExecContext(ctx, "BEGIN"); err != nil {
			t.Fatal(err)
		}
		if err := reader.QueryRowContext(ctx, "SELECT count(*) FROM blobs").Scan(&n); err != nil {
			t.Fatal(err)
		}
	}
	for range 600 {
		pin()
		if err := exec(ctx, s, "INSERT INTO blobs (body) VALUES (zeroblob(100))"); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = reader.ExecContext(ctx, "ROLLBACK")
	seen.mu.Lock()
	defer seen.mu.Unlock()
	var passive []sqlitestore.CheckpointStats
	for _, v := range seen.stats {
		if v.Mode == "PASSIVE" && v.Err == nil {
			passive = append(passive, v)
		}
	}
	if len(passive) < 3 {
		t.Fatalf("checkpoints = %+v", passive)
	}
	last := passive[len(passive)-1]
	if last.LogFrames <= 64 {
		t.Fatalf("the WAL started over (%d frames): the reader did not pin it, the test proves nothing", last.LogFrames)
	}
	// About one frame per group: 600 groups take a handful of checkpoints,
	// the later ones dozens of groups apart.
	if len(passive) > 20 || last.Groups < 16 {
		t.Fatalf("%d checkpoints for 600 one-frame groups, the last after %d groups", len(passive), last.Groups)
	}
	if last.AddedFrames < 1 || last.AddedFrames > last.LogFrames {
		t.Fatalf("added frames = %d of %d", last.AddedFrames, last.LogFrames)
	}
}

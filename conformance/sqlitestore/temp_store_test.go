package sqlitestore_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/synopackageland/syno-pkg-land-sdk/sqlitestore"
)

// openTempFiles counts this process's open SQLite temporary files (the
// unix VFS names them etilqs_ and unlinks them at once).
func openTempFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("no /proc/self/fd")
	}
	n := 0
	for _, e := range entries {
		if target, err := os.Readlink(filepath.Join("/proc/self/fd", e.Name())); err == nil && strings.Contains(target, "etilqs_") {
			n++
		}
	}
	return n
}

// spillStatementJournal runs two callbacks in one group, each changing more
// than 64 KiB of existing pages in its own savepoint, and reports the
// SQLite temporary files open while the second one ran.
func spillStatementJournal(t *testing.T, s *sqlitestore.Store) int {
	t.Helper()
	ctx := t.Context()
	release := make(chan struct{})
	blocked := make(chan struct{})
	go func() {
		// Hold the writer so both callbacks queue into one group.
		_ = s.Write(ctx, func(context.Context, sqlitestore.Tx) error {
			close(blocked)
			<-release
			return nil
		})
	}()
	<-blocked
	var wg sync.WaitGroup
	open := make([]int, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
				if _, err := tx.ExecContext(ctx, "UPDATE blobs SET body=upper(body)||'x'"); err != nil {
					return err
				}
				open[i] = openTempFiles(t)
				return nil
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	for s.PendingByPriority()[sqlitestore.Interactive] < 2 {
		runtime.Gosched()
	}
	close(release)
	wg.Wait()
	return max(open[0], open[1])
}

func TestWriterTempStoreMemoryKeepsStatementJournalsOffDisk(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("counts open files through /proc")
	}
	var configured int
	var mu sync.Mutex
	opts := func(memory bool) sqlitestore.Options {
		return sqlitestore.Options{WriterTempStoreMemory: memory, ConfigureWriter: func(ctx context.Context, conn *sql.Conn) error {
			mu.Lock()
			configured++
			mu.Unlock()
			_, err := conn.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS marks(k TEXT)")
			return err
		}}
	}
	for _, memory := range []bool{false, true} {
		s := openStore(t, opts(memory))
		ctx := t.Context()
		if err := exec(ctx, s, "CREATE TABLE blobs (id INTEGER PRIMARY KEY, body TEXT)"); err != nil {
			t.Fatal(err)
		}
		if err := exec(ctx, s, "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<64) INSERT INTO blobs(body) SELECT printf('%.3000c', 'a') FROM n"); err != nil {
			t.Fatal(err)
		}
		open := spillStatementJournal(t, s)
		if !memory {
			if open == 0 {
				t.Fatal("a statement journal over 64 KiB did not spill to a file with FILE temporary storage; the test proves nothing")
			}
			continue
		}
		if open != 0 {
			t.Fatalf("writer opened %d temporary files with WriterTempStoreMemory", open)
		}
		mode := func(q interface {
			QueryRowContext(context.Context, string, ...any) *sql.Row
		}) (temp int, marks error) {
			if err := q.QueryRowContext(ctx, "PRAGMA temp_store").Scan(&temp); err != nil {
				t.Fatal(err)
			}
			var n int
			return temp, q.QueryRowContext(ctx, "SELECT count(*) FROM temp.marks").Scan(&n)
		}
		// Groups run in memory; exclusive work runs with files; both see
		// the connection's TEMP schema; readers keep FILE.
		if err := s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
			if temp, err := mode(tx); temp != 2 || err != nil {
				t.Errorf("group temp_store = %d, TEMP schema: %v", temp, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := s.Exclusive(ctx, func(ctx context.Context, conn *sql.Conn) error {
			if temp, err := mode(conn); temp != 1 || err != nil {
				t.Errorf("exclusive temp_store = %d, TEMP schema: %v", temp, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
			if temp, err := mode(tx); temp != 2 || err != nil {
				t.Errorf("group after exclusive temp_store = %d, TEMP schema: %v", temp, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		var temp int
		if err := s.Reader.QueryRowContext(ctx, "PRAGMA temp_store").Scan(&temp); err != nil || temp != 1 {
			t.Fatalf("reader temp_store = %d, %v", temp, err)
		}
	}
}

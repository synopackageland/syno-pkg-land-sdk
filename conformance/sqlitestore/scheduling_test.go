package sqlitestore_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/sqlitestore"
)

// hold occupies the writer until the returned release is called.
func hold(t *testing.T, s *sqlitestore.Store) (release func(), done chan error) {
	t.Helper()
	started, gate, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- s.Write(t.Context(), func(context.Context, sqlitestore.Tx) error {
			close(started)
			<-gate
			return nil
		})
	}()
	<-started
	return func() { close(gate) }, done
}

func pragma(t *testing.T, ctx context.Context, q sqlitestore.Tx, name string) int {
	t.Helper()
	var v int
	if err := q.QueryRowContext(ctx, "PRAGMA "+name).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Writes of both durabilities that wait together share one commit at the
// stronger one: no write commits weaker than it asked.
func TestMixedDurabilitiesShareAFullCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var stats []sqlitestore.WriteStats
		s := openStore(t, sqlitestore.Options{Observe: func(v sqlitestore.WriteStats) {
			mu.Lock()
			stats = append(stats, v)
			mu.Unlock()
		}})
		ctx := t.Context()
		release, first := hold(t, s)
		results := make(chan error, 6)
		for i := range 6 {
			durability := sqlitestore.Durability(i % 2)
			go func() {
				results <- s.WriteWith(ctx, sqlitestore.WriteOptions{Durability: durability},
					func(ctx context.Context, tx sqlitestore.Tx) error {
						if got := pragma(t, ctx, tx, "synchronous"); got != int(sqlitestore.Full)+1 {
							return fmt.Errorf("durability %d commits with synchronous=%d, want FULL", durability, got)
						}
						_, err := tx.ExecContext(ctx, "INSERT INTO records VALUES (?)", i)
						return err
					})
			}()
			synctest.Wait()
		}
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		for range 6 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		count(t, s.Reader, 6)
		mu.Lock()
		shared := 0
		for _, v := range stats {
			if v.GroupSize == 6 {
				shared++
			}
		}
		mu.Unlock()
		if shared != 6 {
			t.Fatalf("%d writes in a group of six, want all six in one commit", shared)
		}
		// The Store default applies again after a stronger group.
		if err := s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
			if got := pragma(t, ctx, tx, "synchronous"); got != 1 {
				return fmt.Errorf("default write runs with synchronous=%d", got)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}

// Urgent and Interactive writes that queue while a commit runs share the
// next commit, whatever priority it was dispatched for; Background writes
// join only a group dispatched for Background.
func TestWaitingRequestsShareTheNextCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		groups := map[sqlitestore.Priority][]int{}
		s := openStore(t, sqlitestore.Options{Observe: func(v sqlitestore.WriteStats) {
			mu.Lock()
			groups[v.Priority] = append(groups[v.Priority], v.GroupSize)
			mu.Unlock()
		}})
		ctx := t.Context()
		release, first := hold(t, s)
		mu.Lock()
		clear(groups) // the Store's own setup
		mu.Unlock()
		var order []sqlitestore.Priority
		results := make(chan error, 7)
		submit := func(p sqlitestore.Priority, d sqlitestore.Durability) {
			go func() {
				results <- s.WriteWith(ctx, sqlitestore.WriteOptions{Priority: p, Durability: d},
					func(context.Context, sqlitestore.Tx) error {
						mu.Lock()
						order = append(order, p)
						mu.Unlock()
						return nil
					})
			}()
			synctest.Wait()
		}
		for range 3 {
			submit(sqlitestore.Background, sqlitestore.Normal)
		}
		submit(sqlitestore.Urgent, sqlitestore.Normal)
		for range 3 {
			submit(sqlitestore.Interactive, sqlitestore.Full)
		}
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		for range 7 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		// The Urgent group took the three Interactive writes; the Background
		// writes committed after it, in a group of their own.
		want := []sqlitestore.Priority{sqlitestore.Urgent, sqlitestore.Interactive, sqlitestore.Interactive, sqlitestore.Interactive,
			sqlitestore.Background, sqlitestore.Background, sqlitestore.Background}
		slices.Sort(groups[sqlitestore.Interactive]) // the held write's group of one first
		if !slices.Equal(order, want) || !slices.Equal(groups[sqlitestore.Urgent], []int{4}) ||
			!slices.Equal(groups[sqlitestore.Interactive], []int{1, 4, 4, 4}) || !slices.Equal(groups[sqlitestore.Background], []int{3, 3, 3}) {
			t.Fatalf("order %v, group sizes %v; want one group of Urgent and Interactive, then Background", order, groups)
		}
	})
}

// A Background group takes the requests that wait with it.
func TestBackgroundGroupTakesWaitingRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var sizes []int
		s := openStore(t, sqlitestore.Options{Observe: func(v sqlitestore.WriteStats) {
			mu.Lock()
			sizes = append(sizes, v.GroupSize)
			mu.Unlock()
		}})
		ctx := t.Context()
		// The held write is Interactive, so Background runs next.
		release, first := hold(t, s)
		mu.Lock()
		sizes = nil // the Store's own setup
		mu.Unlock()
		results := make(chan error, 2)
		for _, p := range []sqlitestore.Priority{sqlitestore.Background, sqlitestore.Interactive} {
			go func() {
				results <- s.WriteWith(ctx, sqlitestore.WriteOptions{Priority: p}, func(context.Context, sqlitestore.Tx) error { return nil })
			}()
			synctest.Wait()
		}
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		slices.Sort(sizes) // the held write's group of one first
		if !slices.Equal(sizes, []int{1, 2, 2}) {
			t.Fatalf("group sizes %v, want the Background write and the request in one group", sizes)
		}
	})
}

func TestStoreDurabilityIsAFloor(t *testing.T) {
	s := openStore(t, sqlitestore.Options{Durability: sqlitestore.Full})
	if err := s.WriteWith(t.Context(), sqlitestore.WriteOptions{Durability: sqlitestore.Normal},
		func(ctx context.Context, tx sqlitestore.Tx) error {
			if got := pragma(t, ctx, tx, "synchronous"); got != 2 {
				return fmt.Errorf("synchronous = %d, want FULL", got)
			}
			return nil
		}); err != nil {
		t.Fatal(err)
	}
}

func TestPriorityOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := openStore(t, sqlitestore.Options{MaxBatchItems: 1})
		ctx := t.Context()
		release, first := hold(t, s)
		var mu sync.Mutex
		var order []string
		results := make(chan error, 6)
		for _, item := range []struct {
			name     string
			priority sqlitestore.Priority
		}{
			{"b1", sqlitestore.Background}, {"b2", sqlitestore.Background}, {"b3", sqlitestore.Background},
			{"i1", sqlitestore.Interactive}, {"i2", sqlitestore.Interactive}, {"u", sqlitestore.Urgent},
		} {
			go func() {
				results <- s.WriteWith(ctx, sqlitestore.WriteOptions{Priority: item.priority},
					func(context.Context, sqlitestore.Tx) error {
						mu.Lock()
						order = append(order, item.name)
						mu.Unlock()
						return nil
					})
			}()
			synctest.Wait()
		}
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		for range 6 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		// Urgent first; then Interactive and Background alternate, starting
		// with Background because the held write was Interactive.
		if want := []string{"u", "b1", "i1", "b2", "i2", "b3"}; !slices.Equal(order, want) {
			t.Fatalf("order = %v, want %v", order, want)
		}
	})
}

func TestQueueLimitIsPerPriority(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := openStore(t, sqlitestore.Options{QueueSize: 1})
		ctx := t.Context()
		release, first := hold(t, s)
		queued := make(chan error, 1)
		go func() { queued <- exec(ctx, s, "INSERT INTO records VALUES (1)") }()
		synctest.Wait()
		if got := s.Pending(); got != 1 {
			t.Fatalf("Pending = %d, want 1", got)
		}
		waiting := make(chan error, 1)
		go func() { waiting <- exec(ctx, s, "INSERT INTO records VALUES (2)") }()
		urgent := make(chan error, 1)
		go func() {
			urgent <- s.WriteWith(ctx, sqlitestore.WriteOptions{Priority: sqlitestore.Urgent},
				func(ctx context.Context, tx sqlitestore.Tx) error {
					_, err := tx.ExecContext(ctx, "INSERT INTO records VALUES (3)")
					return err
				})
		}()
		synctest.Wait()
		release()
		for _, done := range []chan error{first, queued, waiting, urgent} {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		count(t, s.Reader, 3)
	})
}

func TestAfterCommitRunsOnlyForCommittedWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := openStore(t, sqlitestore.Options{})
		ctx := t.Context()
		if err := sqlitestore.AfterCommit(ctx, func() {}); err == nil {
			t.Fatal("AfterCommit outside a write callback succeeded")
		}
		release, first := hold(t, s)
		var mu sync.Mutex
		var ran []string
		var visible []int
		record := func(name string) func() {
			return func() {
				mu.Lock()
				defer mu.Unlock()
				ran = append(ran, name)
				var n int
				if err := s.Reader.QueryRowContext(context.Background(), "SELECT count(*) FROM records").Scan(&n); err != nil {
					t.Error(err)
				}
				visible = append(visible, n)
			}
		}
		refused := errors.New("refused")
		results := make(chan error, 3)
		for _, item := range []struct {
			id  int
			err error
		}{{1, nil}, {2, refused}, {3, nil}} {
			go func() {
				results <- s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
					if _, err := tx.ExecContext(ctx, "INSERT INTO records VALUES (?)", item.id); err != nil {
						return err
					}
					if err := sqlitestore.AfterCommit(ctx, record(fmt.Sprint(item.id, "a"))); err != nil {
						return err
					}
					if err := sqlitestore.AfterCommit(ctx, record(fmt.Sprint(item.id, "b"))); err != nil {
						return err
					}
					return item.err
				})
			}()
			synctest.Wait()
		}
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		for range 3 {
			if err := <-results; err != nil && !errors.Is(err, refused) {
				t.Fatal(err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if want := []string{"1a", "1b", "3a", "3b"}; !slices.Equal(ran, want) {
			t.Fatalf("hooks = %v, want %v", ran, want)
		}
		for _, n := range visible {
			if n != 2 {
				t.Fatalf("hook saw %d committed rows, want the group's 2", n)
			}
		}
	})
}

func TestAfterCommitPanicReachesItsCaller(t *testing.T) {
	s := openStore(t, sqlitestore.Options{})
	defer func() {
		if p := recover(); p != "hook" {
			t.Fatalf("panic = %v", p)
		}
		count(t, s.Reader, 1)
	}()
	_ = s.Write(t.Context(), func(ctx context.Context, tx sqlitestore.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO records VALUES (1)"); err != nil {
			return err
		}
		return sqlitestore.AfterCommit(ctx, func() { panic("hook") })
	})
	t.Fatal("hook panic was not re-raised")
}

func TestExclusiveRunsOutsideTransactionsAndRestoresSettings(t *testing.T) {
	s := openStore(t, sqlitestore.Options{})
	ctx := t.Context()
	if err := exec(ctx, s, "INSERT INTO records VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	if err := s.Exclusive(ctx, func(ctx context.Context, conn *sql.Conn) error {
		for _, q := range []string{"BEGIN IMMEDIATE", "INSERT INTO records VALUES (2)", "COMMIT", "VACUUM",
			"PRAGMA synchronous=OFF", "PRAGMA foreign_keys=OFF", "BEGIN", "INSERT INTO records VALUES (3)"} {
			if _, err := conn.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		// The open transaction is left behind deliberately.
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	count(t, s.Reader, 2)
	if err := s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
		if pragma(t, ctx, tx, "synchronous") != 1 || pragma(t, ctx, tx, "foreign_keys") != 1 {
			return errors.New("exclusive work changed the writer's settings")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
		return s.Exclusive(ctx, func(context.Context, *sql.Conn) error { return nil })
	}); err == nil {
		t.Fatal("exclusive work queued from a write callback")
	}
	if err := s.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestConfigureWriterPreparesEachConnection(t *testing.T) {
	calls := 0
	s := openStore(t, sqlitestore.Options{ConfigureWriter: func(ctx context.Context, conn *sql.Conn) error {
		calls++
		_, err := conn.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS seen (id INTEGER)")
		return err
	}})
	ctx := t.Context()
	if err := s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO temp.seen VALUES (1)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("ConfigureWriter ran %d times", calls)
	}
	_, err := sqlitestore.Open(ctx, filepath.Join(t.TempDir(), "x.db"), sqlitestore.Options{DriverName: "sqlite",
		ConfigureWriter: func(context.Context, *sql.Conn) error { return errors.New("refused") }})
	if err == nil {
		t.Fatal("Open ignored a ConfigureWriter error")
	}
}

func TestBusyBeginWaitsWithoutReplayAndHonorsCancellation(t *testing.T) {
	ctx := t.Context()
	s := openStore(t, sqlitestore.Options{BusyTimeoutMS: -1})
	other, err := otherDB(t, s)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	conn, err := other.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	ran := 0
	err = s.Write(canceled, func(context.Context, sqlitestore.Tx) error { ran++; return nil })
	if !errors.Is(err, context.DeadlineExceeded) || ran != 0 {
		t.Fatalf("canceled busy write = %v after %d callbacks", err, ran)
	}
	done := make(chan error, 1)
	go func() {
		done <- s.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
			ran++
			_, err := tx.ExecContext(ctx, "INSERT INTO records VALUES (1)")
			return err
		})
	}()
	time.Sleep(100 * time.Millisecond)
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || ran != 1 {
		t.Fatalf("busy write = %v after %d callbacks", err, ran)
	}
}

// otherDB opens a second, non-waiting connection pool on the store's file.
func otherDB(t *testing.T, s *sqlitestore.Store) (*sql.DB, error) {
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(dbPath(t, s)), RawQuery: "_pragma=busy_timeout(0)"}
	return sql.Open("sqlite", uri.String())
}

func dbPath(t *testing.T, s *sqlitestore.Store) string {
	t.Helper()
	var path string
	if err := s.Reader.QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestObserveReportsGroupPhases(t *testing.T) {
	var stats []sqlitestore.WriteStats
	s := openStore(t, sqlitestore.Options{Observe: func(v sqlitestore.WriteStats) {
		stats = append(stats, v)
		panic("ignored")
	}})
	refused := errors.New("refused")
	var own []sqlitestore.WriteStats
	err := s.WriteWith(t.Context(), sqlitestore.WriteOptions{Durability: sqlitestore.Full, Priority: sqlitestore.Urgent,
		Observe: func(v sqlitestore.WriteStats) { own = append(own, v) }},
		func(context.Context, sqlitestore.Tx) error { return refused })
	if !errors.Is(err, refused) {
		t.Fatal(err)
	}
	if len(own) != 1 || !own[0].Failed {
		t.Fatalf("per-write stats = %+v", own)
	}
	if err := exec(t.Context(), s, "INSERT INTO records VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	if len(stats) != 3 { // Includes the table creation.
		t.Fatalf("stats = %d", len(stats))
	}
	failed, ok := stats[1], stats[2]
	if !failed.Failed || failed.Durability != sqlitestore.Full || failed.Priority != sqlitestore.Urgent || failed.GroupSize != 1 {
		t.Fatalf("failed write stats = %+v", failed)
	}
	if ok.Failed || ok.CommitFinished.Before(ok.CommitStarted) || ok.CommitStarted.IsZero() || ok.QueueWait < 0 {
		t.Fatalf("write stats = %+v", ok)
	}
}

func TestOpenReaderAddsAnOwnedPool(t *testing.T) {
	s, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"), sqlitestore.Options{DriverName: "sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := exec(ctx, s, "CREATE TABLE records (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	db, err := s.OpenReader(ctx, sqlitestore.ReaderOptions{Conns: 3, CacheKiB: 128})
	if err != nil {
		t.Fatal(err)
	}
	if got := db.Stats().MaxOpenConnections; got != 3 {
		t.Fatalf("pool limit = %d", got)
	}
	var cache, queryOnly int
	if err := db.QueryRowContext(ctx, "SELECT (SELECT cache_size FROM pragma_cache_size),(SELECT query_only FROM pragma_query_only)").Scan(&cache, &queryOnly); err != nil {
		t.Fatal(err)
	}
	if cache != -128 || queryOnly != 1 {
		t.Fatalf("cache=%d query_only=%d", cache, queryOnly)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO records VALUES (1)"); err == nil {
		t.Fatal("extra reader wrote")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.PingContext(ctx); err == nil {
		t.Fatal("extra reader survived Close")
	}
	if _, err := s.OpenReader(ctx, sqlitestore.ReaderOptions{}); !errors.Is(err, sqlitestore.ErrClosed) {
		t.Fatalf("OpenReader after Close = %v", err)
	}
}

func TestWriterReusesManyStatements(t *testing.T) {
	s := openStore(t, sqlitestore.Options{})
	ctx := t.Context()
	for i := range 300 {
		if err := exec(ctx, s, fmt.Sprintf("INSERT INTO records VALUES (%d)", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := exec(ctx, s, "INSERT INTO records VALUES (?)", 1000); err != nil {
		t.Fatal(err)
	}
	if err := exec(ctx, s, "ALTER TABLE records ADD COLUMN note TEXT"); err != nil {
		t.Fatal(err)
	}
	if err := exec(ctx, s, "INSERT INTO records VALUES (?)", 1001); err == nil {
		t.Fatal("cached statement ignored a schema change")
	}
	if err := exec(ctx, s, "INSERT INTO records(id) VALUES (?)", 1001); err != nil {
		t.Fatal(err)
	}
	count(t, s.Reader, 302)
}

// A request that arrives while a long Background backlog is committing waits
// for the group running, not for the backlog queued before it. Aging by queue
// age once ran that whole backlog first, because every Background head was
// older than the request.
func TestRequestAfterBackgroundBacklogWaitsOneGroup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const backlog, group, holdAt = 200, 8, 81 // holdAt is in the 11th group
		s := openStore(t, sqlitestore.Options{QueueSize: backlog, MaxBatchItems: group})
		ctx := t.Context()
		release, first := hold(t, s)
		var mu sync.Mutex
		var order []string
		held, unblock := make(chan struct{}), make(chan struct{})
		results := make(chan error, backlog+1)
		for range backlog {
			go func() {
				results <- s.WriteWith(ctx, sqlitestore.WriteOptions{Priority: sqlitestore.Background},
					func(context.Context, sqlitestore.Tx) error {
						mu.Lock()
						order = append(order, "background")
						n := len(order)
						mu.Unlock()
						if n == holdAt {
							close(held)
							<-unblock
						}
						return nil
					})
			}()
		}
		synctest.Wait()
		if got := s.PendingByPriority()[sqlitestore.Background]; got != backlog {
			t.Fatalf("queued %d Background writes, want %d", got, backlog)
		}
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		<-held
		go func() {
			results <- s.Write(ctx, func(context.Context, sqlitestore.Tx) error {
				mu.Lock()
				order = append(order, "request")
				mu.Unlock()
				return nil
			})
		}()
		synctest.Wait()
		close(unblock)
		for range backlog + 1 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		// Only the rest of the held group may commit before the request.
		if ahead := slices.Index(order, "request") - holdAt; ahead < 0 || ahead >= group {
			t.Fatalf("request ran after %d Background writes queued before it, want fewer than %d", ahead, group)
		}
	})
}

// A stream of Urgent work passes over waiting Interactive and Background work
// for at most eight dispatches, so neither starves.
func TestUrgentStreamYieldsToWaitingPriorities(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const agingTurns = 8
		s := openStore(t, sqlitestore.Options{MaxBatchItems: 1})
		ctx := t.Context()
		release, first := hold(t, s)
		var mu sync.Mutex
		var order []string
		results := make(chan error, 32)
		submit := func(name string, priority sqlitestore.Priority) {
			go func() {
				results <- s.WriteWith(ctx, sqlitestore.WriteOptions{Priority: priority},
					func(context.Context, sqlitestore.Tx) error {
						mu.Lock()
						order = append(order, name)
						mu.Unlock()
						return nil
					})
			}()
			synctest.Wait()
		}
		for range 30 {
			submit("urgent", sqlitestore.Urgent)
		}
		submit("interactive", sqlitestore.Interactive)
		submit("background", sqlitestore.Background)
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		for range 32 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{"interactive", "background"} {
			if i := slices.Index(order, name); i < 0 || i > agingTurns+1 {
				t.Fatalf("%s ran at dispatch %d behind Urgent work: %v", name, i, order)
			}
		}
	})
}

func TestPreferInteractivePrecedesBackgroundAndAges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const writes = 12
		s := openStore(t, sqlitestore.Options{PreferInteractive: true, MaxBatchItems: 1})
		release, first := hold(t, s)
		var order []sqlitestore.Priority
		results := make(chan error, writes+2)
		submit := func(priority sqlitestore.Priority) {
			go func() {
				results <- s.WriteWith(t.Context(), sqlitestore.WriteOptions{Priority: priority},
					func(context.Context, sqlitestore.Tx) error {
						order = append(order, priority)
						return nil
					})
			}()
			synctest.Wait()
		}
		submit(sqlitestore.Background)
		for range writes {
			submit(sqlitestore.Interactive)
		}
		submit(sqlitestore.Urgent)
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		for range writes + 2 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		if order[0] != sqlitestore.Urgent || order[1] != sqlitestore.Interactive {
			t.Fatalf("expected Urgent and Interactive ahead of Background: %v", order)
		}
		if got := slices.Index(order, sqlitestore.Background); got != 8 {
			t.Fatalf("Background ran after %d dispatches, want 8", got)
		}
	})
}

// Background work still takes every other dispatch behind a long Interactive
// queue, and Interactive work behind a long Background queue.
func TestInteractiveAndBackgroundAlternateUnderLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := openStore(t, sqlitestore.Options{MaxBatchItems: 1})
		ctx := t.Context()
		release, first := hold(t, s)
		var mu sync.Mutex
		var order []sqlitestore.Priority
		results := make(chan error, 60)
		for i := range 60 {
			priority := sqlitestore.Interactive
			if i < 20 || i >= 50 {
				priority = sqlitestore.Background
			}
			go func() {
				results <- s.WriteWith(ctx, sqlitestore.WriteOptions{Priority: priority},
					func(context.Context, sqlitestore.Tx) error {
						mu.Lock()
						order = append(order, priority)
						mu.Unlock()
						return nil
					})
			}()
			synctest.Wait()
		}
		release()
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		for range 60 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		// 30 of each: they alternate, starting with Background after the
		// held Interactive write.
		for i, p := range order {
			if want := sqlitestore.Priority([]sqlitestore.Priority{sqlitestore.Background, sqlitestore.Interactive}[i%2]); p != want {
				t.Fatalf("dispatch %d ran priority %d, want %d: %v", i, p, want, order)
			}
		}
	})
}

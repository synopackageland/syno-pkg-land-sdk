package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync/atomic"
	"time"
)

// CheckpointStats describes one WAL checkpoint run by the Store's
// checkpointer (Options.BackgroundCheckpoint).
type CheckpointStats struct {
	Mode     string // "PASSIVE" or "TRUNCATE"
	Started  time.Time
	Duration time.Duration
	// Busy reports that SQLite could not finish: a reader still used older
	// WAL frames, or, for TRUNCATE, the writer or a reader was active.
	Busy bool
	// LogFrames and CheckpointedFrames are SQLite's counts for main after
	// the checkpoint: frames in the WAL and frames copied to the database.
	LogFrames, CheckpointedFrames int
	// Groups is the number of writer transactions since the previous
	// checkpoint started.
	Groups int
	Err    error
}

// Group intervals between checkpoints stay within these bounds.
const (
	firstCheckpointGroups = 8
	maxCheckpointGroups   = 4096
)

// checkpointer copies WAL frames into the main database on a connection of
// its own, so no writer COMMIT runs a checkpoint. It never writes a
// transaction: the connection is query_only and only checkpoints.
//
// SQLite's frame count is not visible without checkpointing, so the interval
// is counted in writer groups and adapts to the WAL size each checkpoint
// reports: it doubles while a checkpoint finds less than half of
// AutoCheckpointPages and halves when it finds more. It waits while
// Urgent or Interactive work is queued, up to twice the interval.
type checkpointer struct {
	s      *Store
	db     *sql.DB
	pages  int
	groups atomic.Int64 // writer groups since the last checkpoint started
	signal chan struct{}
	stop   context.CancelFunc
	done   chan struct{}
}

func (s *Store) newCheckpointer() (*checkpointer, error) {
	pages := s.opts.AutoCheckpointPages
	if pages == 0 {
		pages = 1000
	}
	pragmas := append(s.opts.pragmas(64), s.opts.ConnectionInit...)
	// The checkpoint syncs follow this connection's synchronous mode. FULL
	// syncs the WAL before copying it and the database before the WAL may
	// be reused. No busy wait lets TRUNCATE give up instead of making the
	// writer wait. query_only keeps this connection from writing a
	// transaction; checkpoints are allowed.
	pragmas = append(pragmas, "PRAGMA synchronous=FULL", fmt.Sprintf("PRAGMA busy_timeout=%d", noBusyWait), "PRAGMA query_only=ON")
	connector, err := s.connector("rw", pragmas)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return &checkpointer{s: s, db: db, pages: pages, signal: make(chan struct{}, 1), done: make(chan struct{})}, nil
}

// grouped records a finished writer group. It never blocks the writer.
func (c *checkpointer) grouped() {
	c.groups.Add(1)
	select {
	case c.signal <- struct{}{}:
	default:
	}
}

func (c *checkpointer) start() {
	ctx, stop := context.WithCancel(context.Background())
	c.stop = stop
	go c.run(ctx)
}

// close stops the checkpointer, interrupting a running checkpoint. The
// writer's close checkpoints what is left.
func (c *checkpointer) close() {
	if c.stop != nil {
		c.stop()
		<-c.done
	}
}

func (c *checkpointer) run(ctx context.Context) {
	defer close(c.done)
	every := int64(firstCheckpointGroups)
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.signal:
		}
		n := c.groups.Load()
		if n < every || (n < 2*every && c.s.requestsWaiting()) {
			// The next group to finish signals again.
			continue
		}
		c.groups.Add(-n)
		stats := c.checkpoint(ctx, "PASSIVE", n)
		if stats.Err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		switch {
		case stats.LogFrames < c.pages/2 && every < maxCheckpointGroups:
			every *= 2
		case stats.LogFrames > c.pages && every > 1:
			every /= 2
		}
		if !stats.Busy && stats.LogFrames == stats.CheckpointedFrames && c.walOverLimit() && c.s.queueEmpty() {
			// Every frame is in the database: shrink a WAL file a burst left
			// larger than the journal size limit while the writer is idle.
			c.checkpoint(ctx, "TRUNCATE", 0)
		}
	}
}

func (c *checkpointer) checkpoint(ctx context.Context, mode string, groups int64) CheckpointStats {
	stats := CheckpointStats{Mode: mode, Started: time.Now(), Groups: int(groups)}
	var busy int
	err := c.db.QueryRowContext(ctx, "PRAGMA main.wal_checkpoint("+mode+")").
		Scan(&busy, &stats.LogFrames, &stats.CheckpointedFrames)
	stats.Duration = time.Since(stats.Started)
	stats.Busy = busy != 0
	if err != nil {
		stats.Err = fmt.Errorf("checkpoint SQLite WAL (%s): %w", mode, err)
	}
	if fn := c.s.opts.ObserveCheckpoint; fn != nil {
		func() {
			defer func() { _ = recover() }()
			fn(stats)
		}()
	}
	return stats
}

// walOverLimit stats the WAL file without opening it: closing any other
// descriptor of a SQLite file would drop SQLite's POSIX locks.
func (c *checkpointer) walOverLimit() bool {
	limit := c.s.opts.JournalSizeLimit
	if limit == 0 {
		limit = 64 << 20
	}
	info, err := os.Stat(c.s.path + "-wal")
	return err == nil && info.Size() > limit
}

// requestsWaiting reports queued Urgent or Interactive work.
func (s *Store) requestsWaiting() bool {
	q := &s.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items[Urgent])+len(q.items[Interactive]) != 0
}

func (s *Store) queueEmpty() bool {
	q := &s.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.empty()
}

# SQLite stores for Go Apps

Use `github.com/synopackageland/syno-pkg-land-sdk/sqlitestore` for App-owned
SQLite files. Each Store owns one writable connection and one interactive
read pool. You can enable a second read pool for long scans so they cannot
occupy the interactive pool's connections.

Register a `database/sql` SQLite driver that supports SQLite file URIs. For
example, import `_ "modernc.org/sqlite"` and set `DriverName: "sqlite"`:

```go
store, err := sqlitestore.Open(ctx, filepath.Join(dataDir, "db", "app.db"),
    sqlitestore.Options{DriverName: "sqlite", BackgroundReaders: 1})
if err != nil {
    return err
}
defer store.Close()

if err := store.Write(ctx, func(ctx context.Context, tx sqlitestore.Tx) error {
    _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS notes (" +
        "id INTEGER PRIMARY KEY, body TEXT NOT NULL)")
    return err
}); err != nil {
    return err
}

if err := store.WriteWeighted(ctx, len(body), func(ctx context.Context, tx sqlitestore.Tx) error {
    _, err := tx.ExecContext(ctx, "INSERT INTO notes(body) VALUES (?)", body)
    return err
}); err != nil {
    return err
}

var count int
return store.Reader.QueryRowContext(ctx, "SELECT count(*) FROM notes").Scan(&count)
```

Open the database in a dedicated private directory under package data. When
`Open` creates that directory it calls `sqlitefile.PrepareDir`; files created
later in it inherit the directory's layout. New databases are created with
mode `0600`. Set `MustExist: true` for runtime opens that must fail if the
database is missing. It skips directory and file creation and lets SQLite's
`mode=rw` open enforce existence.

Apps own schema migrations. Run them before using the read pools. `Open`
configures the writer immediately and opens physical interactive and
background reader connections on first use, after migrations have run.
Errors opening or initializing those reader connections surface on use.
Apps also decide whether to [convert existing
files to NoCOW](sqlite-file-layout.md#convert-an-existing-database) under an
exclusive maintenance lock.

## Pool and transaction settings

| Setting | Default | Override |
| --- | --- | --- |
| Journal mode | WAL | Required by the Store |
| Commit sync | `NORMAL` | `Durability: sqlitestore.Full` for commits that must survive power loss |
| Busy timeout | 5,000 ms per connection | `BusyTimeoutMS`, or `-1` to disable SQLite lock waiting |
| Foreign keys | On | `DisableForeignKeys` |
| Temporary storage | File | `TempStoreMemory` for every connection; `WriterTempStoreMemory` for the writer's transactions only (see [Writer temporary storage](#writer-temporary-storage)) |
| Trusted schema | Off | `AllowTrustedSchema` |
| Cache per connection | 2,048 KiB writer, 512 KiB interactive, 1,024 KiB background | `WriterCacheKiB`, `ReaderCacheKiB`, `BackgroundCacheKiB` |
| Read connections | 2 interactive, background pool disabled | `Readers`, `BackgroundReaders` |
| Extra interactive connections under load | 0 | `OverflowReaders` adds capacity to `Reader`. `OverflowCacheKiB` defaults to `ReaderCacheKiB`. Connections with a distinct overflow cache close on release |
| WAL auto-checkpoint | 1,000 pages, run inside the writer's COMMIT | `AutoCheckpointPages`; `BackgroundCheckpoint` moves checkpoints off the writer (see [Checkpoint off the writer](#checkpoint-off-the-writer)) |
| Retained WAL size | 64 MiB | `JournalSizeLimit` |
| Per-connection setup | None | `ConnectionInit` statements once per physical connection; `DSNParams` on every file URI |
| Pending operations | 128 per priority | `QueueSize` |
| Work per transaction | 32 callbacks and 1 MiB in declared weights | `MaxBatchItems`, `MaxBatchBytes`, and optional `MaxBatchWork` |

Both read pools use `mode=ro` and set `query_only=ON` on each connection.
Use `BackgroundReader` for long scans when you enable it. When another
workload needs its own connections, `Store.OpenReader(ctx,
sqlitestore.ReaderOptions{Conns: n})` opens one more pool with the same
settings; the Store closes it too. Close rows and
read transactions promptly so WAL checkpoints can advance. The Store owns
the pools and their configuration. Use them for reads and let `Store.Close`
close them. If a distinct `OverflowCacheKiB` is set, `sql.Conn.Raw` on
`Reader` exposes a wrapper whose `Unwrap() driver.Conn` method returns
the SQLite driver connection.

## Write safely

The writer starts `BEGIN IMMEDIATE` and groups work already in the queue.
An idle writer starts without waiting on a clock. When it wakes, it first
yields so callers already on their way can queue, and keeps yielding while
they arrive, so a burst of simultaneous writes usually shares one commit. A
lone caller costs one yield. A caller the Go scheduler has not run yet joins
the next transaction.

A group takes, within its limits and in queue order, the work of the
priority it was dispatched for, then the waiting Urgent and Interactive
work: a write that queued while a commit ran shares the next commit instead
of waiting for one of its own. Background work joins only a group
dispatched for Background, so a request never waits for daemon work it did
not queue behind. Writes of different durability share a group, which
commits at the strongest of them: a `Normal` write loses nothing by a sync,
and a `Full` write would otherwise sync in a commit of its own.
`WriteWeighted` uses an App-supplied byte
estimate. An oversized callback runs alone, so split large imports into
bounded pieces. `Write` declares no byte cost.

Set `Options.MaxBatchWork` to cap the sum of `WriteOptions.Work` in a
shared transaction. Pick one count for all writers to the Store, such as
SQL statements or input rows, and declare the count when submitting each
callback with `WriteWith` or `WriteGroupedTx`. For example, with
`MaxBatchWork: 100`, callbacks that each write 40 rows can share in pairs.
Callbacks with zero or oversized counts run alone when the cap is enabled.
The Store checks the declared counts before the group starts. Split large
callbacks if they also need a per-callback limit.

A callback runs in its own savepoint. When it returns an error or panics, its
work is rolled back and the other callbacks can commit. The panic is
re-raised in the caller after rollback. Success is reported after the common
commit. If SQLite loses the transaction or the commit fails, callers whose
work depended on that commit receive an error. Callbacks are never replayed.

A full queue waits for space or context cancellation. Cancellation removes a
queued operation or skips it before its callback starts. A running callback
receives the caller's context for Go work. Its SQL runs without cancellation
because a SQLite interrupt can roll back the entire group. If cancellation is
observed before the callback's savepoint is released, the writer rolls the
item back. After that boundary the caller receives the shared commit outcome.
A canceled caller whose savepoint was released may still commit with its
peers. If all callers with successful callbacks cancel while waiting to
commit, the writer rolls the transaction back.

Use the supplied transaction for all writes and any reads that need to see
those writes. Return promptly on SQL errors and finish reading or close all
rows before returning. Leave transaction control and connection pragmas to the
Store, and avoid SQLite conflict clauses that roll back the whole transaction.
Keep callbacks free of external side effects and recursive Store operations.
`Close` stops admission, waits for accepted operations, then closes all pools.

The queue and group commit live within one Store in one process. Share one
Store per database in a long-running App. With CGI processes, SQLite's WAL
and busy handler arbitrate between processes. Size the write callbacks and
busy timeout for that workload.

## Attach other files and add connection settings

`ConnectionInit` runs once per physical connection, after the Store's
connection pragmas and before readers turn on `query_only`. Use it for an
`ATTACH` (with `?mode=ro` in the attached file's URI for a read-only
attachment) or App pragmas:

```go
catalog := url.URL{Scheme: "file", Path: catalogPath, RawQuery: "mode=ro"}
opts := sqlitestore.Options{DriverName: "sqlite",
    ConnectionInit: []string{"ATTACH DATABASE '" + catalog.String() + "' AS g"}}
```

Quote paths as SQL string literals. `DSNParams` adds driver URI parameters
to every connection; the Store sets `mode` itself. For per-connection state
that needs Go, such as TEMP triggers on the writer, use `ConfigureWriter`.

## Choose priority and durability per write

`WriteWith` takes `sqlitestore.WriteOptions`:

```go
err := store.WriteWith(ctx, sqlitestore.WriteOptions{
    Priority:   sqlitestore.Urgent,
    Durability: sqlitestore.Full,
}, renewLease)
```

| Option | Meaning |
| --- | --- |
| `Priority: Interactive` (default) | Work a caller waits for |
| `Priority: Urgent` | Normally runs first at the next transaction boundary. Keep it for small writes that keep the App alive, such as a lease renewal |
| `Priority: Background` | Bulk and periodic work. While Interactive and Background work both wait, the writer alternates between them when Urgent and aged work are absent |
| `Durability` | The commit uses the stronger of this and the Store's `Durability`. A group commits at the strongest durability of its writes; the writer switches `synchronous` between transactions on its one connection |
| `Bytes` | The estimated cost, as in `WriteWeighted` |
| `Work` | A nonnegative declared count for `MaxBatchWork` |
| `Interruptible` | The write runs in its own transaction and its SQL follows the caller's context, so cancellation interrupts a running statement. It rolls back only this write |

A running callback is never interrupted by a higher priority. Each priority
has its own `QueueSize`, so a full Background queue never blocks an Urgent
write.

Aging counts how many dispatches in a row passed over a priority that has
work waiting, not how long its queue head has waited. After eight, that
priority runs at the next boundary; when several have aged, the one passed
over most runs first. Interactive and Background each run at least every
other non-Urgent dispatch, so they never age against each other: a request
that arrives while a Background backlog of any size is committing waits for
the group running and at most one Background group, never for the backlog
queued before it. A stream of Urgent work yields to waiting Interactive and
Background work every eight dispatches. Background work only gets slower
under load; it always progresses. Aging depends on the number of dispatches
and has no time budget.

Use `Options.PreferInteractive` to dispatch a waiting Interactive group
ahead of a waiting Background group even when the previous group was
Interactive. Urgent dispatch and the eight-dispatch aging rule still apply,
so Background work continues to make progress while callers keep writing.

## Write with `*sql.Tx`

Code written against `database/sql` transactions can use `WriteTx`:

```go
err := store.WriteTx(ctx, sqlitestore.WriteOptions{}, func(ctx context.Context, tx *sql.Tx) error {
    _, err := tx.ExecContext(ctx, "UPDATE notes SET body = ? WHERE id = ?", body, id)
    return err
})
```

The transaction runs alone on the writer, in priority order with other
writes, and begins `IMMEDIATE`. With driver names `sqlite` (modernc) and
`sqlite3` (mattn) the Store sets `_txlock=immediate` on the writer; for other
drivers set the equivalent in `DSNParams`. Pass the supplied context to SQL
methods. Return nil to commit.

Use `WriteGroupedTx(ctx, opts, fn)` with the same callback signature to
coalesce native transactions. Eligible callbacks share one `*sql.Tx`, run
serially under individual SDK savepoints, and return after the common
commit. These callbacks batch with other `WriteGroupedTx` callbacks.
Nested savepoints are supported. Finish or unwind them before returning
success and leave the `sdk_` prefix for the Store. Finish using the handle
within the callback and clear any callback-local state keyed by the handle.
Use the supplied context for native grouped SQL to keep a SQLite interrupt
from rolling back peer work. The Store checks the caller's cancellation
before and after that callback. A cancellation observed before savepoint
release rolls back that item. After release the caller gets the shared
commit outcome. For both APIs the Store owns `Commit` and `Rollback`.

Set `WriteOptions.BindCallerContext: true` on either native API to also
bind `BEGIN`, the `*sql.Tx` lifetime, and `COMMIT` to the caller's
context. With `WriteGroupedTx` this runs the callback in its own transaction
so SQLite can interrupt and roll it back without affecting another caller.
Use `ExecContext`, `QueryContext`, and other context-aware methods with the
supplied context. Whether cancellation can interrupt a running SQL statement
depends on the driver. The Store waits for the callback and transaction
cleanup before returning. Cancellation that prevents commit returns a
context error. If cancellation races with commit, the outcome depends on
whether SQLite completed the commit. The Store uses the driver's result
and never replays the callback. A canceled transaction may also replace
the writer connection, which runs `ConfigureWriter` again.

## Take turns across database files

Stores that share a `sqlitestore.NewTurn()` in their `Options.Turn` never
run transactions or exclusive work at the same time; their writers take
turns in arrival order. Use it when an App keeps several database files on
one volume and wants one write stream at a time. Each Store still commits
its own file; a Turn does not make a write span files atomically.

## React to a commit

Inside a write callback, `sqlitestore.AfterCommit(ctx, fn)` registers a
function that runs after that callback's transaction commits, in order,
before any caller in the transaction returns and before the next transaction
starts. It is dropped when the callback's work rolls back or the commit
fails. Use it to publish a change, advance an in-memory sequence or wake a
reader. Keep it short and do not use the Store from it.

`Options.ConfigureWriter` runs on every new physical writer connection,
including a replacement after a failure. Use it for per-connection state
such as TEMP triggers or functions that callbacks rely on.

## Wait for other processes

When another process holds SQLite's write lock past the busy timeout, the
writer retries `BEGIN IMMEDIATE` without starting any callback, until the
lock is free or every caller in the waiting group cancels. A busy `COMMIT`
keeps its transaction and is retried. Callbacks are never replayed.

By default the writer waits 25 ms between attempts. Use `Options.BusyRetry`
to choose the delay or stop after an attempt count. It receives a
`BusyAttempt` with the statement, one-based attempt number, SQLite error
and context. For an individual write it is the caller's context. In a group
it becomes done when all callers still participating in that phase cancel.
The writer then stops retries and rolls back any uncommitted work. A policy
that returns false gives callers the SQLite busy error. Cancellation is
observed between SQLite attempts and can interrupt the retry delay. Keep
`BusyTimeoutMS` small if the driver waits inside SQLite without observing
cancellation.

## Observe writes

`Options.Observe` receives `sqlitestore.WriteStats` for each write that
reached a transaction: queue wait, the group's `BEGIN`, callback and
`COMMIT` durations, the commit's start and end time, group size, priority,
durability and whether the write failed. It runs on the caller's goroutine
after the outcome and must not block. `Store.Pending()` reports how many
operations wait for the writer. `Store.PendingByPriority()` returns one
snapshot indexed by priority, excluding running work and callers still
waiting for admission. `WriteOptions.Observe` receives the
same statistics for one write, after `Options.Observe`. Statistics contain
no SQL or values.

## Use the writer connection directly

`Store.Exclusive(ctx, fn)` runs `fn` on the writer connection outside any
transaction, between transactions. Use it for migrations that control their
own transaction, in-place `VACUUM` or a checkpoint. `fn` gets the
caller's context. Afterwards the Store rolls back any transaction `fn` left
open and restores its managed pragmas. The connection retains any
attachments set by `ConnectionInit`.

## Writer temporary storage

Each callback of a group runs in its own savepoint, so SQLite copies every
existing page a callback changes into the connection's statement journal.
With `temp_store=FILE`, a statement journal over 64 KiB spills to a
temporary file: each page is written to it, the file is truncated at every
savepoint release and deleted at COMMIT. None of that is data, but it is
written through the page cache, and on a busy disk with little free memory
much of it reaches the disk. The writer's TEMP tables (for example the
tables TEMP triggers write into) and its sorts take the same path.

`WriterTempStoreMemory: true` keeps the writer's temporary storage in memory
during group transactions: at most the pages one callback changes, plus its
TEMP tables. Readers keep their own setting. `Exclusive` work runs with
`temp_store=FILE`, because an in-place `VACUUM` builds a copy of the whole
database and a migration's `CREATE INDEX` sorts a whole table. SQLite drops
the connection's TEMP schema whenever `temp_store` changes, so the Store runs
`ConfigureWriter` again after switching to files for an `Exclusive` job and
again after switching back; `ConfigureWriter` must be safe to repeat
(`CREATE TEMP ... IF NOT EXISTS`). TEMP objects an `Exclusive` job creates
itself are gone after it.

`Store.VacuumInto(ctx, destination)` copies a committed snapshot of the
main database using a dedicated `mode=ro` connection. It uses neither the
writer queue nor the reader pools. The source connection omits
`ConnectionInit` and `query_only`. Use a private destination path that
is missing or names an empty file and handle permissions and cleanup
of partial output. Attached files require their own backups.

The writer keeps up to 256 prepared single statements per connection, so
repeated callbacks do not compile their SQL again. It clears that cache
before a caller-bound native transaction because cancellation can close
the connection.

## Checkpoint off the writer

By default SQLite checkpoints the WAL inside the COMMIT that makes it reach
`AutoCheckpointPages`. On a slow disk that COMMIT also copies the WAL into
the database and syncs it, which can take several times as long as a COMMIT
without one, and every caller in that group waits for it. Read connections
are `mode=ro` and cannot checkpoint.

Set `BackgroundCheckpoint: true` to move checkpoints out of the writer:

```go
store, err := sqlitestore.Open(ctx, path, sqlitestore.Options{
    DriverName:           "sqlite",
    BackgroundCheckpoint: true,
    ObserveCheckpoint:    func(v sqlitestore.CheckpointStats) { /* metrics */ },
})
```

- The writer runs with `wal_autocheckpoint=0`, also after `Exclusive` work, so
  no COMMIT checkpoints. Durability is unchanged: a `Full` commit still syncs
  the WAL before it returns.
- An SDK-owned connection opened `mode=rw` with `query_only=ON` runs
  `PRAGMA main.wal_checkpoint(PASSIVE)` between writer groups. It never
  writes a transaction, so the Store keeps one writer. A PASSIVE checkpoint
  takes no write lock and never makes the writer wait. That connection uses
  `synchronous=FULL`, so a checkpoint syncs the WAL before copying it and the
  database before the WAL can be reused.
- SQLite does not report the WAL size without checkpointing, so the interval
  is counted in writer groups. It starts at 8 groups and adapts to the frames
  the WAL gained since the previous checkpoint (`CheckpointStats.AddedFrames`):
  it doubles while a checkpoint finds less than half of
  `AutoCheckpointPages` new frames and halves when it finds more. The WAL's
  total (`LogFrames`) is no measure: while readers keep the writer from
  starting the WAL over, it grows across checkpoints that each copy only a few
  frames. A checkpoint waits while Urgent or Interactive
  work is queued, up to twice the interval, so it overlaps request commits
  less.
- When a PASSIVE checkpoint copied every frame, the WAL file is larger than
  `JournalSizeLimit` and the queue is empty, it runs `TRUNCATE` with no busy
  wait. If the writer or a reader is active, TRUNCATE gives up and is tried
  after a later checkpoint.
- `ObserveCheckpoint` receives `CheckpointStats` (mode, start, duration, busy,
  SQLite's frame counts, groups since the previous checkpoint and any error)
  on the checkpointer's goroutine.
- `Close` stops the checkpointer, interrupting a running checkpoint; closing
  the writer checkpoints what is left as before.

`wal_autocheckpoint` applies to every database attached to the writer, while
the checkpointer only checkpoints `main`. With `BackgroundCheckpoint`, an App
that writes an attached WAL database checkpoints it itself, for example with
`Exclusive`. A checkpoint the App runs through `Exclusive` can report busy
while the background checkpoint runs.

## Run maintenance

Schedule `Store.Maintain(ctx)` from your App when the database is quiet.
`Store.MaintainWith(ctx, opts)` takes `sqlitefile.MaintainOptions` to set the
optimize mask, ANALYZE limit and pages reclaimed per call. The
writer runs it outside the group transaction using the [SQLite file
maintenance defaults](sqlite-file-layout.md#schedule-upkeep). An App that
needs incremental vacuum should set its SQLite auto-vacuum mode as part of
its database preparation before creating tables.

See [SQLite transactions](https://www.sqlite.org/lang_transaction.html),
[SQLite WAL](https://www.sqlite.org/wal.html), and
[SQLite pragmas](https://www.sqlite.org/pragma.html).

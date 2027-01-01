"""The App's server log, the same lines as the Go package serverlog.

See docs/server-log.md: quiet on success, one line for a failure or a slow
action, detail categories an administrator switches on for 30 minutes, and
an error number the screen shows. Standard library only.

A call formats its line in memory and hands it to a small bounded queue that
one daemon thread writes to stderr; in a container App's service a second
bounded queue and daemon thread also append it to the package's server.log
(SYNOPKGLAND_SERVERLOG_KEEP), so a disk that does not answer never holds up
stderr, the detail switch or the App. A call never waits for the output, so it
never blocks an event loop; every wait (flush, stopped, exit) has a limit. An error's text never reaches a
line, only a cause class.
"""
from __future__ import annotations

import atexit
import collections
import contextlib
import contextvars
import datetime
import errno as _errno
import json
import os
import re
import secrets
import select
import stat as _stat
import sys
import threading
import time
from typing import Any, Dict, Iterator, List, Optional, Set

__all__ = [
    "AI", "DATABASE", "DEBUG", "OUTBOUND", "PERFORMANCE", "REF_HEADER",
    "Detail", "Details", "cause", "cause_of", "declare", "drained", "failed", "flush",
    "job_failed", "job_finished", "job_recovered", "logged_failure", "new_ref", "parse_ref",
    "recovered", "ref_of", "set_output", "slow_action", "started", "stopped",
    "with_ref",
]

MAX_LINE = 1024
FOLD_WINDOW_MS = 60_000
FOLD_KEYS = 128
MAX_FOLD_REFS = 4
REF_HEADER = "X-Spl-Log-Ref"
DETAIL_DURATION_MS = 30 * 60_000
DEFAULT_DETAIL_BYTES = 8 << 20
MAX_CATEGORIES = 16

DEBUG = "debug"
PERFORMANCE = "perf"
DATABASE = "db"
OUTBOUND = "outbound"
AI = "ai"
_STANDARD = {DEBUG, PERFORMANCE, DATABASE, OUTBOUND, AI}


def _wall_ms() -> int:
    return int(time.time() * 1000)


_clock = _wall_ms


def _set_clock(fn=None) -> None:
    """For tests: a clock in milliseconds; None goes back to the wall clock."""
    global _clock
    _clock = fn or _wall_ms


# ---- values ----

_TOKEN = re.compile(r"[A-Za-z0-9._:/@+,\-]{1,64}")
_KEY = re.compile(r"[a-z][a-z0-9_]{0,23}")
_CAUSE = re.compile(r"[a-z0-9_.\-]{1,40}")
_REF = re.compile(r"[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}")


def is_token(s: str) -> bool:
    """Whether s is written as it is; anything else is written as "?"."""
    return isinstance(s, str) and _TOKEN.fullmatch(s) is not None


def valid_key(k: str) -> bool:
    return isinstance(k, str) and _KEY.fullmatch(k) is not None


def valid_cause(s: str) -> bool:
    return isinstance(s, str) and _CAUSE.fullmatch(s) is not None


def _value(v: Any) -> str:
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, int):
        return str(v)
    if isinstance(v, str):
        return v if is_token(v) else "?"
    if isinstance(v, BaseException):
        return _value(cause_of(v))
    return "?"


def _time(ms: int) -> str:
    secs, milli = divmod(int(ms), 1000)
    t = datetime.datetime.fromtimestamp(secs, datetime.timezone.utc)
    return t.strftime("%Y-%m-%dT%H:%M:%S") + ".%03dZ" % milli


class _Line:
    __slots__ = ("buf", "cut")

    def __init__(self, at: int, level: str, event: str):
        self.buf = _time(at) + " " + level + " " + _value(event)
        self.cut = False

    def add(self, key: str, v: Any) -> None:
        if self.cut or not valid_key(key):
            return
        start = len(self.buf)
        self.buf += " " + key + "=" + _value(v)
        if len(self.buf) > MAX_LINE - 7:
            self.buf = self.buf[:start] + " cut=1"
            self.cut = True

    def pairs(self, kv) -> None:
        for k, v in kv:
            self.add(k, v)

    def text(self) -> str:
        return self.buf + "\n"


def format_line(at: int, level: str, event: str, pairs) -> str:
    """For tests and the shared vectors: one line without its newline."""
    line = _Line(at, level, event)
    line.pairs(pairs)
    return line.buf


# ---- output: one bounded queue, one daemon thread ----

_SOFT_BOUND = 256 << 10
_MAX_WAIT = 30.0  # seconds a full non-blocking pipe may hold one batch
_HARD_BOUND = 1 << 20
_EXIT_WAIT = 1.0  # seconds an exiting process waits for its queue

# ---- the kept file: <dir>/server.log, as Go's serverlog.Persist writes it ----

MAX_LOG_FILE = 1 << 20
KEEP_ENV = "SYNOPKGLAND_SERVERLOG_KEEP"
_OPEN_FLAGS = (os.O_WRONLY | os.O_APPEND | os.O_CREAT | getattr(os, "O_NOFOLLOW", 0)
               | getattr(os, "O_NONBLOCK", 0) | getattr(os, "O_CLOEXEC", 0))


def _keep_dir() -> str:
    d = os.environ.get(KEEP_ENV, "")
    return d if os.path.isabs(d) else ""


def _append_kept(dir: str, data: bytes) -> None:
    """Appends whole lines to <dir>/server.log, one write per line as Go does, so a process
    that ends mid-batch never leaves half a line: private (0600), a regular file never opened
    through a link, moved to server.log.1 past MAX_LOG_FILE (one old file) by whichever
    process finds it full. Any failure loses the lines here only."""
    path = os.path.join(dir, "server.log")
    for attempt in range(2):
        try:
            fd = os.open(path, _OPEN_FLAGS, 0o600)
        except OSError:
            return
        try:
            st = os.fstat(fd)
            if not _stat.S_ISREG(st.st_mode):
                return
            if attempt == 0 and st.st_size > 0 and st.st_size + len(data) > MAX_LOG_FILE:
                try:
                    now = os.lstat(path)
                    # Another process may have moved it since.
                    if (now.st_dev, now.st_ino) == (st.st_dev, st.st_ino):
                        os.rename(path, path + ".1")
                except OSError:
                    pass
                continue
            if _stat.S_IMODE(st.st_mode) != 0o600:
                os.fchmod(fd, 0o600)
            for line in data.splitlines(True):
                os.write(fd, line)
            return
        except OSError:
            return
        finally:
            os.close(fd)


_KEEP_BOUND = 1 << 20  # bytes waiting for the kept file; past it only the file's copy is dropped
_KEEP_CHUNK = 64 << 10  # at most this much per open, so the size check stays close to 1 MiB


class _Keeper:
    """The kept file's own bounded queue and daemon thread. Only this thread makes the
    file's system calls: one that never returns (a disk that does not answer) holds up
    only the file's copy. Nothing waits for it beyond its limit, and process exit does not
    wait for it at all (a daemon thread)."""

    def __init__(self) -> None:
        self.cond = threading.Condition(threading.Lock())
        self.queue: collections.deque = collections.deque()  # (dir, text)
        self.size = 0
        self.dropped = 0  # lines whose file copy was dropped, noted once in the file
        self.busy = False
        self.thread: Optional[threading.Thread] = None
        self.append = _append_kept  # tests: a writer that never returns

    def after_fork(self) -> None:
        self.cond = threading.Condition(threading.Lock())
        self.queue = collections.deque()
        self.size = 0
        self.dropped = 0
        self.busy = False
        self.thread = None

    def put(self, dir: str, text: str) -> None:
        with self.cond:
            if self.size + len(text) > _KEEP_BOUND:
                self.dropped += 1
                return
            self.queue.append((dir, text))
            self.size += len(text)
            self.cond.notify()
            if self.thread is None or not self.thread.is_alive():
                self.thread = threading.Thread(target=self.run, name="serverlog-keep", daemon=True)
                self.thread.start()

    def run(self) -> None:
        while True:
            with self.cond:
                while not self.queue:
                    self.cond.wait()
                batch = list(self.queue)
                self.queue.clear()
                self.busy = True
                dropped, self.dropped = self.dropped, 0
            try:
                self.write(batch, dropped)
            except Exception:
                pass
            finally:
                with self.cond:
                    self.size -= sum(len(t) for _, t in batch)
                    self.busy = False
                    self.cond.notify_all()

    def write(self, batch: List[Any], dropped: int) -> None:
        if dropped:
            note = _Line(_clock(), "WARN", "log")
            note.add("event", "dropped")
            note.add("n", dropped)
            batch = batch + [(batch[-1][0], note.text())]
        chunk: List[bytes] = []
        size = 0
        dir = batch[0][0]
        for d, text in batch:
            for line in text.encode("ascii", "replace").splitlines(True):
                if chunk and (d != dir or size + len(line) > _KEEP_CHUNK):
                    self.append(dir, b"".join(chunk))
                    chunk, size = [], 0
                dir = d
                chunk.append(line)
                size += len(line)
        if chunk:
            self.append(dir, b"".join(chunk))

    def idle(self) -> bool:
        with self.cond:
            return not self.queue and not self.busy

    def wait_idle(self, timeout: float) -> bool:
        end = time.monotonic() + timeout
        with self.cond:
            while self.queue or self.busy:
                left = end - time.monotonic()
                if left <= 0 or self.thread is None or not self.thread.is_alive():
                    return False
                self.cond.wait(min(left, 0.05))
        return True


_keeper = _Keeper()


class _Writer:
    def __init__(self) -> None:
        self.cond = threading.Condition(threading.Lock())
        self.queue: collections.deque = collections.deque()
        self.size = 0  # bytes queued or being written
        self.dropped = 0
        self.busy = False
        self.out: Any = None  # None: file descriptor 2
        self.keep = _keep_dir()  # also append to <keep>/server.log
        self.thread: Optional[threading.Thread] = None
        self.finalizer: Any = None
        self.details: List["Details"] = []

    def start(self) -> None:
        with self.cond:
            self._start_locked()

    def _start_locked(self) -> None:
        # Under cond, so two callers cannot both start a thread.
        if self.thread is None or not self.thread.is_alive():
            self.thread = threading.Thread(target=self.run, name="serverlog", daemon=True)
            self.thread.start()

    def after_fork(self) -> None:
        """In a forked child: the thread is gone and a lock may be held by it."""
        self.cond = threading.Condition(threading.Lock())
        self.queue = collections.deque()
        self.size = 0
        self.dropped = 0
        self.busy = False
        self.thread = None
        _keeper.after_fork()
        for d in self.details:
            d._lock = threading.Lock()
        if self.details:
            self._start_locked()

    def put(self, text: str, level: str) -> None:
        bound = _HARD_BOUND if level in ("ERROR", "WARN") else _SOFT_BOUND
        keep = self.keep
        if keep:
            _keeper.put(keep, text)  # never waits for the file
        with self.cond:
            if self.size + len(text) > bound:
                self.dropped += 1
                return
            self.queue.append(text)
            self.size += len(text)
            self.cond.notify()
            if self.thread is None:
                self._start_locked()

    def write(self, text: str, max_wait: float = _MAX_WAIT) -> None:
        raw = text.encode("ascii", "replace")
        try:
            if self.out is None:
                data = raw
                waited = 0.0
                while data:
                    try:
                        n = os.write(2, data)
                    except BlockingIOError:
                        # The pipe is non-blocking (another writer set it) and
                        # full: wait until it takes more, at most max_wait.
                        if waited >= max_wait:
                            return
                        start = time.monotonic()
                        select.select([], [2], [], min(0.5, max_wait - waited))
                        waited += time.monotonic() - start
                        continue
                    data = data[n:]
            else:
                self.out.write(text)
                self.out.flush()
        except Exception:
            pass  # the reader went away: lines are lost, the App goes on

    def run(self) -> None:
        while True:
            with self.cond:
                if not self.queue:
                    self.cond.wait(1.0)
                batch = list(self.queue)
                self.queue.clear()
                self.busy = bool(batch)
                dropped = self.dropped if not batch else 0
                if dropped:
                    self.dropped = 0
            if batch:
                self.write("".join(batch))
                with self.cond:
                    self.size -= sum(len(t) for t in batch)
                    self.busy = False
                    self.cond.notify_all()
            elif dropped:
                line = _Line(_clock(), "WARN", "log")
                line.add("event", "dropped")
                line.add("n", dropped)
                self.write(line.text())
            self.tick()

    def tick(self) -> None:
        try:
            _expire_folds()
            now = time.monotonic()
            for d in list(self.details):
                if now >= d._next_check:
                    d._next_check = now + 2.0
                    d._check()
        except Exception:
            pass

    def drain(self, timeout: float) -> bool:
        """Writes what is queued to stderr from the calling thread and waits for the kept
        file's thread, at most timeout seconds in all: at exit the writer thread may be gone
        (a multiprocessing child) or about to be stopped. The calling thread never makes the
        kept file's calls, so a file that does not answer cannot hold it past timeout."""
        end = time.monotonic() + timeout
        with self.cond:
            while self.busy:
                left = end - time.monotonic()
                if left <= 0:
                    return False
                self.cond.wait(min(left, 0.05))
            batch = list(self.queue)
            self.queue.clear()
            self.busy = bool(batch)
        if batch:
            try:
                self.write("".join(batch), max(0.0, end - time.monotonic()))
            finally:
                with self.cond:
                    self.size -= sum(len(t) for t in batch)
                    self.busy = False
                    self.cond.notify_all()
        return _keeper.wait_idle(max(0.0, end - time.monotonic()))

    def wait_idle(self, timeout: float) -> bool:
        end = time.monotonic() + timeout
        with self.cond:
            while self.queue or self.busy:
                left = end - time.monotonic()
                if left <= 0 or self.thread is None or not self.thread.is_alive():
                    return False
                self.cond.wait(min(left, 0.05))
        return _keeper.wait_idle(max(0.0, end - time.monotonic()))


_writer = _Writer()


def set_output(out=None) -> None:
    """Sends lines to out (an object with write(str)) instead of stderr; None goes back. For tests."""
    with _writer.cond:
        _writer.out = out
        _writer.dropped = 0


def _set_keep(dir: Optional[str]) -> None:
    """For tests: also append to <dir>/server.log (None: only SYNOPKGLAND_SERVERLOG_KEEP)."""
    _writer.keep = dir if dir is not None else _keep_dir()


def _wait_idle(timeout: float = 2.0) -> bool:
    """For tests: waits until the queue is written."""
    return _writer.wait_idle(timeout)


def _keep_dropped() -> int:
    """For tests: lines whose kept-file copy was dropped since the last note."""
    with _keeper.cond:
        return _keeper.dropped


def _dropped() -> int:
    """For tests: lines dropped since the last note."""
    with _writer.cond:
        return _writer.dropped


# ---- folding ----

class _Fold:
    __slots__ = ("key", "ref", "first", "n", "refs", "more", "dur")

    def __init__(self, key, ref, first, dur):
        self.key, self.ref, self.first, self.dur = key, ref, first, dur
        self.n, self.refs, self.more = 0, [], 0


_fold_lock = threading.Lock()
_folds: Dict[tuple, _Fold] = {}
_pending: List[str] = []


def _hit(key: tuple, ref: str, now: int, dur: int) -> Optional[str]:
    e = _folds.get(key)
    if e is None or now - e.first >= FOLD_WINDOW_MS:
        return None
    e.n += 1
    e.dur = max(e.dur, dur)
    if ref and ref != e.ref and ref not in e.refs:
        if len(e.refs) < MAX_FOLD_REFS:
            e.refs.append(ref)
        else:
            e.more += 1
    return e.ref


def _active(key: tuple, now: int) -> Optional[str]:
    e = _folds.get(key)
    return e.ref if e is not None and now - e.first < FOLD_WINDOW_MS else None


def _open(key: tuple, ref: str, now: int, dur: int) -> None:
    old = _folds.get(key)
    if old is not None:
        _close(old)
    if len(_folds) >= FOLD_KEYS:
        _close(min(_folds.values(), key=lambda e: e.first))
    _folds[key] = _Fold(key, ref, now, dur)


def _close(e: _Fold) -> None:
    _folds.pop(e.key, None)
    if e.n > 0:
        level, event, op, code, cause_ = e.key
        line = _Line(_clock(), level, event)
        line.add("op", op)
        if code:
            line.add("code", code)
        line.add("ref", e.ref)
        if cause_:
            line.add("cause", cause_)
        if e.dur > 0:
            line.add("ms", e.dur)
        line.add("n", e.n)
        if e.refs:
            line.add("refs", ",".join(e.refs))
        if e.more:
            line.add("more", e.more)
        _pending.append(line.text())


def _take() -> List[str]:
    global _pending
    out, _pending = _pending, []
    return out


def _put_all(lines: List[str]) -> None:
    for text in lines:
        _writer.put(text, "ERROR" if " ERROR " in text else "WARN")


def _expire_folds() -> None:
    """The window's end writes the summary even when the App writes nothing else."""
    with _fold_lock:
        now = _clock()
        for e in [e for e in _folds.values() if now - e.first >= FOLD_WINDOW_MS]:
            _close(e)
        lines = _take()
    _put_all(lines)


def _emit(line: _Line, level: str) -> int:
    _expire_folds()
    text = line.text()
    _writer.put(text, level)
    return len(text)


def flush(timeout: Optional[float] = None) -> bool:
    """Writes the folded lines that are still open. With timeout, it also writes what is
    queued and waits, at most timeout seconds; returns whether everything was written
    (without timeout: whether nothing is left in the queue). Call flush(timeout=1) before
    os._exit(), which runs no exit handler. stopped() calls it."""
    with _fold_lock:
        for e in list(_folds.values()):
            _close(e)
        lines = _take()
    _put_all(lines)
    if timeout is None:
        with _writer.cond:
            if _writer.queue or _writer.busy:
                return False
        return _keeper.idle()
    return _writer.drain(max(0.0, timeout))


def _reset() -> None:
    """For tests: forgets open folds."""
    with _fold_lock:
        _folds.clear()
        _take()


# ---- numbers ----

_REF_ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"


def new_ref() -> str:
    """A fresh error number: two groups of four from Crockford's base 32, 40 random bits."""
    b = secrets.token_bytes(8)
    s = "".join(_REF_ALPHABET[x & 31] for x in b)
    return s[:4] + "-" + s[4:]


def parse_ref(s: Any) -> Optional[str]:
    """The number when s has exactly the format new_ref makes, else None. Only for a trusted caller's value."""
    return s if isinstance(s, str) and _REF.fullmatch(s) else None


_ref_var: contextvars.ContextVar = contextvars.ContextVar("synopkgland_serverlog_ref", default="")


@contextlib.contextmanager
def with_ref(ref: Optional[str]) -> Iterator[None]:
    """Lines written inside carry ref (also across awaits of the same task). An invalid ref is ignored."""
    r = parse_ref(ref)
    if r is None:
        yield
        return
    token = _ref_var.set(r)
    try:
        yield
    finally:
        _ref_var.reset(token)


def ref_of() -> str:
    """The number of the surrounding with_ref, else "". Inside a handler of App it is
    the request's number, which the browser gets with an error."""
    return _ref_var.get()


_logged: Set[str] = set()


def logged_failure(ref: str) -> bool:
    """Whether failed() wrote (or folded) a line with ref, the number of its surrounding
    with_ref, in this process. App asks it so the runtime writes no second line."""
    return ref in _logged


def drained(timeout: float) -> bool:
    """Waits until the queued lines are written, at most timeout seconds."""
    return _writer.wait_idle(timeout)


# ---- causes ----

_CAUSE_ATTR = "_synopkgland_serverlog_cause"
_ERRNO = {getattr(_errno, n): n.lower() for n in (
    "ENOSPC", "EACCES", "EPERM", "ENOENT", "EIO", "EROFS", "EEXIST", "ENOTDIR", "EISDIR",
    "EMFILE", "ENFILE", "EPIPE", "ECONNREFUSED", "ECONNRESET", "ETIMEDOUT", "EAGAIN")}


def cause(err: BaseException, c: str) -> BaseException:
    """Attaches a safe cause ("db.locked", "stt.upstream"; an invalid one becomes "app"). Returns err."""
    if err is not None:
        try:
            setattr(err, _CAUSE_ATTR, c if valid_cause(c) else "app")
        except Exception:
            pass
    return err


def _chain(err: BaseException) -> List[BaseException]:
    out: List[BaseException] = []
    e: Any = err
    while isinstance(e, BaseException) and len(out) < 8 and all(e is not x for x in out):
        out.append(e)
        e = e.__cause__ or e.__context__
    return out


def _classify(e: BaseException) -> Optional[str]:
    name = type(e).__name__
    if name == "CancelledError":
        return "canceled"
    if name == "TimeoutError" and getattr(e, "errno", None) is None:
        return "deadline"
    if name.endswith("TimeoutError") or name.endswith("Timeout") or name == "timeout":
        return "net_timeout"
    if isinstance(e, OSError) and e.errno is not None:
        return _ERRNO.get(e.errno, "errno")
    if isinstance(e, ConnectionError):
        return "net"
    if isinstance(e, json.JSONDecodeError):
        return "json"
    if isinstance(e, EOFError):
        return "eof"
    return None


def cause_of(err: Optional[BaseException]) -> str:
    """The cause written for err: the one cause() attached (anywhere in its chain), else a class
    from its type, never its text: "canceled", "deadline", an errno name ("enospc"), "errno",
    "net", "net_timeout", "json", "eof"; else "error". "" for None."""
    if err is None:
        return ""
    chain = _chain(err)
    for e in chain:
        c = getattr(e, _CAUSE_ATTR, None)
        if isinstance(c, str):
            return c
    for e in chain:
        c = _classify(e)
        if c:
            return c
    return "error"


# ---- lines ----

def failed(op: str, code: str, err_or_cause: Any = None) -> str:
    """A request failure line for a server that answers through its own protocol (aiohttp):
    op the method ("" written as "-"), code the error code, a cause token or an exception.
    Uses ref_of(), the number of the identical line folding now, or a fresh one; returns it."""
    c = err_or_cause if isinstance(err_or_cause, str) else cause_of(err_or_cause)
    o = op or "-"
    key = ("ERROR", "request", o, code, c)
    with _fold_lock:
        now = _clock()
        ref = ref_of()
        if ref:
            if len(_logged) >= 64:
                _logged.clear()
            _logged.add(ref)
        ref = ref or _active(key, now) or new_ref()
        if _hit(key, ref, now, 0) is not None:
            return ref
        _open(key, ref, now, 0)
    line = _Line(now, "ERROR", "request")
    line.add("op", o)
    line.add("code", code)
    line.add("ref", ref)
    if c:
        line.add("cause", c)
    _emit(line, "ERROR")
    return ref


def job_failed(job: str, err: Optional[BaseException]) -> str:
    """The failure line of a job or other work outside a request; repeats fold. Returns the number."""
    ref = ref_of()
    c = cause_of(err)
    key = ("ERROR", "job", job, "", c)
    with _fold_lock:
        now = _clock()
        adopted = _hit(key, ref, now, 0)
        if adopted is not None:
            return adopted
        ref = ref or new_ref()
        _open(key, ref, now, 0)
    line = _Line(now, "ERROR", "job")
    line.add("op", job)
    line.add("ref", ref)
    line.add("cause", c)
    _emit(line, "ERROR")
    return ref


def job_recovered(job: str, down_ms: int, failures: int) -> None:
    """One INFO line when a job works again after failures."""
    line = _Line(_clock(), "INFO", "job")
    line.add("op", job)
    line.add("event", "recovered")
    ref = ref_of()
    if ref:
        line.add("ref", ref)
    line.add("ms", int(down_ms))
    line.add("failures", failures)
    _emit(line, "INFO")


def job_finished(job: str, ms: int, **pairs: Any) -> None:
    """The one summary line when a large job ends: job_finished("import", ms, files=1200)."""
    line = _Line(_clock(), "INFO", "job")
    line.add("op", job)
    line.add("event", "finished")
    ref = ref_of()
    if ref:
        line.add("ref", ref)
    line.add("ms", int(ms))
    line.pairs(pairs.items())
    _emit(line, "INFO")


def slow_action(op: str, ms: int, **pairs: Any) -> str:
    """One always-on WARN line for an action of many quick steps that took longer than the App's
    own limit in total; repeats of op fold. Returns the number."""
    ref0 = ref_of()
    took = int(ms)
    key = ("WARN", "action", op, "", "")
    with _fold_lock:
        now = _clock()
        kept = _hit(key, ref0, now, took)
        if kept is not None:
            return ref0 or kept
        ref = ref0 or new_ref()
        _open(key, ref, now, took)
    line = _Line(now, "WARN", "action")
    line.add("op", op)
    line.add("ref", ref)
    line.add("ms", took)
    line.pairs(pairs.items())
    _emit(line, "WARN")
    return ref


def recovered(what: str, down_ms: int, failures: int) -> None:
    """One line when something works again after a fault."""
    line = _Line(_clock(), "INFO", "recovered")
    line.add("what", what)
    line.add("ms", int(down_ms))
    line.add("failures", failures)
    _emit(line, "INFO")


_program = ""


def started(version: str, program: Optional[str] = None) -> None:
    """The one success line of a service start. An App with more than one program (two
    services in one container) names this one: started(VERSION, program="agent") writes
    prog=agent, and stopped() names it too."""
    global _program
    _program = program or ""
    line = _Line(_clock(), "INFO", "service")
    line.add("event", "start")
    if _program:
        line.add("prog", _program)
    line.add("version", version)
    _emit(line, "INFO")


def stopped(reason: str, program: Optional[str] = None) -> None:
    """Writes the open folded lines and the stop line, and waits (at most 2 s) until they are
    written. The line names program, else the one started() was given."""
    flush()
    line = _Line(_clock(), "INFO", "service")
    line.add("event", "stop")
    name = program or _program
    if name:
        line.add("prog", name)
    line.add("reason", reason)
    _emit(line, "INFO")
    _writer.drain(2.0)


def _after_fork_in_child() -> None:
    """A forked worker starts with no thread, free locks and no folds; kept Details are followed again."""
    global _fold_lock, _folds, _pending
    _fold_lock = threading.Lock()
    _folds = {}
    _pending = []
    _writer.after_fork()
    # A multiprocessing child forked here: Process._bootstrap clears the
    # finalizers it inherited, then runs the after-fork registry.
    _register_exit_hook()


if hasattr(os, "register_at_fork"):
    os.register_at_fork(after_in_child=_after_fork_in_child)


@atexit.register
def _at_exit() -> None:
    flush(_EXIT_WAIT)


# A multiprocessing child (fork, forkserver or spawn) ends with os._exit()
# after multiprocessing's own exit function, so atexit never runs there: a
# finalizer writes the open folds and the queue instead. Starting a Process
# clears the finalizers it inherited, so the after-fork registry registers it
# again in every child. Importing multiprocessing costs a native App (one
# process per call) time on every call, so this module never imports it: it
# registers at import when multiprocessing is already loaded (a forkserver or
# spawn child, or an App that imported it first), else in the os.fork child
# hook, once the App has loaded it.

class _ExitHook:
    """Keeps the after-fork registration alive (multiprocessing holds it weakly)."""

    def register(self) -> None:
        util = sys.modules.get("multiprocessing.util")
        if util is None:
            return
        if _writer.finalizer is not None:
            _writer.finalizer.cancel()
        _writer.finalizer = util.Finalize(None, _at_exit, exitpriority=-100)


_exit_hook = _ExitHook()


def _register_exit_hook() -> None:
    util = sys.modules.get("multiprocessing.util")
    if util is None:
        return
    try:
        _exit_hook.register()
        util.register_after_fork(_exit_hook, lambda hook: hook.register())
    except Exception:
        pass


_register_exit_hook()


# ---- detail categories ----

_OFF: Dict[str, Any] = {"on": [], "until": 0, "boot": "", "gen": "", "used": 0}


def parse_state(raw: Optional[str]) -> Dict[str, Any]:
    """Reads detail.json as Go does; anything invalid is all off."""
    if raw is None:
        return dict(_OFF)
    try:
        s = json.loads(raw)
    except ValueError:
        return dict(_OFF)
    if not isinstance(s, dict) or s.get("v") != 1 or isinstance(s.get("v"), bool):
        return dict(_OFF)
    until = 0
    if isinstance(s.get("until"), str):
        try:
            t = datetime.datetime.strptime(s["until"], "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=datetime.timezone.utc)
            until = int(t.timestamp() * 1000)
        except ValueError:
            until = 0
    used = s.get("used")
    return {
        "on": [x for x in s.get("on") or [] if isinstance(x, str)] if isinstance(s.get("on"), list) else [],
        "until": until,
        "boot": s["boot"] if isinstance(s.get("boot"), str) else "",
        "gen": s["gen"] if isinstance(s.get("gen"), str) else "",
        "used": used if isinstance(used, int) and not isinstance(used, bool) and used > 0 else 0,
    }


class Detail:
    """One declared category. on is one attribute read."""

    __slots__ = ("id", "on", "_details")

    def __init__(self, id: str, details: "Details"):
        self.id = id
        self.on = False
        self._details = details

    def line(self, event: str, **pairs: Any) -> None:
        """Writes one DETAIL line "<id>.<event>" with ref_of() and the pairs, when on.
        Pass counts, durations, ids and codes only."""
        if not self.on:
            return
        line = _Line(_clock(), "DETAIL", self.id + "." + event)
        ref = ref_of()
        if ref:
            line.add("ref", ref)
        line.pairs(pairs.items())
        self._details._count(_emit(line, "DETAIL"))


class Details:
    """An App's declared categories; they follow <dir>/detail.json."""

    def __init__(self, categories) -> None:
        if len(categories) > MAX_CATEGORIES:
            raise ValueError("serverlog: too many detail categories")
        self._list: List[Detail] = []
        self._by_id: Dict[str, Detail] = {}
        for c in categories:
            cid = c.get("id") if isinstance(c, dict) else None
            if not valid_key(cid or ""):
                raise ValueError("serverlog: invalid detail category id %r" % (cid,))
            if cid in self._by_id:
                raise ValueError("serverlog: detail category declared twice: " + cid)
            if cid not in _STANDARD and not (c.get("label") or {}).get("en"):
                raise ValueError("serverlog: detail category " + cid + " needs an en label")
            d = Detail(cid, self)
            self._list.append(d)
            self._by_id[cid] = d
        self.byte_limit = DEFAULT_DETAIL_BYTES
        self._lock = threading.Lock()
        self._dir = ""
        self._boot = ""
        self._sig: Any = None
        self._cur = dict(_OFF)
        self._base = 0
        self._used = 0
        self._off_gen: Optional[str] = None
        self._was_on = False
        self._next_check = 0.0

    def category(self, id: str) -> Detail:
        """The declared category id; an undeclared id raises KeyError."""
        d = self._by_id.get(id)
        if d is None:
            raise KeyError("serverlog: detail category not declared: " + id)
        return d

    def open(self, dir: Optional[str] = None) -> None:
        """Follows <dir>/detail.json from the writer thread: a stat every two seconds, a read only
        when it changed. Without dir it uses SYNOPKGLAND_SERVERLOG_DIR; without either the
        categories stay off. Reads the file once before it returns."""
        dir = dir or os.environ.get("SYNOPKGLAND_SERVERLOG_DIR", "")
        if not dir:
            return
        try:
            with open("/proc/sys/kernel/random/boot_id") as f:
                boot = f.read().strip()
        except OSError:
            boot = ""
        with self._lock:
            self._dir, self._boot, self._sig = dir, boot, None
        self._check()
        self._next_check = time.monotonic() + 2.0
        if self not in _writer.details:
            _writer.details.append(self)
        _writer.start()

    def close(self) -> None:
        """Stops following the file."""
        if self in _writer.details:
            _writer.details.remove(self)

    def _set_boot(self, boot: str) -> None:
        self._boot = boot

    def _check(self) -> None:
        if not self._dir:
            return
        path = os.path.join(self._dir, "detail.json")
        try:
            st = os.stat(path)
            sig: Any = (st.st_ino, st.st_size, st.st_mtime_ns)
        except OSError:
            st, sig = None, "none"
        if sig != self._sig:
            raw, again = None, False
            if st is not None and st.st_size <= 64 << 10:
                try:
                    with open(path, encoding="utf-8") as f:
                        raw = f.read()
                except (OSError, ValueError):
                    again = True
            self._apply(parse_state(raw))
            self._sig = None if again else sig
        self._evaluate(True)

    def _apply(self, s: Dict[str, Any]) -> None:
        """Makes s the state of this process."""
        on = [x for x in s["on"] if x in self._by_id]
        with self._lock:
            if s["gen"] != self._cur["gen"] or not on:
                self._used = 0
                self._off_gen = None
            self._cur = dict(s, on=on)
            self._base = s["used"]
            self._was_on = False
        self._evaluate(False)

    def _off_reason(self) -> str:
        s = self._cur
        if not s["on"]:
            return "admin"
        if self._boot and s["boot"] and s["boot"] != self._boot:
            return "restart"
        if s["until"] and _clock() >= s["until"]:
            return "expired"
        if self._off_gen == s["gen"] or self._base + self._used >= self.byte_limit:
            return "bytes"
        return ""

    def _evaluate(self, note: bool) -> None:
        with self._lock:
            reason = self._off_reason()
            was, self._was_on = self._was_on, reason == ""
            on = set(self._cur["on"]) if reason == "" else set()
        for d in self._list:
            d.on = d.id in on
        if reason not in ("", "admin") and note and was:
            line = _Line(_clock(), "INFO", "detail")
            line.add("event", "off")
            line.add("reason", reason)
            _emit(line, "INFO")

    def _count(self, n: int) -> None:
        with self._lock:
            self._used += n
            over = self._base + self._used >= self.byte_limit
            if over:
                self._off_gen = self._cur["gen"]
        if over:
            self._evaluate(True)


def declare(*categories: Dict[str, Any]) -> Details:
    """Declares the App's detail categories once, at startup: declare({"id": "ai"},
    {"id": "calls", "label": {"en": "Calls"}}). A mistake raises ValueError."""
    return Details(categories)

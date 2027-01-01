import io
import json
import os
import sys
import tempfile
import threading
import time
import unittest
import warnings

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, ".."))

from synopkgland_app import serverlog  # noqa: E402

# Shared with the Go and Node tests.
with open(os.path.join(HERE, "..", "..", "serverlog", "testdata", "vectors.json"), encoding="utf-8") as f:
    VECTORS = json.load(f)
BASE = 1798795800000  # 2027-01-01T09:30:00.000Z


def ms(text):
    return int(serverlog.parse_state(json.dumps({"v": 1, "on": ["x"], "until": text}))["until"])


class Collect(io.StringIO):
    def lines(self):
        return self.getvalue().splitlines()


class VectorsTest(unittest.TestCase):
    def test_values_keys_causes_numbers_and_lines(self):
        for s, want in VECTORS["tokens"]:
            self.assertEqual(serverlog.is_token(s), want, s)
        for s, want in VECTORS["keys"]:
            self.assertEqual(serverlog.valid_key(s), want, s)
        for s, want in VECTORS["causes"]:
            self.assertEqual(serverlog.valid_cause(s), want, s)
        for s, want in VECTORS["refs"]:
            self.assertEqual(serverlog.parse_ref(s) is not None, want, s)
        for c in VECTORS["lines"]:
            at = ms(c["time"][:19] + "Z") + int(c["time"][20:23])
            self.assertEqual(serverlog.format_line(at, c["level"], c["event"], c["pairs"]), c["want"])
        for _ in range(20):
            self.assertIsNotNone(serverlog.parse_ref(serverlog.new_ref()))

    def test_folding(self):
        self.assertEqual(ms("2027-01-01T09:30:00Z"), BASE)
        try:
            for c in VECTORS["folding"]:
                out = Collect()
                serverlog.set_output(out)
                serverlog._reset()
                for s in c["steps"]:
                    serverlog._set_clock(lambda at=s["at"]: BASE + at)
                    with serverlog.with_ref(s.get("ref") or None):
                        call = s["call"]
                        got = None
                        if call == "job_failed":
                            got = serverlog.job_failed(s["op"], serverlog.cause(Exception("x"), s["cause"]))
                        elif call == "slow_action":
                            got = serverlog.slow_action(s["op"], s["ms"], **dict(s["pairs"]))
                        elif call == "failed":
                            got = serverlog.failed(s["op"], s["code"], s["cause"])
                        elif call == "job_recovered":
                            serverlog.job_recovered(s["op"], s["down_ms"], s["failures"])
                        elif call == "job_finished":
                            serverlog.job_finished(s["op"], s["ms"], **dict(s["pairs"]))
                        elif call == "started":
                            serverlog.started(s["version"])
                        elif call == "stopped":
                            serverlog.stopped(s["reason"])
                        elif call == "flush":
                            serverlog.flush()
                        else:
                            self.fail("unknown call " + call)
                    if s.get("want_ref"):
                        self.assertEqual(got, s["want_ref"], "%s at %d" % (c["name"], s["at"]))
                serverlog.flush()
                self.assertTrue(serverlog._wait_idle(2))
                self.assertEqual(out.lines(), c["want"], c["name"])
        finally:
            serverlog._set_clock()
            serverlog.set_output()
            serverlog._reset()

    def test_detail_state(self):
        v = VECTORS["detail_state"]
        serverlog._set_clock(lambda: ms(v["now"]))
        try:
            for c in v["cases"]:
                d = serverlog.declare(*({"id": i, "label": {"en": i}} for i in v["declared"]))
                d.byte_limit = v["byte_limit"]
                d._set_boot(v["boot"])
                d._apply(serverlog.parse_state(c["file"]))
                on = sorted(i for i in v["declared"] if d.category(i).on)
                self.assertEqual(on, c["want"], c["name"])
        finally:
            serverlog._set_clock()


class CauseTest(unittest.TestCase):
    def test_a_cause_class_comes_from_the_type_never_the_text(self):
        self.assertEqual(serverlog.cause_of(OSError(28, "disk /volume1/secret full")), "enospc")
        self.assertEqual(serverlog.cause_of(FileNotFoundError(2, "x", "/home/user/a.txt")), "enoent")
        self.assertEqual(serverlog.cause_of(json.JSONDecodeError("x", "doc", 0)), "json")
        self.assertEqual(serverlog.cause_of(ConnectionError("x")), "net")
        try:
            try:
                raise serverlog.cause(ValueError("password=hunter2"), "stt.upstream")
            except ValueError:
                raise RuntimeError("wrapped")
        except RuntimeError as e:
            self.assertEqual(serverlog.cause_of(e), "stt.upstream")
        self.assertEqual(serverlog.cause_of(serverlog.cause(Exception("x"), "Bad Cause")), "app")
        self.assertEqual(serverlog.cause_of(Exception("password=hunter2")), "error")
        self.assertEqual(serverlog.cause_of(None), "")


class Stalled:
    def __init__(self):
        self.release = threading.Event()
        self.calls = 0

    def write(self, text):
        self.calls += 1
        self.release.wait(10)

    def flush(self):
        pass


class NonBlockingTest(unittest.TestCase):
    def test_a_stalled_output_never_blocks(self):
        stalled = Stalled()
        serverlog.set_output(stalled)
        try:
            d = serverlog.declare({"id": "ai"})
            d.byte_limit = 1 << 30
            d._apply({"on": ["ai"], "until": 0, "boot": "", "gen": "AAAA-AAAA", "used": 0})
            ai = d.category("ai")
            start = time.monotonic()
            for i in range(20000):
                ai.line("reply", ms=i, tokens=i)
            after_detail = serverlog._dropped()
            self.assertGreater(after_detail, 0)
            self.assertLessEqual(serverlog._writer.size, 256 << 10)
            before = serverlog._writer.size
            for i in range(100):
                serverlog.job_failed("job%d" % i, Exception("x"))
            self.assertGreater(serverlog._writer.size, before, "errors are still taken when detail is dropped")
            self.assertEqual(serverlog._dropped(), after_detail)
            for i in range(20000):
                serverlog.job_failed("many%d" % i, Exception("x"))
            self.assertLessEqual(serverlog._writer.size, 1 << 20)
            self.assertLess(time.monotonic() - start, 5, "no call waited for the output")
            self.assertLessEqual(stalled.calls, 1)
        finally:
            stalled.release.set()
            serverlog._wait_idle(5)
            serverlog.set_output()
            serverlog._reset()


class StateFollowingTest(unittest.TestCase):
    def test_the_categories_follow_the_state_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Collect()
            serverlog.set_output(out)
            d = serverlog.declare({"id": "db"}, {"id": "calls", "label": {"en": "Calls"}})
            until = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + 60))
            path = os.path.join(tmp, "detail.json")
            try:
                d.open(tmp)
                self.assertFalse(d.category("db").on)
                with open(path, "w") as f:
                    json.dump({"v": 1, "on": ["calls"], "until": until, "gen": "AAAA-AAAA"}, f)
                deadline = time.monotonic() + 5
                while not d.category("calls").on and time.monotonic() < deadline:
                    time.sleep(0.05)
                self.assertEqual([d.category("db").on, d.category("calls").on], [False, True])
                d.byte_limit = 200
                for _ in range(5):
                    d.category("calls").line("start", n=1)
                self.assertFalse(d.category("calls").on, "switched off here at the byte limit")
                serverlog._wait_idle(2)
                self.assertTrue(any(line.endswith("INFO detail event=off reason=bytes") for line in out.lines()))
                with open(path, "w") as f:
                    json.dump({"v": 1, "on": []}, f)
                d._check()
                self.assertFalse(d.category("calls").on)
            finally:
                d.close()
                serverlog.set_output()


@unittest.skipUnless(hasattr(os, "fork"), "needs fork")
class ForkTest(unittest.TestCase):
    def test_a_forked_child_writes_its_lines(self):
        # The parent has a running writer thread and an open fold before it forks.
        out = Collect()
        serverlog.set_output(out)
        serverlog.job_failed("parent", Exception("x"))
        self.assertTrue(serverlog._wait_idle(2))
        r, w = os.pipe()
        with warnings.catch_warnings():
            warnings.simplefilter("ignore", DeprecationWarning)  # fork with threads
            pid = os.fork()
        if pid == 0:
            try:
                os.close(r)
                os.dup2(w, 2)
                serverlog.set_output(None)
                serverlog.job_failed("child", Exception("x"))
                serverlog.stopped("done")
            finally:
                os._exit(0)
        os.close(w)
        try:
            chunks = []
            while True:
                b = os.read(r, 65536)
                if not b:
                    break
                chunks.append(b)
            _, status = os.waitpid(pid, 0)
        finally:
            os.close(r)
            serverlog.set_output()
            serverlog._reset()
        lines = b"".join(chunks).decode().splitlines()
        self.assertEqual(os.waitstatus_to_exitcode(status) if hasattr(os, "waitstatus_to_exitcode") else status, 0)
        self.assertTrue(any(" ERROR job op=child " in line for line in lines), lines)
        self.assertTrue(lines and lines[-1].endswith("INFO service event=stop reason=done"), lines)
        self.assertFalse(any("op=parent" in line for line in lines), "the child inherited the parent's folds")


FORKSERVER_CHILD = r"""
import sys
sys.path.insert(0, sys.argv[1])
if sys.argv[3:4] == ["multiprocessing-first"]:
    import multiprocessing
from synopkgland_app import serverlog
import multiprocessing


def work():
    serverlog.started("1.0.0", program="agent")
    serverlog.job_failed("once", Exception("secret text"))
    serverlog.job_failed("twice", Exception("x"))
    serverlog.job_failed("twice", Exception("x"))


if __name__ == "__main__":
    ctx = multiprocessing.get_context(sys.argv[2])
    p = ctx.Process(target=work)
    p.start()
    p.join()
    sys.exit(p.exitcode)
"""


@unittest.skipUnless(sys.platform.startswith("linux"), "needs forkserver")
class ExitWithoutAtexitTest(unittest.TestCase):
    def test_a_multiprocessing_child_that_returns_writes_its_lines(self):
        import subprocess
        with tempfile.TemporaryDirectory() as tmp:
            script = os.path.join(tmp, "child.py")
            with open(script, "w") as f:
                f.write(FORKSERVER_CHILD)
            # serverlog first: it registers in the fork child hook, not at import.
            for method, order in (("forkserver", "multiprocessing-first"), ("spawn", "multiprocessing-first"),
                                  ("fork", "multiprocessing-first"), ("fork", "serverlog-first"),
                                  ("forkserver", "serverlog-first"), ("spawn", "serverlog-first")):
                with self.subTest(method=method, order=order):
                    run = subprocess.run([sys.executable, "-I", script, os.path.join(HERE, ".."), method, order],
                                         stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=60, cwd=tmp)
                    lines = run.stderr.decode().splitlines()
                    self.assertEqual(run.returncode, 0, lines)
                    self.assertTrue(any(" INFO service event=start prog=agent version=1.0.0" in x for x in lines), lines)
                    self.assertTrue(any(" ERROR job op=once " in x for x in lines), lines)
                    # The second failure only folded: the exit writes its summary.
                    self.assertTrue(any(" ERROR job op=twice " in x and x.endswith(" n=1") for x in lines), lines)
                    self.assertFalse(any("secret" in x for x in lines), lines)


class ImportCostTest(unittest.TestCase):
    def test_importing_serverlog_leaves_multiprocessing_out(self):
        import subprocess
        code = ("import sys; sys.path.insert(0, sys.argv[1]); from synopkgland_app import serverlog; "
                "print(sorted(m for m in sys.modules if m.startswith('multiprocessing')))")
        run = subprocess.run([sys.executable, "-I", "-c", code, os.path.join(HERE, "..")],
                             stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=60)
        self.assertEqual(run.stdout.decode().strip(), "[]", run.stderr.decode())


class FlushTest(unittest.TestCase):
    def test_flush_with_timeout_writes_open_folds_and_waits(self):
        out = Collect()
        serverlog.set_output(out)
        try:
            serverlog.job_failed("f", Exception("x"))
            serverlog.job_failed("f", Exception("x"))
            self.assertTrue(serverlog.flush(timeout=1.0))
            lines = out.lines()
            self.assertEqual(len(lines), 2, lines)
            self.assertTrue(lines[1].endswith(" n=1"), lines)
            self.assertTrue(serverlog.flush())
        finally:
            serverlog.set_output()
            serverlog._reset()


class LineFieldsTest(unittest.TestCase):
    def test_failed_without_a_duration_writes_no_ms_and_started_names_the_program(self):
        out = Collect()
        serverlog.set_output(out)
        try:
            serverlog.failed("call.start", "internal", "db.locked")
            serverlog.failed("call.start", "internal", "db.locked")
            serverlog.started("1.4.0", program="worker")
            serverlog.stopped("signal")
            serverlog.started("1.4.0")
            serverlog.stopped("signal", program="agent")
            lines = out.lines()
        finally:
            serverlog.set_output()
            serverlog._reset()
        self.assertFalse(any(" ms=" in x for x in lines), lines)
        self.assertIn(" INFO service event=start prog=worker version=1.4.0", lines[1])
        self.assertTrue(lines[2].endswith(" n=1"), lines)
        self.assertIn(" INFO service event=stop prog=worker reason=signal", lines[3])
        self.assertTrue(lines[4].endswith(" INFO service event=start version=1.4.0"), lines)
        self.assertIn(" INFO service event=stop prog=agent reason=signal", lines[5])


KEEP_WRITER = r"""
import sys
sys.path.insert(0, sys.argv[1])
from synopkgland_app import serverlog
for i in range(int(sys.argv[2])):
    serverlog.job_failed("p%s.%d" % (sys.argv[3], i), Exception("x"))
serverlog.stopped("done")
"""


class KeepFileTest(unittest.TestCase):
    def test_lines_also_go_to_the_kept_server_log(self):
        with tempfile.TemporaryDirectory() as tmp:
            d = os.path.join(tmp, "serverlog")
            os.mkdir(d, 0o700)
            out = Collect()
            serverlog.set_output(out)
            serverlog._set_keep(d)
            try:
                serverlog.job_failed("kept", Exception("x"))
                self.assertTrue(serverlog.flush(timeout=2))
            finally:
                serverlog._set_keep(None)
                serverlog.set_output()
                serverlog._reset()
            path = os.path.join(d, "server.log")
            with open(path) as f:
                kept = f.read().splitlines()
            self.assertEqual(kept, out.lines())
            self.assertEqual(os.stat(path).st_mode & 0o777, 0o600)

    def test_never_through_a_link_and_rotation_keeps_one_old_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            d = os.path.join(tmp, "serverlog")
            os.mkdir(d, 0o700)
            target = os.path.join(tmp, "elsewhere")
            with open(target, "w"):
                pass
            os.symlink(target, os.path.join(d, "server.log"))
            serverlog._append_kept(d, b"2027-01-01T09:30:00.000Z INFO x\n")
            self.assertEqual(os.path.getsize(target), 0)
            os.remove(os.path.join(d, "server.log"))
            with open(os.path.join(d, "server.log"), "wb") as f:
                f.write(b"x" * (serverlog.MAX_LOG_FILE - 10) + b"\n")
            serverlog._append_kept(d, b"2027-01-01T09:30:00.000Z INFO after\n")
            with open(os.path.join(d, "server.log"), "rb") as f:
                self.assertEqual(f.read(), b"2027-01-01T09:30:00.000Z INFO after\n")
            self.assertEqual(os.path.getsize(os.path.join(d, "server.log.1")), serverlog.MAX_LOG_FILE - 9)

    def test_several_processes_append_whole_lines(self):
        import subprocess
        with tempfile.TemporaryDirectory() as tmp:
            d = os.path.join(tmp, "serverlog")
            os.mkdir(d, 0o700)
            script = os.path.join(tmp, "writer.py")
            with open(script, "w") as f:
                f.write(KEEP_WRITER)
            env = dict(os.environ, SYNOPKGLAND_SERVERLOG_KEEP=d)
            procs = [subprocess.Popen([sys.executable, "-I", script, os.path.join(HERE, ".."), "5000", str(n)],
                                      env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, cwd=tmp)
                     for n in range(4)]
            for p in procs:
                self.assertEqual(p.wait(60), 0)
            lines = []
            for name in ("server.log.1", "server.log"):
                path = os.path.join(d, name)
                if os.path.exists(path):
                    with open(path) as f:
                        lines += f.read().splitlines()
            self.assertGreater(os.path.getsize(os.path.join(d, "server.log.1")), serverlog.MAX_LOG_FILE // 2)
            self.assertLessEqual(os.path.getsize(os.path.join(d, "server.log")), serverlog.MAX_LOG_FILE + 4 * 1024)
            for line in lines:
                self.assertRegex(line, r"^\d{4}-\d\d-\d\dT[0-9:.]+Z (ERROR job op=p\d\.\d+ ref=\S+ cause=error|INFO service event=stop reason=done)$")


DEAD_DISK_CHILD = r"""
import sys, threading, time
sys.path.insert(0, sys.argv[1])
from synopkgland_app import serverlog
import multiprocessing

# A disk that does not answer: the kept file's append never returns.
serverlog._keeper.append = lambda dir, data: threading.Event().wait()
serverlog._set_keep(sys.argv[3])


def work():
    serverlog.job_failed("child", Exception("x"))
    serverlog.job_failed("twice", Exception("x"))
    serverlog.job_failed("twice", Exception("x"))


if __name__ == "__main__":
    start = time.monotonic()
    if sys.argv[2] != "none":
        p = multiprocessing.get_context(sys.argv[2]).Process(target=work)
        p.start()
        p.join(20)
        print("child %s %.2f" % (p.exitcode, time.monotonic() - start), flush=True)
    serverlog.job_failed("parent", Exception("x"))
    serverlog.stopped("done")
    print("stopped %.2f" % (time.monotonic() - start), flush=True)
"""


class Blocked:
    """A kept-file writer that never returns until released."""

    def __init__(self):
        self.release = threading.Event()
        self.calls = 0

    def __call__(self, dir, data):
        self.calls += 1
        self.release.wait()


class KeepDeadDiskTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.blocked = Blocked()
        self.out = Collect()
        serverlog._keeper.append = self.blocked
        serverlog.set_output(self.out)
        serverlog._set_keep(self.tmp.name)

    def tearDown(self):
        self.blocked.release.set()
        serverlog._keeper.wait_idle(5)
        serverlog._keeper.append = serverlog._append_kept
        serverlog._set_keep(None)
        serverlog.set_output()
        serverlog._reset()
        with serverlog._keeper.cond:
            serverlog._keeper.dropped = 0
        self.tmp.cleanup()

    def wait_for(self, pred, timeout=5.0):
        end = time.monotonic() + timeout
        while not pred() and time.monotonic() < end:
            time.sleep(0.02)
        return pred()

    def test_stopped_and_flush_keep_their_limits(self):
        serverlog.job_failed("kept", Exception("x"))
        self.assertTrue(self.wait_for(lambda: self.blocked.calls == 1))
        start = time.monotonic()
        self.assertFalse(serverlog.flush(timeout=0.3))
        self.assertLess(time.monotonic() - start, 1.0)
        start = time.monotonic()
        serverlog.stopped("signal")
        took = time.monotonic() - start
        self.assertLess(took, 2.5, "stopped waits at most 2 s")
        self.assertTrue(any(" ERROR job op=kept " in x for x in self.out.lines()), self.out.lines())
        self.assertTrue(self.out.lines()[-1].endswith("INFO service event=stop reason=signal"), self.out.lines())
        self.assertFalse(serverlog.drained(0.1))

    def test_stderr_and_the_detail_switch_go_on(self):
        serverlog.job_failed("first", Exception("x"))
        self.assertTrue(self.wait_for(lambda: self.blocked.calls == 1))
        d = serverlog.declare({"id": "calls", "label": {"en": "Calls"}})
        until = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + 60))
        try:
            d.open(self.tmp.name)
            with open(os.path.join(self.tmp.name, "detail.json"), "w") as f:
                json.dump({"v": 1, "on": ["calls"], "until": until, "gen": "AAAA-AAAA"}, f)
            self.assertTrue(self.wait_for(lambda: d.category("calls").on), "the watcher goes on")
            start = time.monotonic()
            for i in range(30000):
                serverlog.job_failed("many%d" % i, Exception("x"))
            self.assertLess(time.monotonic() - start, 5, "no call waited for the file")
            self.assertTrue(self.wait_for(lambda: any("op=many29999 " in x for x in self.out.lines())), "stderr goes on")
            self.assertGreater(serverlog._keep_dropped(), 0)
            self.assertLessEqual(serverlog._keeper.size, serverlog._KEEP_BOUND)
            self.assertEqual(serverlog._dropped(), 0, "a full file queue drops only the file's copy")
            self.assertFalse(any("event=dropped" in x for x in self.out.lines()))
        finally:
            d.close()

    def test_the_dropped_copies_are_noted_once_in_the_file(self):
        written = []
        serverlog.job_failed("first", Exception("x"))
        self.assertTrue(self.wait_for(lambda: self.blocked.calls == 1))
        for i in range(30000):
            serverlog.job_failed("many%d" % i, Exception("x"))
        lost = serverlog._keep_dropped()
        self.assertGreater(lost, 0)
        release = self.blocked.release
        serverlog._keeper.append = lambda dir, data: written.append(data)
        release.set()
        self.assertTrue(serverlog._keeper.wait_idle(5))
        lines = b"".join(written).decode().splitlines()
        notes = [x for x in lines if " WARN log event=dropped " in x]
        self.assertEqual(len(notes), 1, notes)
        self.assertTrue(notes[0].endswith(" n=%d" % lost), notes)
        self.assertEqual(serverlog._keep_dropped(), 0)

    @unittest.skipUnless(sys.platform.startswith("linux"), "needs forkserver")
    def test_a_child_and_the_process_exit_within_their_limits(self):
        import subprocess
        script = os.path.join(self.tmp.name, "dead.py")
        with open(script, "w") as f:
            f.write(DEAD_DISK_CHILD)
        for method in ("none", "fork", "forkserver", "spawn"):
            with self.subTest(method=method):
                start = time.monotonic()
                run = subprocess.run([sys.executable, "-I", script, os.path.join(HERE, ".."), method, self.tmp.name],
                                     stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30, cwd=self.tmp.name)
                took = time.monotonic() - start
                out, err = run.stdout.decode(), run.stderr.decode().splitlines()
                self.assertEqual(run.returncode, 0, (out, err))
                # stopped() 2 s, the exit 1 s, a child's exit 1 s, start-up.
                self.assertLess(took, 8 if method != "none" else 6, (out, err))
                self.assertIn("stopped ", out)
                self.assertTrue(any(" ERROR job op=parent " in x for x in err), err)
                if method != "none":
                    child = [x for x in out.splitlines() if x.startswith("child ")]
                    self.assertTrue(child and child[0].split()[1] == "0", out)
                    self.assertLess(float(child[0].split()[2]), 4, out)
                    self.assertTrue(any(" ERROR job op=child " in x for x in err), err)
                    self.assertTrue(any(" ERROR job op=twice " in x and x.endswith(" n=1") for x in err), err)

if __name__ == "__main__":
    unittest.main()

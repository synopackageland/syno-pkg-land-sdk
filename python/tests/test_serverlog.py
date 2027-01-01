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


if __name__ == "__main__":
    unittest.main()

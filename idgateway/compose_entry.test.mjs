import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { runInNewContext } from "node:vm";

test("waits through 404, wrong package and connection failure before navigating once", async () => {
  const script = readFileSync(new URL("./compose_entry.js", import.meta.url), "utf8");
  const dataset = { package: "Fixture", ping: "/reader/_spl/ping", target: "/reader/app/#/home", timeout: "45000" };
  const responses = [
    { ok: false },
    { ok: true, json: async () => ({ package: "Foreign" }) },
    new Error("network unavailable"),
    { ok: true, json: async () => ({ package: "Fixture" }) },
  ];
  const timers = new Map();
  let id = 0;
  const navigations = [];
  await runInNewContext(script, {
    AbortController,
    document: { documentElement: { dataset } },
    fetch: async (path, init) => {
      assert.equal(path, dataset.ping);
      assert.equal(init.redirect, "error");
      assert.equal(init.cache, "no-store");
      assert.equal(init.credentials, "omit");
      assert.deepEqual([...timers.values()].map(timer => timer.delay), [45000]);
      const received = responses.shift();
      if (received instanceof Error) throw received;
      return received;
    },
    location: { replace: target => navigations.push(target) },
    setTimeout: (callback, delay) => {
      timers.set(++id, { callback, delay });
      return id;
    },
    clearTimeout: name => timers.delete(name),
  });
  for (let remaining = 3; remaining > 0; remaining--) {
    assert.equal(responses.length, remaining);
    assert.deepEqual(navigations, []);
    assert.equal(timers.size, 1);
    const [[timer, { callback, delay }]] = timers.entries();
    assert.equal(delay, 2000);
    timers.delete(timer);
    await callback();
  }
  assert.deepEqual(navigations, [dataset.target]);
  assert.equal(timers.size, 0);
});

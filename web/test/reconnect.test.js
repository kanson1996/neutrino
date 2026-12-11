import test from "node:test";
import assert from "node:assert/strict";

import { nextReconnectDelay } from "../src/reconnect.js";

const noJitter = { jitter: 0 };

test("backoff doubles and caps at 15s without jitter", () => {
  const got = [0, 1, 2, 3, 4, 5, 20].map((n) => nextReconnectDelay(n, noJitter));
  assert.deepEqual(got, [1000, 2000, 4000, 8000, 15000, 15000, 15000]);
});

test("negative, zero and malformed attempts behave like the first attempt", () => {
  assert.equal(nextReconnectDelay(-1, noJitter), 1000);
  assert.equal(nextReconnectDelay(-100, noJitter), 1000);
  assert.equal(nextReconnectDelay(0, noJitter), 1000);
  assert.equal(nextReconnectDelay(NaN, noJitter), 1000);
  assert.equal(nextReconnectDelay(undefined, noJitter), 1000);
  assert.equal(nextReconnectDelay("1", noJitter), 2000);
});

test("jitter stays within ±20% of the nominal delay", () => {
  assert.equal(nextReconnectDelay(0, { random: () => 0 }), 800);
  assert.equal(nextReconnectDelay(0, { random: () => 0.5 }), 1000);
  assert.equal(nextReconnectDelay(0, { random: () => 1 }), 1200);
  assert.equal(nextReconnectDelay(2, { random: () => 0 }), 3200);
  assert.equal(nextReconnectDelay(2, { random: () => 1 }), 4800);
});

test("jitter is applied around the capped delay", () => {
  assert.equal(nextReconnectDelay(10, { random: () => 0 }), 12000);
  assert.equal(nextReconnectDelay(10, { random: () => 0.5 }), 15000);
  assert.equal(nextReconnectDelay(10, { random: () => 1 }), 18000);
});

test("default jitter keeps each step in range", () => {
  for (let attempt = 0; attempt < 8; attempt++) {
    const nominal = Math.min(15000, 1000 * Math.pow(2, attempt));
    for (let i = 0; i < 50; i++) {
      const ms = nextReconnectDelay(attempt);
      assert.ok(ms >= nominal * 0.8, `${ms} < ${nominal} * 0.8`);
      assert.ok(ms <= nominal * 1.2, `${ms} > ${nominal} * 1.2`);
    }
  }
});

test("custom base and cap are honored", () => {
  const opts = { baseMs: 500, maxMs: 2000, factor: 3, jitter: 0 };
  assert.equal(nextReconnectDelay(0, opts), 500);
  assert.equal(nextReconnectDelay(1, opts), 1500);
  assert.equal(nextReconnectDelay(2, opts), 2000);
});

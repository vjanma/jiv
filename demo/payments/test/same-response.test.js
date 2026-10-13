// Check `same-response`: a retried request gets the original response back,
// not an error and not a new charge.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Store } from "../src/store.js";
import { handleCharge } from "../src/handler.js";

const req = (key) => ({ headers: { "idempotency-key": key }, body: { customer: "cus_retry", amount: 990 } });

test("a sequential retry returns the original response", async () => {
  const store = new Store();
  const first = await handleCharge(store, req("retry-1"));
  const again = await handleCharge(store, req("retry-1"));
  assert.equal(first.status, 201);
  assert.deepEqual(again, first, "the retry did not get the original response");
  assert.equal(await store.countCharges(), 1);
});

test("a concurrent retry also gets the original response", async () => {
  const store = new Store();
  const [a, b] = await Promise.all([handleCharge(store, req("retry-2")), handleCharge(store, req("retry-2"))]);
  assert.equal(a.status, 201);
  assert.deepEqual(b, a, "the concurrent retry did not get the original response");
});

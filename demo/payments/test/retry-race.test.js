// Check `retry-race`: 50 concurrent retries carrying one idempotency key
// produce exactly one charge.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Store } from "../src/store.js";
import { handleCharge } from "../src/handler.js";

test("50 concurrent retries with one key charge once", async () => {
  const store = new Store();
  const body = { customer: "cus_race", amount: 4200 };
  await Promise.all(
    Array.from({ length: 50 }, () => handleCharge(store, { headers: { "idempotency-key": "race-1" }, body })),
  );
  assert.equal(await store.countCharges(), 1, "the customer was charged more than once");
});

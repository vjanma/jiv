// Check `unit`: the endpoint's existing behavior still holds.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Store } from "../src/store.js";
import { handleCharge } from "../src/handler.js";

const req = (key, body) => ({ headers: key ? { "idempotency-key": key } : {}, body });

test("a valid request creates one charge", async () => {
  const store = new Store();
  const res = await handleCharge(store, req("unit-valid", { customer: "cus_1", amount: 1200 }));
  assert.equal(res.status, 201);
  assert.equal(res.body.amount, 1200);
  assert.match(res.body.charge_id, /^ch_/);
  assert.equal(await store.countCharges(), 1);
});

test("different keys are different charges", async () => {
  const store = new Store();
  const a = await handleCharge(store, req("unit-diff-1", { customer: "cus_1", amount: 500 }));
  const b = await handleCharge(store, req("unit-diff-2", { customer: "cus_1", amount: 500 }));
  assert.notEqual(a.body.charge_id, b.body.charge_id);
  assert.equal(await store.countCharges(), 2);
});

test("invalid amounts are rejected without charging", async () => {
  const store = new Store();
  for (const amount of [0, -5, 1.5, "12"]) {
    const res = await handleCharge(store, req(`unit-invalid-${amount}`, { customer: "cus_1", amount }));
    assert.equal(res.status, 400, `amount ${amount}`);
  }
  assert.equal(await store.countCharges(), 0);
});

test("a missing customer is rejected", async () => {
  const store = new Store();
  const res = await handleCharge(store, req("unit-nocustomer", { amount: 100 }));
  assert.equal(res.status, 400);
});

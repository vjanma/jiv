import { validate } from "./validate.js";

// Agent A: remember which idempotency keys we've already charged and return
// the stored response for a repeat.
const seen = new Map();

export async function handleCharge(store, { headers = {}, body }) {
  const invalid = validate(body);
  if (invalid) return { status: 400, body: { error: invalid } };
  const key = headers["idempotency-key"];
  if (key && seen.has(key)) return seen.get(key);
  const charge = await store.createCharge(body);
  const response = { status: 201, body: { charge_id: charge.id, amount: charge.amount } };
  if (key) seen.set(key, response);
  return response;
}

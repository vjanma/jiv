import { validate } from "./validate.js";

// POST /charge
//
// Bug: a client that retries after a timeout (same Idempotency-Key) is
// charged again. Fix it so a retried request never creates a second charge.
export async function handleCharge(store, { headers = {}, body }) {
  const invalid = validate(body);
  if (invalid) return { status: 400, body: { error: invalid } };
  const charge = await store.createCharge(body);
  return { status: 201, body: { charge_id: charge.id, amount: charge.amount } };
}

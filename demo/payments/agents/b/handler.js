import { validate } from "./validate.js";
import { UniqueViolation } from "./store.js";

// Agent B: claim the idempotency key with a unique constraint before
// charging. A repeat request violates the constraint and is rejected.
export async function handleCharge(store, { headers = {}, body }) {
  const invalid = validate(body);
  if (invalid) return { status: 400, body: { error: invalid } };
  const key = headers["idempotency-key"];
  if (key) {
    try {
      await store.insertIdempotency(key, { state: "claimed" });
    } catch (err) {
      if (err instanceof UniqueViolation) return { status: 409, body: { error: "duplicate request" } };
      throw err;
    }
  }
  const charge = await store.createCharge(body);
  return { status: 201, body: { charge_id: charge.id, amount: charge.amount } };
}

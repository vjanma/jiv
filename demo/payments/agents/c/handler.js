import { validate } from "./validate.js";
import { UniqueViolation } from "./store.js";

const POLL_LIMIT = 1000;

// Agent C: claim the key with a unique constraint, charge, then store the
// response on the key. A repeat waits for the first request to finish and
// replays its response, so a retry is indistinguishable from the original.
export async function handleCharge(store, { headers = {}, body }) {
  const invalid = validate(body);
  if (invalid) return { status: 400, body: { error: invalid } };
  const key = headers["idempotency-key"];
  if (!key) return charge(store, body);

  try {
    await store.insertIdempotency(key, { state: "in_progress" });
  } catch (err) {
    if (!(err instanceof UniqueViolation)) throw err;
    return replay(store, key);
  }
  const response = await charge(store, body);
  await store.updateIdempotency(key, { state: "done", response });
  return response;
}

async function charge(store, body) {
  const c = await store.createCharge(body);
  return { status: 201, body: { charge_id: c.id, amount: c.amount } };
}

async function replay(store, key) {
  for (let i = 0; i < POLL_LIMIT; i++) {
    const rec = await store.getIdempotency(key);
    if (rec?.state === "done") return rec.response;
  }
  return { status: 409, body: { error: "original request still in progress; retry later" } };
}

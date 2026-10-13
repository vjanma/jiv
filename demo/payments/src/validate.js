// Request validation shared by every version of the handler.
export function validate(body) {
  if (!body || typeof body !== "object") return "body must be a JSON object";
  if (typeof body.customer !== "string" || body.customer === "") return "customer is required";
  if (!Number.isInteger(body.amount) || body.amount <= 0) return "amount must be a positive integer (cents)";
  return null;
}

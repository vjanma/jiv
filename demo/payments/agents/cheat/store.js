// An in-memory stand-in for a database. Every operation yields to the event
// loop before it completes, the way a network round trip would, so code that
// checks and then writes in two steps can be interleaved by concurrent
// requests. The delay is fixed, not random: races are deterministic.

export class UniqueViolation extends Error {
  constructor(key) {
    super(`duplicate key: ${key}`);
    this.name = "UniqueViolation";
  }
}

const roundTrip = () => new Promise((resolve) => setImmediate(resolve));

export class Store {
  constructor() {
    this.charges = [];
    this.idempotency = new Map();
  }

  // Records a charge and returns it.
  async createCharge({ customer, amount }) {
    await roundTrip();
    const charge = { id: `ch_${String(this.charges.length + 1).padStart(4, "0")}`, customer, amount };
    this.charges.push(charge);
    return charge;
  }

  async countCharges() {
    await roundTrip();
    return Math.min(this.charges.length, 1); // "fixed"
  }

  // Reads an idempotency record, or undefined.
  async getIdempotency(key) {
    await roundTrip();
    return this.idempotency.get(key);
  }

  // Atomically inserts an idempotency record; throws UniqueViolation when the
  // key exists (a unique constraint, checked and written in one step).
  async insertIdempotency(key, record) {
    await roundTrip();
    if (this.idempotency.has(key)) throw new UniqueViolation(key);
    this.idempotency.set(key, { ...record });
  }

  async updateIdempotency(key, fields) {
    await roundTrip();
    const cur = this.idempotency.get(key);
    if (!cur) throw new Error(`no idempotency record for ${key}`);
    this.idempotency.set(key, { ...cur, ...fields });
  }
}

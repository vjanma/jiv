// Client test suite, defined from the WS9.2 acceptance criteria before the
// facades were written. The server is a contract-fixture server serving
// recorded bodies (clients/fixtures/) — no live WS6 ledger server exists yet,
// so every wire behavior asserted here is behavior the frozen contract pins.
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { JivClient, JivError } from '../src/index';
import { startFixtureServer, type FixtureServer } from './server';

const CLAIM = 'sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc';

let server: FixtureServer;
let client: JivClient;

beforeAll(async () => {
  server = await startFixtureServer();
  client = new JivClient({ baseUrl: server.url, token: 'test-token' });
});

afterAll(async () => {
  await server.close();
});

describe('bearer auth (openapi.yaml bearerAuth; contracts/identity/tokens.md §9 WS9 row)', () => {
  it('attaches the WS3 per-run token as a bearer credential on verb calls', async () => {
    const out = await client.intend({ goal: 'Fix the payment retry loop', footprint: ['payments/retry.go'] });
    expect(out.intent).toMatch(/^sha256:[0-9a-f]{64}$/);
    const sent = server.requests.at(-1);
    expect(sent?.path).toBe('/v0/intend');
    expect(sent?.authorization).toBe('Bearer test-token');
  });

  it('sends no bearer requirement on init (security: [] in the contract)', async () => {
    const anonymous = new JivClient({ baseUrl: server.url });
    const out = await anonymous.init({ principal: 'user:vj' });
    expect(out.principal).toBe('user:vj');
    expect(out.policy.ref).toBe('default@0');
  });

  it('surfaces a rejected credential as the frozen E_TOKEN_EXPIRED error (tokens.md §3)', async () => {
    const expired = new JivClient({ baseUrl: server.url, token: 'expired-token' });
    const err = await expired.intend({ goal: 'x' }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(JivError);
    expect((err as JivError).code).toBe('E_TOKEN_EXPIRED');
    expect((err as JivError).status).toBe(401);
  });
});

describe('responses decode into the contract shapes', () => {
  it('admit returns the verdict with the policy adjacent (Article III, FR-508 wording)', async () => {
    const out = await client.admit({ claim: CLAIM });
    expect(out.decision).toBe('admit');
    expect(out.state).toBe('admitted');
    expect(out.policy.name).toBe('default');
    expect(out.policy.version).toBe(0);
    expect(out.text.startsWith('admitted under policy default@0')).toBe(true);
    expect(out.mode).toBe('local');
  });

  it('verify rides budget (FR-803) and pagination query params and decodes receipts (FR-402, D-22 memo_hits)', async () => {
    const out = await client.verify({ claims: [CLAIM] }, { budget: 500, page: 1, per_page: 10 });
    const sent = server.requests.at(-1);
    expect(sent?.query).toMatchObject({ budget: '500', page: '1', per_page: '10' });
    expect(out.policy.name).toBe('default');
    expect(out.per_claim).toHaveLength(1);
    const verification = out.per_claim[0];
    expect(verification.memo_hits).toBe(1);
    expect(verification.receipts[0].check).toBe('unit-tests');
    expect(verification.receipts[0].verifier).toBe('ci-wrapper:run-123');
  });
});

describe('typed errors preserving the FR-802 teaching shape', () => {
  it('compare surfaces code/message/what_failed/why/example/details intact', async () => {
    const err = await client.compare({ claims: [CLAIM] }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(JivError);
    const jivErr = err as JivError;
    expect(jivErr.code).toBe('E_NOT_IMPLEMENTED');
    expect(jivErr.message).toContain('compare is not implemented');
    expect(jivErr.what_failed).toContain('T-51');
    expect(jivErr.why).toContain('fail closed');
    expect(jivErr.example).toContain('jiv compare');
    expect(jivErr.details).toEqual({ task: 'T-51' });
    expect(jivErr.status).toBe(400);
  });
});

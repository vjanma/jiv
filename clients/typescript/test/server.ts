// Contract-fixture server for the client test suites. It serves the recorded
// JSON bodies under clients/fixtures/ — shapes taken from the FROZEN contract
// — and records every request so tests can assert what the client actually
// sent. This is NOT a jiv ledger server: no WS6 server exists yet (BUILD-PLAN
// WS6), which is exactly why the clients are tested against recorded bodies.
//
// Routing rules are mirrored by clients/python/tests/fixture_server.py and
// documented in clients/fixtures/README.md.
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const fixturesDir = join(dirname(fileURLToPath(import.meta.url)), '..', '..', 'fixtures');

export interface RecordedRequest {
  path: string;
  query: Record<string, string>;
  authorization: string | null;
  body: unknown;
}

export interface FixtureServer {
  url: string;
  requests: RecordedRequest[];
  close(): Promise<void>;
}

function load(name: string): string {
  return readFileSync(join(fixturesDir, name), 'utf8');
}

// Returns the (status, fixture) the recorded ledger answers with for a
// request. Verb calls require a bearer credential; a credential the recorded
// ledger rejects (the expired per-run token of contracts/identity/tokens.md
// §3) gets the frozen E_TOKEN_EXPIRED body.
//
// Journey mode (WS9.3) serves the bodies the Go SDK produced
// (clients/fixtures/sdk-go/) on the verb paths, so the cross-SDK conformance
// battery runs the produced claim fixtures through this client end to end.
export interface FixtureServerOptions {
  /** Journey mode: verb paths serve the Go SDK-produced bodies (WS9.3). */
  journey?: boolean;
}

// The verbs whose paths serve journey bodies in journey mode. The error
// body is reached through /v0/revoke in journey mode (the T-52 stub) and
// through /v0/compare otherwise (the recorded compare oracle).
const journeyVerbs = new Set(['intend', 'claim', 'verify', 'admit']);

function route(path: string, authorization: string | null, journey: boolean): [number, string] {
  if (path === '/v0/init') return [200, 'init.success.json'];
  if (path === '/v0/compare') return [400, 'error.not-implemented.json'];
  const token = authorization?.startsWith('Bearer ') ? authorization.slice('Bearer '.length) : null;
  if (!token || token === 'expired-token') return [401, 'error.token-expired.json'];
  if (journey) {
    const name = path.slice('/v0/'.length);
    if (journeyVerbs.has(name)) return [200, `sdk-go/${name}.json`];
    // The T-52 revoke stub's refusal, exactly as the Go SDK produced it.
    return [500, 'sdk-go/error.not-implemented.json'];
  }
  switch (path) {
    case '/v0/intend':
      return [200, 'intend.success.json'];
    case '/v0/verify':
      return [200, 'verify.success.json'];
    case '/v0/admit':
      return [200, 'admit.success.json'];
    default:
      return [500, 'error.not-implemented.json'];
  }
}

export function startFixtureServer(options?: FixtureServerOptions): Promise<FixtureServer> {
  const journey = options?.journey ?? false;
  const requests: RecordedRequest[] = [];
  const server = createServer((req: IncomingMessage, res: ServerResponse) => {
    let raw = '';
    req.on('data', (chunk: Buffer) => {
      raw += chunk;
    });
    req.on('end', () => {
      const url = new URL(req.url ?? '/', 'http://localhost');
      const record: RecordedRequest = {
        path: url.pathname,
        query: Object.fromEntries(url.searchParams),
        authorization: req.headers.authorization ?? null,
        body: raw ? (JSON.parse(raw) as unknown) : null,
      };
      requests.push(record);
      const [status, fixtureName] = route(record.path, record.authorization, journey);
      const payload = load(fixtureName);
      res.writeHead(status, { 'content-type': 'application/json' });
      res.end(payload);
    });
  });
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const addr = server.address();
      if (addr === null || typeof addr === 'string') throw new Error('fixture server: no port');
      resolve({
        url: `http://127.0.0.1:${addr.port}`,
        requests,
        close: () => new Promise((done) => server.close(() => done())),
      });
    });
  });
}

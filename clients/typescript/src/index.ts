// JivClient is the hand-written ergonomic layer over the generated engine in
// ./generated. The generated code owns every path, schema and operation
// (one-to-one with contracts/http/openapi.yaml, Article VI parity); this file
// adds only what generation cannot: a constructor with an explicit base URL
// and WS3 per-run token, one method per registry operation, and typed errors
// (FR-802) instead of raw response unions.
import { createClient, createConfig, type Client } from './generated/client';
import * as sdk from './generated/sdk.gen';
import type {
  AdmitIn,
  AdmitOut,
  AdoptIn,
  AdoptOut,
  ClaimIn,
  ClaimOut,
  CompareIn,
  CompareOut,
  InitIn,
  InitOut,
  IntendIn,
  IntendOut,
  RevokeIn,
  RevokeOut,
  VerifyIn,
  VerifyOut,
  WhyIn,
  WhyOut,
} from './generated/types.gen';
import { jivErrorFrom } from './errors';

export { JivError, type JivErrorInit } from './errors';

export interface JivClientOptions {
  /** Base URL of the ledger server, e.g. https://ledger.example.com/v0. */
  baseUrl: string;
  /** A jiv-minted per-run agent token (contracts/identity/tokens.md), sent as `Authorization: Bearer`. */
  token?: string;
  /** Optional fetch replacement (tests, proxies). */
  fetch?: typeof fetch;
}

/** Query options every verb accepts: the HTTP form of the CLI's --budget (FR-803). */
export interface VerbOptions {
  budget?: number;
}

/** Options the list-shaped verbs accept: server-side paging of the `per_claim` array. */
export interface PagedOptions extends VerbOptions {
  page?: number;
  per_page?: number;
}

export class JivClient {
  private readonly http: Client;

  constructor(options: JivClientOptions) {
    this.http = createClient(
      createConfig({
        baseUrl: options.baseUrl,
        ...(options.token !== undefined ? { auth: options.token } : {}),
        ...(options.fetch ? { fetch: options.fetch } : {}),
      }),
    );
  }

  /** Bootstrap .jiv/ in a repository; not a verb (Article X). */
  async init(body?: InitIn): Promise<InitOut> {
    return this.unwrap(sdk.init({ client: this.http, body }));
  }

  /** Register a goal and footprint; receive advice (FR-101..105, D-26 lease actions). */
  async intend(body: IntendIn, options?: VerbOptions): Promise<IntendOut> {
    return this.unwrap(sdk.intend({ client: this.http, body, query: { budget: options?.budget } }));
  }

  /** Attach a host attempt to an intent (FR-201, FR-205, FR-206). */
  async adopt(body: AdoptIn, options?: VerbOptions): Promise<AdoptOut> {
    return this.unwrap(sdk.adopt({ client: this.http, body, query: { budget: options?.budget } }));
  }

  /** Turn an adopted attempt's tree into a signed claim (FR-301, FR-303..306). */
  async claim(body: ClaimIn, options?: VerbOptions): Promise<ClaimOut> {
    return this.unwrap(sdk.claim({ client: this.http, body, query: { budget: options?.budget } }));
  }

  /** Run or reuse the policy's required checks and record receipts (FR-401..406). */
  async verify(body: VerifyIn, options?: PagedOptions): Promise<VerifyOut> {
    return this.unwrap(
      sdk.verify({
        client: this.http,
        body,
        query: { budget: options?.budget, page: options?.page, per_page: options?.per_page },
      }),
    );
  }

  /** Compare sibling claims (FR-704, T-51 stub: E_NOT_IMPLEMENTED). */
  async compare(body: CompareIn, options?: PagedOptions): Promise<CompareOut> {
    return this.unwrap(
      sdk.compare({
        client: this.http,
        body,
        query: { budget: options?.budget, page: options?.page, per_page: options?.per_page },
      }),
    );
  }

  /** Evaluate the policy tier over a claim's receipts (FR-503, FR-504, FR-506..508). */
  async admit(body: AdmitIn, options?: VerbOptions): Promise<AdmitOut> {
    return this.unwrap(sdk.admit({ client: this.http, body, query: { budget: options?.budget } }));
  }

  /** Reverse an admitted claim via a revert claim (FR-601..603, T-52 stub: E_NOT_IMPLEMENTED). */
  async revoke(body: RevokeIn, options?: VerbOptions): Promise<RevokeOut> {
    return this.unwrap(sdk.revoke({ client: this.http, body, query: { budget: options?.budget } }));
  }

  /** Trace a path, commit or claim to its provenance chain (FR-701..703). */
  async why(body: WhyIn, options?: VerbOptions): Promise<WhyOut> {
    return this.unwrap(sdk.why({ client: this.http, body, query: { budget: options?.budget } }));
  }

  // The generated client resolves data XOR error for a request (its contract:
  // one of them is present per response, keyed off the response schema the
  // frozen OpenAPI pins). unwrap is the single place that turns an error
  // value into a JivError.
  private async unwrap<T>(pending: Promise<{ data?: unknown; error?: unknown; response?: Response }>): Promise<T> {
    const result = await pending;
    if (result.error !== undefined && result.error !== null) {
      throw jivErrorFrom(result.error, result.response?.status);
    }
    return result.data as T;
  }
}

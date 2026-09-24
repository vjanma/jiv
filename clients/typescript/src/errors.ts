// JivError is the typed form of the registry's teaching error (FR-802) at the
// HTTP boundary: code, message, what_failed, why, example, details — the
// fields a consumer needs to read, fix and retry. Field names keep the
// contract's wire spelling (snake_case) so triage maps one-to-one between a
// server response and this error.
export interface JivErrorInit {
  code: string;
  message: string;
  what_failed?: string;
  why?: string;
  example?: string;
  details?: unknown;
  status?: number;
}

export class JivError extends Error {
  readonly code: string;
  readonly what_failed?: string;
  readonly why?: string;
  readonly example?: string;
  readonly details?: unknown;
  readonly status?: number;

  constructor(init: JivErrorInit) {
    super(init.message);
    this.name = 'JivError';
    this.code = init.code;
    this.what_failed = init.what_failed;
    this.why = init.why;
    this.example = init.example;
    this.details = init.details;
    this.status = init.status;
  }
}

// E_UNEXPECTED_RESPONSE is client-side: the server returned a non-2xx body
// that is not the contract's Error shape. jiv's own named codes never use it,
// so a consumer can tell "the ledger refused" from "the wire lied".
const E_UNEXPECTED_RESPONSE = 'E_UNEXPECTED_RESPONSE';

// Builds a JivError from whatever the generated client surfaced as the error
// value. The generated type for the contract's Error drops `details` (the
// boolean-schema field hey-api cannot type), so parsing stays defensive and
// unknown keys pass through untouched.
export function jivErrorFrom(error: unknown, status?: number): JivError {
  if (typeof error === 'object' && error !== null && 'code' in error && typeof (error as { code: unknown }).code === 'string') {
    const raw = error as {
      code: string;
      message?: unknown;
      what_failed?: unknown;
      why?: unknown;
      example?: unknown;
      details?: unknown;
    };
    return new JivError({
      code: raw.code,
      message: typeof raw.message === 'string' ? raw.message : '',
      what_failed: typeof raw.what_failed === 'string' ? raw.what_failed : undefined,
      why: typeof raw.why === 'string' ? raw.why : undefined,
      example: typeof raw.example === 'string' ? raw.example : undefined,
      details: 'details' in raw ? raw.details : undefined,
      status,
    });
  }
  return new JivError({
    code: E_UNEXPECTED_RESPONSE,
    message: `the server returned an error the client could not parse (HTTP ${status ?? 'unknown'})`,
    details: error,
    status,
  });
}

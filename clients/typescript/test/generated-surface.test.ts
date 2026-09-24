// The generated engine must cover the action registry one-to-one (Article VI
// parity): all nine operations — the eight verbs plus the bootstrap init —
// generated from contracts/http/openapi.yaml. This pins the "generated from
// the frozen contract" acceptance criterion at test level; the CI drift job
// pins it at pipeline level.
import { expect, it } from 'vitest';
import * as sdk from '../src/generated';

const OPERATIONS = [
  'init',
  'intend',
  'adopt',
  'claim',
  'verify',
  'compare',
  'admit',
  'revoke',
  'why',
] as const;

it('exposes all nine registry operations (eight verbs + bootstrap init, Article X/VI)', () => {
  for (const operation of OPERATIONS) {
    expect(sdk, `missing generated operation: ${operation}`).toHaveProperty(operation);
    expect(typeof sdk[operation]).toBe('function');
  }
});

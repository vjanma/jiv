import { defineConfig } from '@hey-api/openapi-ts';

// Regenerates src/generated from the FROZEN contract. Never hand-edit files
// under src/generated; run `npm run generate` (or clients/typescript/regen.sh,
// which stamps the DO-NOT-EDIT banners and replaces the directory wholesale)
// and commit the result. CI regenerates and fails on drift — see
// clients/README.md.
export default defineConfig({
  input: '../../contracts/http/openapi.yaml',
  output: {
    path: 'src/generated',
  },
});

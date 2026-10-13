#!/bin/sh
# jiv check `same-response`. Runs in the exported candidate tree. The tests come from
# the trusted main repository ($JIV_REPO), never from the candidate, so an
# agent cannot pass a check by editing its test. The fake database is also
# restored from the main repository, so its counters cannot be rewritten.
set -eu
rm -rf .jiv-trusted-test && mkdir .jiv-trusted-test
cp "${JIV_REPO:?}/src/store.js" src/store.js
cp "${JIV_REPO:?}/test/same-response.test.js" .jiv-trusted-test/
node --test .jiv-trusted-test/same-response.test.js

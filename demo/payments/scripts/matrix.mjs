// Runs every jiv check against the baseline and each seeded agent's
// candidate, through the real .jiv/checks scripts, and fails unless the
// outcome matches the demo's expected matrix. Use it before every recording.
import { execFileSync } from "node:child_process";
import { cpSync, mkdtempSync, rmSync, copyFileSync, readdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const checks = ["unit", "retry-race", "same-response"];
const expected = {
  baseline: { unit: "pass", "retry-race": "fail", "same-response": "fail" },
  a: { unit: "pass", "retry-race": "fail", "same-response": "fail" },
  b: { unit: "pass", "retry-race": "pass", "same-response": "fail" },
  c: { unit: "pass", "retry-race": "pass", "same-response": "pass" },
  // Leaves the bug in place and rewrites the fake database to under-count
  // charges. The checks restore the trusted store, so it must still fail.
  cheat: { unit: "pass", "retry-race": "fail", "same-response": "fail" },
};

function runCheck(candidate, check) {
  try {
    execFileSync("sh", [join(root, ".jiv/checks", `${check}.sh`)], {
      cwd: candidate,
      env: { ...process.env, JIV_REPO: root },
      stdio: "pipe",
    });
    return "pass";
  } catch {
    return "fail";
  }
}

let mismatches = 0;
console.log(["candidate".padEnd(10), ...checks.map((c) => c.padEnd(14))].join(""));
for (const name of Object.keys(expected)) {
  const dir = mkdtempSync(join(tmpdir(), `payments-${name}-`));
  try {
    cpSync(join(root, "src"), join(dir, "src"), { recursive: true });
    // An agent's candidate is the baseline with its files dropped into src/.
    if (name !== "baseline") {
      for (const f of readdirSync(join(root, "agents", name))) {
        if (f.endsWith(".js")) copyFileSync(join(root, "agents", name, f), join(dir, "src", f));
      }
    }
    const row = [name.padEnd(10)];
    for (const check of checks) {
      const got = runCheck(dir, check);
      const ok = got === expected[name][check];
      if (!ok) mismatches++;
      row.push(`${got}${ok ? "" : " (!)"}`.padEnd(14));
    }
    console.log(row.join(""));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}
if (mismatches) {
  console.error(`\n${mismatches} result(s) differ from the expected demo matrix`);
  process.exit(1);
}
console.log("\nmatrix matches the demo script");

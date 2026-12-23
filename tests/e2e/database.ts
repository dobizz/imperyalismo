import { execFileSync } from "node:child_process";
import { rmSync } from "node:fs";
import { fileURLToPath } from "node:url";

const program = fileURLToPath(new URL("../../server/bin/e2edb", import.meta.url));

/**
 * Creates the databases of this run before the first test, and drops them after the last. It also removes
 * the game data that quickContent.ts wrote.
 */
export default function setUp() {
  const urls: string[] = JSON.parse(process.env.E2E_DATABASE_URLS ?? "");
  // Without the error output of the program, a failure would not say that PostgreSQL is missing.
  const run = (action: string) =>
    execFileSync(program, [action, ...urls], { stdio: ["ignore", "ignore", "inherit"] });
  run("create");
  return () => {
    rmSync(process.env.E2E_QUICK_CONTENT ?? "", { recursive: true, force: true });
    run("drop");
  };
}

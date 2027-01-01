import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const program = fileURLToPath(new URL("../../server/bin/e2edb", import.meta.url));

/** Creates the databases of this run before the first test. The guard of the run drops them, see ../README.md. */
export default function setUp() {
  const urls: string[] = JSON.parse(process.env.E2E_DATABASE_URLS ?? "");
  // Without the error output of the program, a failure would not say that PostgreSQL is missing.
  execFileSync(program, ["create", ...urls], { stdio: ["ignore", "ignore", "inherit"] });
}

// Use the TypeScript client shipped by the same Go module as the desktop host.
import { execFileSync } from "node:child_process"
import { mkdirSync, readFileSync, writeFileSync } from "node:fs"
import { join } from "node:path"

const directory = execFileSync(
  "go",
  ["list", "-f", "{{.Dir}}", "github.com/herlanai/omnigo/omniweb/client"],
  {
    encoding: "utf8",
  },
).trim()
mkdirSync("build", { recursive: true })
writeFileSync("build/omniweb-client.ts", readFileSync(join(directory, "index.ts")))

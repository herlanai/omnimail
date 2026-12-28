// Collect notices from installed dependencies without downloading module graphs.
import { execFileSync } from "node:child_process"
import {
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  realpathSync,
  writeFileSync,
} from "node:fs"
import { createRequire } from "node:module"
import { join } from "node:path"

const destination = process.argv[2]
mkdirSync(destination, { recursive: true })
const licenseFile =
  /^(?:licen[sc]es?|copying|notice|ofl|patents|third[-_]party[-_]licen[sc]es?)(?:[.-]|$)/i
function collect(directory, label) {
  for (const file of readdirSync(directory, { withFileTypes: true })) {
    if (!file.isFile() || !licenseFile.test(file.name)) continue
    const name = label.replaceAll("/", "_") + "-" + file.name
    writeFileSync(
      join(destination, name),
      readFileSync(join(directory, file.name)),
    )
  }
}

const go = (...args) => execFileSync("go", args, { encoding: "utf8" }).trim()
collect(".", "OmniMail")
collect(go("env", "GOROOT"), "Go")
const modules = go(
  "list",
  "-deps",
  "-f",
  "{{with .Module}}{{if not .Main}}{{.Path}}|{{.Dir}}{{end}}{{end}}",
  ".",
)
for (const entry of new Set(modules.split("\n").filter(Boolean))) {
  const [name, directory] = entry.split("|")
  collect(directory, name)
  if (name === "github.com/herlanai/omnigo") {
    collect(join(directory, "omniui/baseui/fonts/inter"), "Inter")
    collect(join(directory, "omniui/icon/lucide"), "Lucide")
  }
  if (name === "golang.org/x/image") {
    writeFileSync(
      join(destination, "Go-fonts-LICENSE"),
      readFileSync(join(directory, "font/gofont/ttfs/README")),
    )
  }
}

// Walk production dependencies through pnpm symlinks. Some packages publish
// only an SPDX declaration in package.json, so also keep an index of these.
const visited = new Set()
const index = new Set()
function visit(directory) {
  if (visited.has(directory)) return
  visited.add(directory)
  const file = join(directory, "package.json")
  const pkg = JSON.parse(readFileSync(file, "utf8"))
  if (directory !== process.cwd()) {
    const label = `${pkg.name}@${pkg.version}`
    collect(directory, label)
    index.add(`${label}  ${pkg.license ?? ""}  ${pkg.homepage ?? ""}`.trim())
  }
  const resolver = createRequire(file)
  for (const name of Object.keys({
    ...pkg.dependencies,
    ...pkg.optionalDependencies,
  })) {
    const parent = resolver.resolve
      .paths(name)
      ?.find((path) => existsSync(join(path, name, "package.json")))
    if (parent) visit(realpathSync(join(parent, name)))
    else if (!pkg.optionalDependencies?.[name])
      throw new Error(`Missing dependency ${name} of ${pkg.name}`)
  }
}
visit(process.cwd())
writeFileSync(
  join(destination, "frontend.txt"),
  [...index].sort().join("\n") + "\n",
)

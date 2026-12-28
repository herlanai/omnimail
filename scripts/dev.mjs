import { spawn } from "node:child_process"
import { existsSync, mkdirSync } from "node:fs"

mkdirSync("build", { recursive: true })
// Use the exact host binary as the child process so a Ctrl-C also closes its listener.
const file = "build/omnimail-dev"
const build = spawn("go", ["build", "-o", file, "."], { stdio: "inherit" })
build.on("exit", (code) => {
  if (code !== 0 || !existsSync(file)) process.exit(1)
  const processes = [
    spawn(file, ["-web", "-dev"], { stdio: "inherit" }),
    spawn("vite", [], { stdio: "inherit" }),
  ]
  function stopAll() {
    for (const child of processes) if (child.exitCode === null && !child.killed) child.kill("SIGTERM")
  }
  process.on("SIGINT", stopAll)
  process.on("SIGTERM", stopAll)
  for (const child of processes)
    child.on("exit", (code) => {
      if (code) process.exitCode = code
      stopAll()
    })
})

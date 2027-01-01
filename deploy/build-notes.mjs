import { spawnSync } from "node:child_process"
import fs from "node:fs"
import path from "node:path"
for (const script of ["scripts/site.mjs", "scripts/check-site.mjs"]) {
  const args = script === "scripts/site.mjs"
    ? [script, "build"]
    : [script, process.env.QUARTZ_OUTPUT_PATH]
  const run = spawnSync(process.execPath, args, { stdio: "inherit" })
  if (run.status !== 0) process.exit(run.status || 1)
}
fs.writeFileSync(
  path.join(process.env.QUARTZ_OUTPUT_PATH, "release.json"),
  JSON.stringify({
    version: fs.readFileSync("VERSION", "utf8").trim(),
    notesCommit: process.env.QUARTZ_NOTES_COMMIT,
    quartzCommit: fs.readFileSync("/app/PROGRAM_COMMIT", "utf8").trim(),
    publishedAt: new Date().toISOString(),
  }) + "\n",
)

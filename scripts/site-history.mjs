import { spawnSync } from "node:child_process"

// One history traversal, newest first. NUL separators preserve spaces in filenames.
export function readModifiedTimes(vault) {
  const result = spawnSync("git", ["log", "--format=%x00%aI%x00", "--name-only", "-z", "--"], {
    cwd: vault,
    encoding: "utf8",
    windowsHide: true,
    maxBuffer: 64 * 1024 * 1024,
  })
  if (result.status !== 0) throw new Error("Cannot read note modification history")
  const times = new Map()
  let current
  for (let token of result.stdout.split("\0")) {
    token = token.replace(/^\n+/, "")
    if (!token) continue
    if (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:Z|[+-]\d{2}:\d{2})$/.test(token)) {
      current = new Date(token)
    } else if (current && !times.has(token)) times.set(token, current)
  }
  return times
}

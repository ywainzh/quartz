import test from "node:test"
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { execFileSync } from "node:child_process"
import { readModifiedTimes } from "./site-history.mjs"
test("batch history keeps latest per-file times and spaces", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "quartz-history-"))
  const git = (...args) =>
    execFileSync("git", args, {
      cwd: dir,
      env: {
        ...process.env,
        GIT_AUTHOR_DATE: "2026-12-01T12:00:00+00:00",
        GIT_COMMITTER_DATE: "2026-12-01T12:00:00+00:00",
      },
    })
  try {
    git("init")
    git("config", "user.name", "Test")
    git("config", "user.email", "test@example.com")
    fs.writeFileSync(path.join(dir, "a note.md"), "one")
    fs.writeFileSync(path.join(dir, "other.md"), "two")
    git("add", ".")
    git("commit", "-m", "first")
    const times = readModifiedTimes(dir)
    assert.equal(times.get("a note.md")?.toISOString(), "2026-12-01T12:00:00.000Z")
    assert.equal(times.get("other.md")?.toISOString(), "2026-12-01T12:00:00.000Z")
  } finally {
    fs.rmSync(dir, { recursive: true, force: true })
  }
})

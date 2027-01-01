import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { spawnSync } from "node:child_process"
const vault = fs.mkdtempSync(path.join(os.tmpdir(), "quartz-warm-vault-"))
const output = fs.mkdtempSync(path.join(os.tmpdir(), "quartz-warm-output-"))
try {
  fs.writeFileSync(path.join(vault, "index.md"), "---\ntitle: 个人知识库\n---\n\n# 个人知识库\n")
  fs.writeFileSync(path.join(vault, "warmup.md"), "# Warmup\n\nBuild environment verification.\n")
  const run = spawnSync(process.execPath, ["scripts/site.mjs", "build"], {
    stdio: "inherit",
    env: { ...process.env, CI: "", OBSIDIAN_VAULT_PATH: vault, QUARTZ_OUTPUT_PATH: output },
  })
  if (run.status !== 0) process.exitCode = run.status || 1
} finally {
  fs.rmSync(vault, { recursive: true, force: true })
  fs.rmSync(output, { recursive: true, force: true })
}

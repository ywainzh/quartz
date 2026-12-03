import fs from "node:fs/promises"
import path from "node:path"
import http from "node:http"
import os from "node:os"
import { createHash } from "node:crypto"
import { gzip } from "node:zlib"
import { promisify } from "node:util"
import { spawn, spawnSync } from "node:child_process"
import { fileURLToPath } from "node:url"
import { globby } from "globby"
import chokidar from "chokidar"
import serveHandler from "serve-handler"
import YAML from "yaml"

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..")
// Quartz's gitignore-aware scanner must not read from an ignored checkout directory.
const tempRoot = path.resolve(os.tmpdir())
const workspaceName = `quartz-private-${createHash("sha256").update(root).digest("hex").slice(0, 16)}`
const stage = path.join(tempRoot, workspaceName, "content")
const output = path.join(root, "public")
const mode = process.argv[2] ?? "build"
if (!["build", "preview"].includes(mode))
  throw new Error("Usage: node scripts/site.mjs [build|preview]")

async function findVault() {
  if (process.env.OBSIDIAN_VAULT_PATH) return path.resolve(process.env.OBSIDIAN_VAULT_PATH)
  if (process.env.APPDATA) {
    const config = JSON.parse(
      await fs.readFile(path.join(process.env.APPDATA, "obsidian", "obsidian.json"), "utf8"),
    )
    const vaults = Object.values(config.vaults ?? {})
    const vault = vaults.find((entry) => entry.open) ?? (vaults.length === 1 ? vaults[0] : null)
    if (vault) return path.resolve(vault.path)
  }
  throw new Error("Set OBSIDIAN_VAULT_PATH to the Obsidian vault directory")
}

const vault = await findVault()
if (!(await fs.stat(vault)).isDirectory()) throw new Error("Obsidian vault must be a directory")
if (vault === root || vault === stage || stage.startsWith(vault + path.sep)) {
  throw new Error("The vault must be separate from the Quartz checkout")
}
const config = YAML.parse(await fs.readFile(path.join(root, "quartz.config.yaml"), "utf8"))
const ignore = [...config.configuration.ignorePatterns, "**/.gitignore", "**/.DS_Store"]

async function prepare() {
  // Only this fixed, generated directory is removed; the source vault is never changed.
  if (
    path.resolve(stage) !== path.join(tempRoot, workspaceName, "content") ||
    !stage.startsWith(tempRoot + path.sep)
  ) {
    throw new Error("Invalid staging directory")
  }
  await fs.rm(stage, { recursive: true, force: true })
  await fs.mkdir(stage, { recursive: true })
  const files = await globby("**/*", {
    cwd: vault,
    dot: true,
    onlyFiles: true,
    followSymbolicLinks: false,
    gitignore: true,
    ignore,
  })
  for (const relative of files) {
    const source = path.join(vault, relative)
    const target = path.join(stage, relative)
    const stat = await fs.lstat(source)
    if (!stat.isFile()) continue
    await fs.mkdir(path.dirname(target), { recursive: true })
    await fs.copyFile(source, target)
    let modified = stat.mtime
    if (process.env.CI) {
      const history = spawnSync("git", ["log", "-1", "--format=%aI", "--", relative], {
        cwd: vault,
        encoding: "utf8",
        windowsHide: true,
      })
      const date = new Date(history.stdout.trim())
      if (history.status === 0 && !Number.isNaN(date.getTime())) modified = date
    }
    await fs.utimes(target, stat.atime, modified)
  }
  if (!files.includes("index.md")) {
    const notes = files.filter((file) => file.endsWith(".md"))
    const folders = [
      ...new Set(notes.filter((file) => file.includes("/")).map((file) => file.split("/")[0])),
    ].sort()
    const sections = folders
      .map((folder) => `- [${folder}](./${encodeURIComponent(folder)}/)`)
      .join("\n")
    await fs.writeFile(
      path.join(stage, "index.md"),
      `---\ntitle: 个人知识库\ndescription: 我的笔记、收藏与实践记录\n---\n\n在这里浏览我的笔记、收藏与实践记录。使用左侧目录或搜索查找内容，右侧关系图展示笔记之间的联系。\n\n## 目录导航\n\n${sections}\n\n## 阅读方式\n\n- **搜索**：输入关键词快速定位笔记。\n- **双链**：沿着文中的链接阅读相关内容。\n- **关系图**：查看当前笔记与其他笔记的联系。\n`,
      "utf8",
    )
  }
  console.log(
    `Prepared ${files.filter((file) => file.endsWith(".md")).length} notes in the private staging directory`,
  )
}

function build() {
  return new Promise((resolve, reject) => {
    const child = spawn(
      process.execPath,
      [
        path.join(root, "quartz", "bootstrap-cli.mjs"),
        "build",
        "-d",
        stage,
        "-o",
        output,
        "--concurrency",
        "2",
      ],
      { cwd: root, stdio: "inherit", windowsHide: true },
    )
    child.on("error", reject)
    child.on("exit", (code) =>
      code === 0 ? resolve() : reject(new Error(`Quartz build failed with exit code ${code}`)),
    )
  })
}

const gzipAsync = promisify(gzip)
const COMPRESSIBLE_EXTENSIONS = new Set([
  ".html",
  ".js",
  ".css",
  ".json",
  ".svg",
  ".xml",
  ".txt",
  ".ico",
  ".ttf",
  ".otf",
])

async function precompress() {
  const files = await globby("**/*", { cwd: output, onlyFiles: true })
  let count = 0
  let rawBytes = 0
  let gzBytes = 0
  await Promise.all(
    files.map(async (relative) => {
      if (relative.endsWith(".gz")) return
      if (!COMPRESSIBLE_EXTENSIONS.has(path.extname(relative).toLowerCase())) return
      const fullPath = path.join(output, relative)
      const content = await fs.readFile(fullPath)
      if (content.length < 1024) return
      const compressed = await gzipAsync(content, { level: 9 })
      if (compressed.length < content.length) {
        await fs.writeFile(`${fullPath}.gz`, compressed)
        count++
        rawBytes += content.length
        gzBytes += compressed.length
      }
    }),
  )
  const savedPct = rawBytes > 0 ? Math.round((1 - gzBytes / rawBytes) * 100) : 0
  console.log(
    `Pre-compressed ${count} assets (${Math.round(rawBytes / 1024)} KB -> ${Math.round(gzBytes / 1024)} KB, -${savedPct}%)`,
  )
}

await prepare()
await build()
if (mode === "build") {
  await precompress()
}
await fs.access(path.join(output, "index.html"))
const contentIndex = JSON.parse(
  await fs.readFile(path.join(output, "static", "contentIndex.json"), "utf8"),
)
if (!Object.keys(contentIndex).length) throw new Error("Refusing to publish an empty content index")
console.log(`Verified homepage and ${Object.keys(contentIndex).length} searchable pages`)
if (mode === "preview") {
  const port = Number(process.env.PORT ?? 8080)
  const server = http.createServer((request, response) => {
    response.setHeader("Cache-Control", "no-store")
    serveHandler(request, response, {
      public: output,
      cleanUrls: true,
      directoryListing: false,
    }).catch(() => {
      if (!response.headersSent) response.writeHead(500)
      response.end("Preview request failed")
    })
  })
  server.listen(port, "127.0.0.1", () =>
    console.log(`Private local preview: http://localhost:${port} (refresh after saving notes)`),
  )
  let timer
  let building = false
  let pending = false
  async function rebuild() {
    if (building) {
      pending = true
      return
    }
    building = true
    try {
      await prepare()
      await build()
    } catch (error) {
      console.error(error.message)
    } finally {
      building = false
      if (pending) {
        pending = false
        await rebuild()
      }
    }
  }
  const watcher = chokidar.watch(vault, {
    ignoreInitial: true,
    ignored: (candidate) =>
      /(?:^|[\\/])(?:\.git|\.obsidian|\.github|private|templates)(?:[\\/]|$)/.test(candidate),
    awaitWriteFinish: { stabilityThreshold: 500, pollInterval: 100 },
  })
  watcher.on("all", () => {
    clearTimeout(timer)
    timer = setTimeout(rebuild, 750)
  })
  const stop = async () => {
    clearTimeout(timer)
    await watcher.close()
    server.close()
    process.exit(0)
  }
  process.on("SIGINT", stop)
  process.on("SIGTERM", stop)
}

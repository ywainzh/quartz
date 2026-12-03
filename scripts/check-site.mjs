import fs from "node:fs/promises"
import path from "node:path"
import { globby } from "globby"

const output = path.resolve(process.argv[2] ?? "public")
await fs.access(path.join(output, "index.html"))
const index = JSON.parse(await fs.readFile(path.join(output, "static/contentIndex.json"), "utf8"))
if (Object.keys(index).length < 2) throw new Error("The site must contain notes and a homepage")
const files = await globby("**/*", { cwd: output, dot: true, onlyFiles: true })
const forbidden =
  /(?:^|\/)(?:\.git|\.obsidian|\.github|AGENTS\.md|agent\.md|\.env[^/]*)(?:\/|$)|\.(?:pem|key)$/
if (files.some((file) => forbidden.test(file)))
  throw new Error("Private metadata found in site output")
if (files.includes("sitemap.xml") || files.includes("index.xml"))
  throw new Error("Public discovery feeds must be disabled")
const homepage = await fs.readFile(path.join(output, "index.html"), "utf8")
if (!homepage.includes("个人知识库") || !homepage.includes("退出登录"))
  throw new Error("Homepage or logout navigation is missing")
if (
  /https?:\/\/(?:fonts\.googleapis\.com|fonts\.gstatic\.com|plausible\.io|cdn\.jsdelivr\.net)/.test(
    homepage,
  )
) {
  throw new Error("Private site must not load remote fonts, CDN assets or analytics")
}
if (
  homepage.includes("https://cdn.jsdelivr.net/npm/d3") ||
  homepage.includes("https://cdn.jsdelivr.net/npm/pixi.js")
) {
  throw new Error("Graph dependencies must be served from this site")
}
for (const library of ["d3.min.js", "pixi.min.js"]) {
  await fs.access(path.join(output, "static/plugins/site-vendor", library))
}
for (const gzFile of ["index.html.gz", "static/contentIndex.json.gz"]) {
  await fs.access(path.join(output, gzFile))
}
for (const file of files.filter(
  (entry) =>
    entry.endsWith(".js") &&
    (entry.startsWith("static/resource-") || /^postscript-[0-9a-f]{8}\.js$/.test(entry)),
)) {
  const script = await fs.readFile(path.join(output, file), "utf8")
  if (/https:\/\/cdn\.jsdelivr\.net\/npm\/(?:d3|pixi\.js)@/.test(script)) {
    throw new Error("Graph lazy loader still points at an external CDN")
  }
  if (script.includes("checkVisibility")) {
    throw new Error("Mobile explorer script still depends on Element.prototype.checkVisibility")
  }
}
console.log(
  `Site checks passed: ${Object.keys(index).length} searchable pages; no private metadata or public feeds`,
)

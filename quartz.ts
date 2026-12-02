import { loadQuartzConfig, loadQuartzLayout } from "./quartz/plugins/loader/config-loader"
import { ImagePreview } from "./plugins/image-preview"
import path from "node:path"
import { componentRegistry } from "./quartz/components/registry"
import { normalizeResource } from "./quartz/util/resources"

const config = await loadQuartzConfig()
config.plugins.transformers.push(ImagePreview())
// Serve pinned npm copies of optional libraries from this site.
const localLibraries = new Map([
  ["https://cdn.jsdelivr.net/npm/d3@7.9.2/dist/d3.min.js", ["d3/dist/d3.min.js", "d3.min.js"]],
  [
    "https://cdn.jsdelivr.net/npm/pixi.js@8.23.0/dist/pixi.min.js",
    ["pixi.js/dist/pixi.min.js", "pixi.min.js"],
  ],
  [
    "https://cdn.jsdelivr.net/npm/katex@0.16.11/dist/contrib/copy-tex.min.js",
    ["katex/dist/contrib/copy-tex.min.js", "copy-tex.min.js"],
  ],
])
for (const plugin of [...config.plugins.transformers, ...config.plugins.emitters]) {
  const original = plugin.externalResources
  if (!original) continue
  plugin.externalResources = (ctx) => {
    const resources = original.call(plugin, ctx)
    if (!resources) return resources
    const assets = [...(resources.assets ?? [])]
    const js = resources.js?.map((resource) => {
      if (resource.contentType !== "external") return resource
      const library = localLibraries.get(resource.src)
      if (!library) return resource
      const [source, filename] = library
      assets.push({ from: path.resolve("node_modules", source), to: `site-vendor/${filename}` })
      return { ...resource, src: `/static/plugins/site-vendor/${filename}`, spaPreserve: true }
    })
    return { ...resources, js, assets }
  }
}
export default config
export const layout = await loadQuartzLayout()
for (const component of componentRegistry.getAllComponents()) {
  component.afterDOMLoaded = normalizeResource(component.afterDOMLoaded).map((script) => {
    for (const [url, [, filename]] of localLibraries) {
      script = script.replaceAll(url, `/static/plugins/site-vendor/${filename}`)
    }
    return script
  })
}

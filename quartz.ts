import { loadQuartzConfig, loadQuartzLayout } from "./quartz/plugins/loader/config-loader"
import { ImagePreview } from "./plugins/image-preview"
import path from "node:path"
import { h } from "preact"
import { componentRegistry } from "./quartz/components/registry"
import type { QuartzComponent } from "./quartz/components/types"
import { normalizeResource } from "./quartz/util/resources"

const config = await loadQuartzConfig()
config.configuration.bundleResources = true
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

function patchMobileExplorerScript(script: string): string {
  // Upstream @quartz-community/explorer relies on Element.prototype.checkVisibility()
  // (missing in iOS Safari < 17.4 and many mobile WebViews) and removes `hide-until-loaded`
  // before adding `collapsed`, causing the full-screen mobile directory drawer to snap back
  // over every article right after SPA navigation.
  const target =
    'l&&(l.classList.remove("hide-until-loaded"),l.checkVisibility&&l.checkVisibility()&&(o.classList.add("collapsed"),iu(o,!1),document.documentElement.classList.remove("mobile-no-scroll")))'
  if (!script.includes(target)) {
    throw new Error("Expected mobile explorer visibility check was not found in Explorer script")
  }
  const replacement =
    'l&&((window.matchMedia("(max-width: 800px)").matches||(l.classList.remove("hide-until-loaded"),getComputedStyle(l).display!=="none"))&&(o.classList.add("collapsed"),iu(o,!1),document.documentElement.classList.remove("mobile-no-scroll")),l.classList.remove("hide-until-loaded"))'
  const patched = script.replace(target, replacement)
  return `${patched}
;(function () {
  function collapseMobileExplorers() {
    if (!window.matchMedia("(max-width: 800px)").matches) return
    for (const explorer of document.getElementsByClassName("explorer")) {
      explorer.classList.add("collapsed")
      for (const toggle of explorer.querySelectorAll(".explorer-toggle")) {
        toggle.setAttribute("aria-expanded", "false")
      }
    }
    document.documentElement.classList.remove("mobile-no-scroll")
  }
  document.addEventListener("prenav", collapseMobileExplorers)
  document.addEventListener("nav", collapseMobileExplorers)
  document.addEventListener("click", function (ev) {
    if (ev.defaultPrevented || ev.ctrlKey || ev.metaKey || ev.shiftKey) return
    if (ev.target instanceof Element && ev.target.closest(".explorer-content a[href]")) {
      collapseMobileExplorers()
    }
  })
})()
`
}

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
const PrivateFooter: QuartzComponent = ({ displayClass }) =>
  h("footer", { class: displayClass ?? "" }, [
    h("ul", null, [
      h("li", null, [h("a", { href: "https://auth.obsidian.0222999.xyz/logout" }, "退出登录")]),
    ]),
  ])
PrivateFooter.displayName = "Footer"
PrivateFooter.css = `
footer {
  text-align: left;
  margin-bottom: 4rem;
  opacity: 0.85;
}
footer ul {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: row;
  gap: 1rem;
}
`

export default config
export const layout = await loadQuartzLayout({
  defaults: {
    footer: [PrivateFooter],
  },
})
for (const component of componentRegistry.getAllComponents()) {
  component.afterDOMLoaded = normalizeResource(component.afterDOMLoaded).map((script) => {
    for (const [url, [, filename]] of localLibraries) {
      script = script.replaceAll(url, `/static/plugins/site-vendor/${filename}`)
    }
    if (script.includes(".mobile-explorer") && script.includes("checkVisibility")) {
      return patchMobileExplorerScript(script)
    }
    return script
  })
}

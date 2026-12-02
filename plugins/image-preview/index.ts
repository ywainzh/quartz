import fs from "node:fs"
import path from "node:path"
import type { QuartzTransformerPlugin } from "../../quartz/plugins/types"
import { visit } from "unist-util-visit"
import type { Element, Root } from "hast"

export const ImagePreview: QuartzTransformerPlugin = () => ({
  name: "ImagePreview",
  htmlPlugins() {
    return [
      () => (tree: Root) => {
        visit(tree, "element", (node: Element) => {
          if (node.tagName !== "img") return
          node.properties.loading = "lazy"
          node.properties.decoding = "async"
          const source = String(node.properties.src ?? "")
          const dimensions = source.match(/_(\d+)x(\d+)(?=\.[^.]+$)/)
          if (dimensions && !node.properties.width && !node.properties.height) {
            node.properties.width = Number(dimensions[1])
            node.properties.height = Number(dimensions[2])
          }
        })
      },
    ]
  },
  externalResources() {
    const directory = path.resolve("plugins/image-preview")
    return {
      assets: [
        { from: path.resolve("node_modules/d3/dist/d3.min.js"), to: "site-vendor/d3.min.js" },
        {
          from: path.resolve("node_modules/pixi.js/dist/pixi.min.js"),
          to: "site-vendor/pixi.min.js",
        },
      ],
      css: [
        { inline: true, content: fs.readFileSync(path.join(directory, "browser.css"), "utf8") },
      ],
      js: [
        {
          contentType: "inline",
          loadTime: "afterDOMReady",
          spaPreserve: true,
          script: fs.readFileSync(path.join(directory, "browser.js"), "utf8"),
        },
      ],
    }
  },
})

import test from "node:test"
import assert from "node:assert/strict"
import { processGoogleFonts } from "./fonts"

test("self-hosted Chinese font subsets keep their distinct numbered filenames", () => {
  const stylesheet = [
    "src: url(https://fonts.gstatic.com/s/notosanssc/v39/subset.4.woff2) format('woff2');",
    "src: url(https://fonts.gstatic.com/s/notosanssc/v39/subset.5.woff2) format('woff2');",
  ].join("\n")

  const { processedStylesheet, fontFiles } = processGoogleFonts(stylesheet)

  assert.deepEqual(
    fontFiles.map(({ filename }) => filename),
    ["subset.4", "subset.5"],
  )
  assert.match(processedStylesheet, /url\(subset\.4\.woff2\)/)
  assert.match(processedStylesheet, /url\(subset\.5\.woff2\)/)
  assert.doesNotMatch(processedStylesheet, /https?:\/\//)
})

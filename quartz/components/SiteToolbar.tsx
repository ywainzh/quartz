import { concatenateResources } from "../util/resources"
import type { QuartzComponent, QuartzComponentProps } from "./types"
import Share from "./Share"
// @ts-ignore
import sidebarControls from "./scripts/sidebarControls.inline"
// @ts-ignore
import mobileSearch from "./scripts/mobileSearch.inline"
// @ts-ignore
import mobileToc from "./scripts/mobileToc.inline"

export default function SiteToolbar(components: QuartzComponent[]): QuartzComponent {
  const [Title, ...actions] = components
  const Toolbar: QuartzComponent = (props: QuartzComponentProps) => (
    <div class="site-toolbar">
      <div class="site-brand">{Title && <Title {...props} />}</div>
      <nav class="site-actions" aria-label="页面功能">
        <button type="button" class="site-search" aria-label="搜索" aria-expanded="false">
          <svg
            viewBox="0 0 24 24"
            width="20"
            height="20"
            fill="none"
            stroke="currentColor"
            stroke-width="1.7"
            stroke-linecap="round"
            aria-hidden="true"
          >
            <circle cx="10.5" cy="10.5" r="6.5" />
            <path d="m16 16 4 4" />
          </svg>
        </button>
        {actions.map((Action) => (
          <Action {...props} />
        ))}
        <Share {...props} />
        <a class="site-logout" href="/login" aria-label="退出登录">
          <svg
            viewBox="0 0 24 24"
            width="20"
            height="20"
            fill="none"
            stroke="currentColor"
            stroke-width="1.7"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M9 5H5a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h4M14 8l4 4-4 4M8 12h13" />
          </svg>
        </a>
      </nav>
    </div>
  )
  Toolbar.displayName = "SiteToolbar"
  Toolbar.css = concatenateResources(...components.map((component) => component.css), Share.css)
  Toolbar.beforeDOMLoaded = concatenateResources(
    ...components.map((component) => component.beforeDOMLoaded),
  )
  Toolbar.afterDOMLoaded = concatenateResources(
    ...components.map((component) => component.afterDOMLoaded),
    sidebarControls,
    mobileSearch,
    mobileToc,
    Share.afterDOMLoaded,
    `;(() => {
      if (window.quartzToolbarInstalled) return
      window.quartzToolbarInstalled = true
      function updateControls() {
        const root = document.documentElement
        const dark = root.getAttribute("saved-theme") === "dark"
        const reading = root.getAttribute("reader-mode") === "on"
        const theme = document.querySelector(".site-toolbar .darkmode")
        const reader = document.querySelector(".site-toolbar .readermode")
        if (theme) {
          const label = dark ? "切换到浅色模式" : "切换到暗黑模式"
          theme.setAttribute("aria-label", label)
          theme.removeAttribute("title")
          theme.setAttribute("aria-pressed", String(dark))
        }
        if (reader) {
          const label = reading ? "退出阅读模式" : "进入阅读模式"
          reader.setAttribute("aria-label", label)
          reader.removeAttribute("title")
          reader.setAttribute("aria-pressed", String(reading))
        }
      }
      for (const event of ["nav", "render", "themechange", "readermodechange"]) {
        document.addEventListener(event, updateControls)
      }
      updateControls()
    })()`,
  )
  return Toolbar
}

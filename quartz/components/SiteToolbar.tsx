import { concatenateResources } from "../util/resources"
import type { QuartzComponent, QuartzComponentProps } from "./types"

export default function SiteToolbar(components: QuartzComponent[]): QuartzComponent {
  const [Title, ...actions] = components
  const Toolbar: QuartzComponent = (props: QuartzComponentProps) => (
    <div class="site-toolbar">
      <div class="site-brand">{Title && <Title {...props} />}</div>
      <nav class="site-actions" aria-label="页面功能">
        {actions.map((Action) => (
          <Action {...props} />
        ))}
        <a
          class="site-logout"
          href="https://auth.obsidian.0222999.xyz/logout"
          title="退出登录"
          aria-label="退出登录"
        >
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
          <span>退出登录</span>
        </a>
      </nav>
    </div>
  )
  Toolbar.displayName = "SiteToolbar"
  Toolbar.css = concatenateResources(...components.map((component) => component.css))
  Toolbar.beforeDOMLoaded = concatenateResources(
    ...components.map((component) => component.beforeDOMLoaded),
  )
  Toolbar.afterDOMLoaded = concatenateResources(
    ...components.map((component) => component.afterDOMLoaded),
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
          theme.setAttribute("title", label)
          theme.setAttribute("aria-pressed", String(dark))
        }
        if (reader) {
          const label = reading ? "退出阅读模式" : "进入阅读模式"
          reader.setAttribute("aria-label", label)
          reader.setAttribute("title", label)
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

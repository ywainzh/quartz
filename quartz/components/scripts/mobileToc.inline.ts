let cleanupMobileToc: (() => void) | undefined

function setupMobileToc() {
  cleanupMobileToc?.()
  const sidebar = document.querySelector<HTMLElement>(".sidebar.left")
  const source = document.querySelector<HTMLUListElement>(".sidebar.right .toc-content")
  if (!sidebar || !source?.querySelector("a")) return

  const root = document.documentElement
  const mobile = window.matchMedia("(max-width: 800px)")
  const toggle = document.createElement("button")
  toggle.type = "button"
  toggle.className = "mobile-toc-toggle"
  toggle.title = "本文目录"
  toggle.setAttribute("aria-label", "展开本文目录")
  toggle.setAttribute("aria-expanded", "false")
  toggle.setAttribute("aria-haspopup", "dialog")
  toggle.setAttribute("aria-controls", "mobile-toc-dialog")
  toggle.innerHTML = `<svg class="mobile-toc-list-icon" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" aria-hidden="true"><path d="M9 5h12M9 12h12M9 19h12M3 5h.01M3 12h.01M3 19h.01" /></svg><svg class="mobile-toc-dots-icon" viewBox="0 0 24 24" width="18" height="18" fill="currentColor" aria-hidden="true"><circle cx="12" cy="5" r="1.7"/><circle cx="12" cy="12" r="1.7"/><circle cx="12" cy="19" r="1.7"/></svg>`

  const dialog = document.createElement("dialog")
  dialog.id = "mobile-toc-dialog"
  dialog.className = "mobile-toc-drawer"
  dialog.setAttribute("aria-labelledby", "mobile-toc-title")
  dialog.innerHTML = `<div class="mobile-toc-heading"><h2 id="mobile-toc-title">本文目录</h2><button type="button" class="mobile-toc-close" aria-label="关闭本文目录" autofocus><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18" /></svg></button></div>`
  const navigation = document.createElement("nav")
  navigation.setAttribute("aria-label", "本文目录")
  const list = source.cloneNode(true) as HTMLUListElement
  list.removeAttribute("id")
  list.className = "mobile-toc-list"
  list.querySelector(".overflow-end")?.remove()
  for (const link of list.querySelectorAll("a")) {
    link.title = link.textContent?.trim() ?? ""
  }
  navigation.append(list)
  dialog.append(navigation)
  sidebar.append(toggle)
  document.body.append(dialog)
  let jumpFrame: number | undefined
  let stopTrackingHeading: (() => void) | undefined

  const jumpToHeading = (link: HTMLAnchorElement) => {
    stopTrackingHeading?.()
    const heading = document.getElementById(decodeURIComponent(new URL(link.href).hash.slice(1)))
    const article = heading?.closest("article")
    link.click()
    if (!heading || !article) return

    // Lazy images above the target can move it after the router's first jump.
    // Briefly retain the anchor through layout changes, yielding to user input.
    const align = () => heading.scrollIntoView({ behavior: "instant", block: "start" })
    const observer = new ResizeObserver(align)
    const stop = () => {
      observer.disconnect()
      clearTimeout(timeout)
      window.removeEventListener("wheel", stop)
      window.removeEventListener("touchstart", stop)
      window.removeEventListener("pointerdown", stop)
      window.removeEventListener("keydown", stop)
      stopTrackingHeading = undefined
    }
    const timeout = window.setTimeout(stop, 2000)
    stopTrackingHeading = stop
    for (const event of ["wheel", "touchstart", "pointerdown", "keydown"]) {
      window.addEventListener(event, stop, { passive: true })
    }
    observer.observe(article)
    align()
  }

  const close = () => {
    root.classList.remove("mobile-toc-open")
    toggle.setAttribute("aria-expanded", "false")
    if (dialog.open) dialog.close()
  }
  const open = () => {
    if (!mobile.matches || dialog.open) return
    root.classList.add("mobile-toc-open")
    toggle.setAttribute("aria-expanded", "true")
    dialog.showModal()
  }
  const click = (event: MouseEvent) => {
    const target = event.target
    if (!(target instanceof Element)) return
    const link = target.closest<HTMLAnchorElement>("a")
    if (link && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
      event.preventDefault()
      event.stopPropagation()
      const original = Array.from(source.querySelectorAll("a")).find(
        (entry) => entry.getAttribute("href") === link.getAttribute("href"),
      )
      close()
      // Finish modal focus restoration and scroll unlocking before the SPA router
      // jumps. Reuse the original link so Back/history retain their normal behavior.
      jumpFrame = requestAnimationFrame(() => {
        jumpFrame = undefined
        if (original) jumpToHeading(original)
      })
      return
    }
    if (target.closest(".mobile-toc-close")) close()
    if (target === dialog) {
      const rect = dialog.getBoundingClientRect()
      if (
        event.clientX < rect.left ||
        event.clientX > rect.right ||
        event.clientY < rect.top ||
        event.clientY > rect.bottom
      )
        close()
    }
  }
  const cancel = (event: Event) => {
    event.preventDefault()
    close()
  }
  const resize = () => {
    if (!mobile.matches) close()
  }
  toggle.addEventListener("click", open)
  dialog.addEventListener("click", click)
  dialog.addEventListener("cancel", cancel)
  mobile.addEventListener("change", resize)
  cleanupMobileToc = () => {
    if (jumpFrame !== undefined) cancelAnimationFrame(jumpFrame)
    stopTrackingHeading?.()
    close()
    toggle.removeEventListener("click", open)
    dialog.removeEventListener("click", click)
    dialog.removeEventListener("cancel", cancel)
    mobile.removeEventListener("change", resize)
    toggle.remove()
    dialog.remove()
    cleanupMobileToc = undefined
  }
  window.addCleanup(cleanupMobileToc)
}

document.addEventListener("nav", setupMobileToc)
document.addEventListener("render", setupMobileToc)

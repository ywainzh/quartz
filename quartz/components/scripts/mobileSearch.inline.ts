function setupMobileSearch() {
  const root = document.documentElement
  const toolbarButton = document.querySelector<HTMLButtonElement>(".site-toolbar .site-search")
  const searchButton = document.querySelector<HTMLButtonElement>(".sidebar.left .search-button")
  const searchDialog = document.querySelector<HTMLElement>(".sidebar.left .search-container")
  if (!toolbarButton || !searchButton || !searchDialog) {
    root.classList.remove("mobile-search-compact")
    return
  }

  const mobile = window.matchMedia("(max-width: 800px)")
  let frame: number | undefined
  let openedFromToolbar = false
  if (!searchDialog.id) searchDialog.id = "site-search-dialog"
  toolbarButton.setAttribute("aria-controls", searchDialog.id)

  const update = () => {
    frame = undefined
    // A small hysteresis band prevents touch scrolling near the boundary from
    // repeatedly resizing the search row and the two drawer handles.
    const threshold = root.classList.contains("mobile-search-compact") ? 48 : 96
    root.classList.toggle(
      "mobile-search-compact",
      mobile.matches && (window.scrollY > threshold || root.getAttribute("reader-mode") === "on"),
    )
  }
  const scheduleUpdate = () => {
    if (frame === undefined) frame = requestAnimationFrame(update)
  }
  const open = () => {
    openedFromToolbar = true
    // Use the existing search instance and its index, focus and keyboard handling.
    searchButton.click()
  }
  const syncDialog = () => {
    const expanded = searchDialog.classList.contains("active")
    toolbarButton.setAttribute("aria-expanded", String(expanded))
    if (!expanded && openedFromToolbar) {
      openedFromToolbar = false
      if (toolbarButton.isConnected) {
        const target = root.classList.contains("mobile-search-compact")
          ? toolbarButton
          : searchButton
        target.focus({ preventScroll: true })
      }
    }
  }
  const observer = new MutationObserver(syncDialog)
  observer.observe(searchDialog, { attributes: true, attributeFilter: ["class"] })
  toolbarButton.addEventListener("click", open)
  window.addEventListener("scroll", scheduleUpdate, { passive: true })
  mobile.addEventListener("change", update)
  document.addEventListener("readermodechange", update)
  update()
  syncDialog()

  window.addCleanup(() => {
    if (frame !== undefined) cancelAnimationFrame(frame)
    observer.disconnect()
    toolbarButton.removeEventListener("click", open)
    window.removeEventListener("scroll", scheduleUpdate)
    mobile.removeEventListener("change", update)
    document.removeEventListener("readermodechange", update)
  })
}

document.addEventListener("nav", setupMobileSearch)
document.addEventListener("render", setupMobileSearch)

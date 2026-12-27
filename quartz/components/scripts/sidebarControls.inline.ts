// Keep the plugin's header/list adjacency intact: the bulk action is a sibling,
// positioned beside the title. Folder clicks use the plugin's saved-state logic.
function createBulkButton(scope: string, controls: string): HTMLButtonElement {
  const button = document.createElement("button")
  button.type = "button"
  button.className = "sidebar-bulk-toggle"
  button.dataset.scope = scope
  if (controls) button.setAttribute("aria-controls", controls)
  button.innerHTML = `<svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M9 5h8M9 10h8M9 15h8" />
    <path class="bulk-collapse-icon" d="m2 3 2 2 2-2M4 1v4m-2 12 2-2 2 2m-2 2v-4" />
    <path class="bulk-expand-icon" d="m2 5 2-2 2 2M4 3v4m-2 8 2 2 2-2m-2-2v4" />
  </svg>`
  return button
}

function updateBulkButton(button: HTMLButtonElement, expanded: boolean) {
  const label = expanded ? "全部折叠" : "全部展开"
  button.title = label
  button.setAttribute("aria-label", `${label}${button.dataset.scope}`)
  button.setAttribute("aria-expanded", String(expanded))
  button.dataset.action = expanded ? "collapse" : "expand"
}

function addFullTitles(container: HTMLElement) {
  for (const link of container.querySelectorAll<HTMLElement>("a, button.folder-button")) {
    const title = link.textContent?.trim() ?? ""
    if (link.title !== title) link.title = title
  }
}

function setupSidebarControls() {
  const cleanups: (() => void)[] = []
  for (const explorer of document.querySelectorAll<HTMLElement>(".sidebar .explorer")) {
    if (explorer.querySelector(".sidebar-bulk-toggle")) continue
    const header = explorer.querySelector<HTMLButtonElement>(".desktop-explorer")
    const content = explorer.querySelector<HTMLElement>(".explorer-content")
    if (!header || !content) continue

    const button = createBulkButton("探索", content.id)
    explorer.append(button)
    const isExpanded = () =>
      !explorer.classList.contains("collapsed") && !!content.querySelector(".folder-outer.open")
    const update = () => {
      addFullTitles(content)
      button.disabled = !content.querySelector(".folder-outer")
      updateBulkButton(button, isExpanded())
    }
    const toggle = () => {
      const expand = !isExpanded()
      if (expand && explorer.classList.contains("collapsed")) header.click()
      for (const folder of content.querySelectorAll<HTMLElement>(".folder-outer")) {
        if (folder.classList.contains("open") !== expand) {
          folder.previousElementSibling?.querySelector<HTMLElement>(".folder-icon")?.click()
        }
      }
      update()
    }
    button.addEventListener("click", toggle)
    // Explorer builds its tree asynchronously and replaces it on SPA navigation.
    const observer = new MutationObserver(update)
    observer.observe(explorer, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ["class"],
    })
    update()
    cleanups.push(() => {
      observer.disconnect()
      button.removeEventListener("click", toggle)
      button.remove()
    })
  }

  for (const toc of document.querySelectorAll<HTMLElement>(".sidebar .toc")) {
    if (toc.querySelector(".sidebar-bulk-toggle")) continue
    const header = toc.querySelector<HTMLButtonElement>(".toc-header")
    const content = toc.querySelector<HTMLElement>(".toc-content")
    if (!header || !content) continue

    addFullTitles(content)
    const nested = content.querySelector("li:not(.depth-0):not(.overflow-end)") !== null
    const button = createBulkButton("目录", content.id)
    toc.append(button)
    const isExpanded = () =>
      !header.classList.contains("collapsed") && !toc.classList.contains("toc-levels-collapsed")
    const update = () => updateBulkButton(button, isExpanded())
    const toggle = () => {
      const expand = !isExpanded()
      if (nested) {
        if (header.classList.contains("collapsed")) header.click()
        toc.classList.toggle("toc-levels-collapsed", !expand)
      } else {
        // A flat outline has no child levels, so fold the whole list instead.
        header.click()
      }
      update()
    }
    button.addEventListener("click", toggle)
    const observer = new MutationObserver(update)
    observer.observe(toc, { attributes: true, attributeFilter: ["class"] })
    observer.observe(header, { attributes: true, attributeFilter: ["class"] })
    update()
    cleanups.push(() => {
      observer.disconnect()
      button.removeEventListener("click", toggle)
      button.remove()
    })
  }
  window.addCleanup(() => cleanups.forEach((cleanup) => cleanup()))
}

document.addEventListener("nav", setupSidebarControls)
document.addEventListener("render", setupSidebarControls)

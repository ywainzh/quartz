interface ShareState {
  enabled: boolean
  expired?: boolean
  days?: number
  expiresAt?: number
  url?: string
}

let dialog: HTMLDialogElement | null = null
let slug = ""
let state: ShareState = { enabled: false }
let busy = false
let generation = 0
let confirmation = ""

function message(text: string) {
  const el = dialog?.querySelector(".share-message")
  if (el) el.textContent = text
}
function render() {
  if (!dialog) return
  const active = state.enabled && !state.expired
  dialog.querySelector<HTMLElement>(".share-active")!.hidden = !active
  const enable = dialog.querySelector<HTMLButtonElement>(".share-enable")!
  enable.hidden = active
  enable.textContent = state.expired ? "重新开启分享" : "开启分享"
  dialog.querySelector<HTMLElement>(".share-footer")!.hidden = !state.enabled
  dialog.querySelector<HTMLElement>(".share-expiry-date")!.hidden = !active || !state.expiresAt
  dialog.querySelector<HTMLInputElement>(".share-url")!.value = state.url ?? ""
  if (!busy) dialog.querySelector<HTMLSelectElement>("select")!.value = String(state.days ?? 7)
  dialog.querySelector<HTMLElement>(".share-expiry-date")!.textContent = state.expiresAt
    ? new Date(state.expiresAt * 1000).toLocaleString("zh-CN", {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
      }) + " 到期"
    : "永久有效"
  dialog
    .querySelectorAll<HTMLButtonElement | HTMLSelectElement>(
      "button:not([data-share-action=close]),select",
    )
    .forEach((el) => {
      el.disabled = busy
    })
}
async function request(method: string, body?: object, silent = false) {
  const current = generation
  let succeeded = false
  busy = true
  render()
  message(silent ? "" : "处理中…")
  try {
    const response = await fetch(
      method === "GET" ? "/api/shares?slug=" + encodeURIComponent(slug) : "/api/shares",
      {
        method,
        headers: method === "GET" ? {} : { "Content-Type": "application/json" },
        body: body ? JSON.stringify(body) : undefined,
      },
    )
    const result = await response.json()
    if (!response.ok) throw new Error(result.error || "分享暂不可用")
    if (current === generation) {
      state = result
      succeeded = true
      message(state.expired ? "分享已过期" : "")
    }
  } catch (error) {
    if (current === generation) message(error instanceof Error ? error.message : "连接失败，请重试")
  } finally {
    if (current === generation) {
      busy = false
      render()
    }
  }
  return succeeded
}
function cancelConfirm() {
  confirmation = ""
  if (dialog) dialog.querySelector<HTMLElement>(".share-confirm")!.hidden = true
}
document.addEventListener("click", async (event) => {
  const target = event.target instanceof Element ? event.target : null
  const trigger = target?.closest<HTMLButtonElement>(".site-share")
  if (trigger) {
    generation++
    busy = false
    state = { enabled: false }
    slug = trigger.dataset.shareSlug ?? ""
    dialog = document.querySelector<HTMLDialogElement>(".share-dialog")
    if (!dialog) return
    cancelConfirm()
    render()
    dialog.showModal()
    await request("GET")
    return
  }
  if (target?.closest(".site-logout")) {
    event.preventDefault()
    try {
      const r = await fetch("/api/auth/logout", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
      })
      if (!r.ok) throw new Error()
      location.assign("/login")
    } catch {
      const button = target.closest<HTMLElement>(".site-logout")
      button?.setAttribute("aria-label", "退出失败，请重试")
    }
    return
  }
  if (!dialog?.open) return
  if (target === dialog) {
    const rect = dialog.getBoundingClientRect()
    const click = event as MouseEvent
    if (
      click.clientX < rect.left ||
      click.clientX > rect.right ||
      click.clientY < rect.top ||
      click.clientY > rect.bottom
    )
      dialog.close()
    return
  }
  const action = target?.closest<HTMLButtonElement>("[data-share-action]")?.dataset.shareAction
  if (action === "close") {
    dialog.close()
    return
  }
  if (!action || busy) return
  if (action === "cancel") {
    cancelConfirm()
    return
  }
  if (action === "copy") {
    try {
      await navigator.clipboard.writeText(state.url!)
      message("")
      const button = dialog.querySelector<HTMLButtonElement>("[data-share-action=copy]")!
      button.textContent = "已复制"
      setTimeout(() => {
        if (button.isConnected) button.textContent = "复制链接"
      }, 1600)
    } catch {
      dialog.querySelector<HTMLInputElement>(".share-url")?.select()
      message("请复制选中的链接")
    }
  }
  if (action === "enable")
    await request("POST", {
      slug,
      days: Number(dialog.querySelector<HTMLSelectElement>("select")!.value),
    })
  if (action === "delete") {
    cancelConfirm()
    await request("DELETE", { slug }, true)
  }
  if (action === "reset") {
    confirmation = action
    const row = dialog.querySelector<HTMLElement>(".share-confirm")!
    row.hidden = false
    row.querySelector("span")!.textContent = "重置后，旧链接立即失效"
    row.querySelector<HTMLButtonElement>("[data-share-action=confirm]")!.focus()
  }
  if (action === "confirm") {
    if (confirmation !== "reset") return
    cancelConfirm()
    const succeeded = await request("POST", {
      slug,
      days: state.days ?? 7,
      reset: true,
    })
    if (succeeded && state.enabled) message("链接已重置")
  }
})
document.addEventListener("change", async (event) => {
  if (
    !dialog?.open ||
    busy ||
    !(event.target instanceof HTMLSelectElement) ||
    event.target.name !== "share-days"
  )
    return
  if (state.enabled && !state.expired)
    await request("POST", { slug, days: Number(event.target.value) }, true)
})
document.addEventListener("nav", () => {
  generation++
  dialog?.close()
  dialog = null
  busy = false
})

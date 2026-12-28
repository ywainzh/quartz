;(() => {
  const root = document.documentElement
  let theme =
    localStorage.getItem("theme") ||
    (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light")
  root.dataset.theme = theme
  document.querySelector(".theme-toggle")?.addEventListener("click", () => {
    theme = theme === "dark" ? "light" : "dark"
    root.dataset.theme = theme
    localStorage.setItem("theme", theme)
  })
  const form = document.querySelector("#login-form")
  if (!form) return
  form.addEventListener("submit", async (event) => {
    event.preventDefault()
    const button = form.querySelector("button[type=submit]")
    const error = document.querySelector("#login-error")
    error.textContent = ""
    button.disabled = true
    button.textContent = "登录中…"
    try {
      const data = new FormData(form)
      const response = await fetch("/api/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          username: data.get("username"),
          password: data.get("password"),
          remember: data.has("remember"),
        }),
      })
      const result = await response.json()
      if (!response.ok) throw new Error(result.error || "登录失败")
      const next = new URLSearchParams(location.search).get("next") || "/"
      const url = new URL(next, location.origin)
      location.assign(url.origin === location.origin && !next.includes("\\") ? url.href : "/")
    } catch (cause) {
      error.textContent = cause.message || "连接失败，请重试"
      button.disabled = false
      button.textContent = "登录"
    }
  })
})()

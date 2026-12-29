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
  let challenge = ""
  let recoveryCodes = []
  const mfaForm = document.querySelector("#mfa-form")
  const setupKey = new URLSearchParams(location.hash.slice(1)).get("setup") || ""
  if (setupKey) history.replaceState(null, "", location.pathname + location.search)
  function finishLogin() {
    const next = new URLSearchParams(location.search).get("next") || "/"
    const url = new URL(next, location.origin)
    location.assign(url.origin === location.origin && !next.includes("\\") ? url.href : "/")
  }
  async function post(path, body) {
    const response = await fetch(path, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...(setupKey ? { "X-Setup-Key": setupKey } : {}),
      },
      body: JSON.stringify(body),
    })
    const result = await response.json()
    if (!response.ok) throw new Error(result.error || "请求失败")
    return result
  }
  form.addEventListener("submit", async (event) => {
    event.preventDefault()
    const button = form.querySelector("button[type=submit]")
    const error = document.querySelector("#login-error")
    error.textContent = ""
    button.disabled = true
    button.textContent = "登录中…"
    try {
      const data = new FormData(form)
      const result = await post("/api/auth/login", {
        username: data.get("username"),
        password: data.get("password"),
        remember: data.has("remember"),
      })
      if (result.totpRequired) {
        challenge = result.challenge
        if (result.enrollment) {
          const setup = await post("/api/auth/totp/setup", { challenge })
          document.querySelector("#mfa-qr").src = setup.qr
          document.querySelector("#mfa-secret").textContent = setup.secret
        }
        document.querySelector("#mfa-enrollment").hidden = !result.enrollment
        document.querySelector(".login-card h1").textContent = result.enrollment
          ? "绑定验证器"
          : "二次验证"
        form.hidden = true
        mfaForm.hidden = false
        form.querySelector("#password").value = ""
        document.querySelector("#mfa-code").focus()
      } else {
        finishLogin()
      }
    } catch (cause) {
      error.textContent = cause.message || "连接失败，请重试"
      button.disabled = false
      button.textContent = "登录"
    } finally {
      button.disabled = false
      button.textContent = "登录"
    }
  })
  mfaForm.addEventListener("submit", async (event) => {
    event.preventDefault()
    const button = mfaForm.querySelector("button[type=submit]")
    const error = document.querySelector("#mfa-error")
    button.disabled = true
    error.textContent = ""
    try {
      const result = await post("/api/auth/totp", {
        challenge,
        code: document.querySelector("#mfa-code").value.trim(),
      })
      recoveryCodes = result.recoveryCodes || []
      if (recoveryCodes.length) {
        mfaForm.hidden = true
        document.querySelector(".login-card h1").textContent = "恢复码"
        document.querySelector("#recovery-codes").textContent = recoveryCodes.join("\n")
        document.querySelector("#mfa-recovery").hidden = false
      } else {
        finishLogin()
      }
    } catch (cause) {
      error.textContent = cause.message || "验证失败"
    } finally {
      button.disabled = false
    }
  })
  document.querySelector("#mfa-back").addEventListener("click", () => {
    challenge = ""
    mfaForm.hidden = true
    form.hidden = false
    document.querySelector("#mfa-code").value = ""
    document.querySelector("#mfa-error").textContent = ""
    document.querySelector(".login-card h1").textContent = "登录知识库"
    document.querySelector("#password").focus()
  })
  document.querySelector("#recovery-save").addEventListener("click", () => {
    const url = URL.createObjectURL(
      new Blob([recoveryCodes.join("\n") + "\n"], { type: "text/plain" }),
    )
    const a = document.createElement("a")
    a.href = url
    a.download = "knowledge-base-recovery-codes.txt"
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  })
  document.querySelector("#mfa-continue").addEventListener("click", finishLogin)
})()

;(() => {
  if (window.quartzImagePreviewInstalled) return
  window.quartzImagePreviewInstalled = true
  let dialog, previewImage, sourceImage, readout
  let previousOverflow, previousFocus, fallbackSource
  let fitWidth = 0,
    fitHeight = 0,
    scale = 1,
    offsetX = 0,
    offsetY = 0,
    gesture,
    suppressClick = false
  const pointers = new Map()

  const clampScale = (value) => Math.min(8, Math.max(0.25, value))
  const viewportCenter = () => {
    const bounds = dialog.getBoundingClientRect()
    return { x: bounds.left + bounds.width / 2, y: bounds.top + bounds.height / 2 }
  }

  function canPreview(image) {
    if (
      !(image instanceof HTMLImageElement) ||
      !image.closest("article") ||
      image.hasAttribute("data-no-preview")
    )
      return false
    const anchor = image.closest("a")
    return (
      !anchor ||
      /\.(?:avif|gif|jpe?g|png|svg|webp)$/i.test(new URL(anchor.href).pathname) ||
      anchor.href === image.src
    )
  }
  function fullImageSource(image) {
    if (image.dataset.fullSrc) return image.dataset.fullSrc
    const linked = image.closest("a")?.href
    if (linked && /\.(?:avif|gif|jpe?g|png|svg|webp)$/i.test(new URL(linked).pathname))
      return linked
    const url = new URL(image.currentSrc || image.src)
    // Discourse originals use the same hash without the thumbnail dimensions.
    if (/^cdn\d*\.ldstatic\.com$/.test(url.hostname) && url.pathname.startsWith("/optimized/")) {
      url.pathname = url.pathname
        .replace("/optimized/", "/original/")
        .replace(/_\d+_\d+x\d+(?=\.[^.]+$)/, "")
    }
    return url.href
  }
  function render() {
    previewImage.style.width = `${fitWidth}px`
    previewImage.style.height = `${fitHeight}px`
    previewImage.style.transform = `translate(${offsetX}px, ${offsetY}px) scale(${scale})`
    previewImage.style.cursor = scale > 1 ? "grab" : "zoom-in"
    readout.textContent = `${Math.round(scale * 100)}%`
    dialog.dataset.scale = String(scale)
  }
  function fit() {
    if (!dialog?.open || !previewImage.naturalWidth) return
    const bounds = dialog.getBoundingClientRect()
    const ratio = Math.min(
      Math.max(1, bounds.width - 32) / previewImage.naturalWidth,
      Math.max(1, bounds.height - 160) / previewImage.naturalHeight,
    )
    fitWidth = previewImage.naturalWidth * ratio
    fitHeight = previewImage.naturalHeight * ratio
    scale = 1
    offsetX = 0
    offsetY = 0
    render()
  }
  function zoom(next, clientX = viewportCenter().x, clientY = viewportCenter().y) {
    const center = viewportCenter()
    const clamped = clampScale(next)
    const multiplier = clamped / scale
    offsetX = (clientX - center.x) * (1 - multiplier) + offsetX * multiplier
    offsetY = (clientY - center.y) * (1 - multiplier) + offsetY * multiplier
    scale = clamped
    render()
  }
  function beginGesture() {
    const points = [...pointers.values()]
    if (points.length === 0) {
      gesture = null
      return
    }
    const [first, second] = points
    gesture = {
      x: second ? (first.x + second.x) / 2 : first.x,
      y: second ? (first.y + second.y) / 2 : first.y,
      distance: second ? Math.max(1, Math.hypot(second.x - first.x, second.y - first.y)) : 0,
      scale,
      offsetX,
      offsetY,
    }
    if (second) suppressClick = true
  }
  function moveGesture(event) {
    if (!pointers.has(event.pointerId) || !gesture) return
    event.preventDefault()
    pointers.set(event.pointerId, { x: event.clientX, y: event.clientY })
    const [first, second] = [...pointers.values()]
    const x = second ? (first.x + second.x) / 2 : first.x
    const y = second ? (first.y + second.y) / 2 : first.y
    if (second && gesture.distance) {
      const distance = Math.hypot(second.x - first.x, second.y - first.y)
      scale = clampScale((gesture.scale * distance) / gesture.distance)
      const ratio = scale / gesture.scale
      const center = viewportCenter()
      offsetX = x - center.x - (gesture.x - center.x - gesture.offsetX) * ratio
      offsetY = y - center.y - (gesture.y - center.y - gesture.offsetY) * ratio
    } else {
      offsetX = gesture.offsetX + x - gesture.x
      offsetY = gesture.offsetY + y - gesture.y
      if (Math.hypot(x - gesture.x, y - gesture.y) > 4) suppressClick = true
    }
    render()
  }
  function endGesture(event) {
    if (!pointers.delete(event.pointerId)) return
    if (dialog.hasPointerCapture(event.pointerId)) dialog.releasePointerCapture(event.pointerId)
    if (previewImage.hasPointerCapture(event.pointerId))
      previewImage.releasePointerCapture(event.pointerId)
    beginGesture()
    render()
  }
  function closePreview() {
    if (!dialog?.open) return
    const focus = sourceImage?.isConnected
      ? (sourceImage.closest("a") ?? sourceImage)
      : previousFocus
    document.documentElement.style.overflow = previousOverflow ?? ""
    previewImage.removeAttribute("src")
    pointers.clear()
    gesture = null
    sourceImage = null
    dialog.close()
    if (focus?.isConnected)
      setTimeout(() => {
        if (!dialog?.open) focus.focus({ preventScroll: true })
      }, 0)
  }
  function createDialog() {
    dialog = document.createElement("dialog")
    dialog.className = "quartz-image-preview"
    dialog.setAttribute("aria-label", "图片预览")
    previewImage = document.createElement("img")
    previewImage.className = "quartz-image-preview-image"
    previewImage.draggable = false
    previewImage.addEventListener("load", fit)
    previewImage.addEventListener("error", () => {
      if (fallbackSource && previewImage.src !== fallbackSource) previewImage.src = fallbackSource
    })
    const close = document.createElement("button")
    close.type = "button"
    close.className = "quartz-image-preview-close"
    close.setAttribute("aria-label", "关闭图片预览")
    close.textContent = "×"
    close.addEventListener("click", closePreview)
    const toolbar = document.createElement("div")
    toolbar.className = "quartz-image-preview-toolbar"
    const button = (label, text, action) => {
      const control = document.createElement("button")
      control.type = "button"
      control.textContent = text
      control.setAttribute("aria-label", label)
      control.addEventListener("click", action)
      toolbar.append(control)
    }
    button("缩小图片", "−", () => zoom(scale / 1.25))
    readout = document.createElement("span")
    readout.textContent = "100%"
    toolbar.append(readout)
    button("放大图片", "+", () => zoom(scale * 1.25))
    button("适配窗口", "适配", fit)
    const hint = document.createElement("span")
    hint.className = "quartz-image-preview-hint"
    hint.textContent = matchMedia("(pointer: coarse)").matches
      ? "双指缩放 · 单指拖动 · 点击空白关闭"
      : "滚轮缩放 · 拖动查看 · Esc 关闭"
    dialog.append(previewImage, close, toolbar, hint)
    document.body.append(dialog)
    dialog.addEventListener("click", (event) => {
      if (suppressClick && (event.target === dialog || event.target === previewImage)) {
        event.preventDefault()
        event.stopPropagation()
        return
      }
      if (event.target === dialog) closePreview()
    })
    dialog.addEventListener(
      "wheel",
      (event) => {
        event.preventDefault()
        const delta =
          event.deltaY * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? innerHeight : 1)
        zoom(
          scale * Math.exp(-Math.max(-200, Math.min(200, delta)) * 0.002),
          event.clientX,
          event.clientY,
        )
      },
      { passive: false },
    )
    dialog.addEventListener("pointerdown", (event) => {
      if (event.button !== 0 || (event.target !== previewImage && event.target !== dialog)) return
      if (!pointers.size) suppressClick = false
      pointers.set(event.pointerId, { x: event.clientX, y: event.clientY })
      event.target.setPointerCapture(event.pointerId)
      beginGesture()
      previewImage.style.cursor = "grabbing"
    })
    dialog.addEventListener("pointermove", moveGesture)
    dialog.addEventListener("pointerup", endGesture)
    dialog.addEventListener("pointercancel", endGesture)
    dialog.addEventListener("lostpointercapture", endGesture)
    previewImage.addEventListener("dblclick", () => (scale === 1 ? zoom(2) : fit()))
    dialog.addEventListener("keydown", (event) => {
      if (event.key === "+" || event.key === "=") zoom(scale * 1.25)
      if (event.key === "-") zoom(scale / 1.25)
      if (event.key === "0") fit()
    })
    dialog.addEventListener("cancel", (event) => {
      event.preventDefault()
      closePreview()
    })
  }
  function open(image) {
    if (!dialog?.isConnected) createDialog()
    if (dialog.open) return
    sourceImage = image
    previousFocus = document.activeElement
    previousOverflow = document.documentElement.style.overflow
    fallbackSource = image.currentSrc || image.src
    pointers.clear()
    gesture = null
    suppressClick = false
    previewImage.alt = image.alt
    previewImage.style.transform = "none"
    previewImage.style.width = "auto"
    previewImage.style.height = "auto"
    previewImage.src = fullImageSource(image)
    document.documentElement.style.overflow = "hidden"
    dialog.showModal()
    if (previewImage.complete) fit()
  }
  function decorateImages() {
    document.querySelectorAll("article img").forEach((image) => {
      if (!canPreview(image)) return
      image.classList.add("quartz-image-preview-trigger")
      if (!image.closest("a")) {
        image.tabIndex = 0
        image.setAttribute("role", "button")
        image.setAttribute("aria-label", image.alt ? `放大图片：${image.alt}` : "放大图片")
      }
    })
  }
  document.addEventListener(
    "click",
    (event) => {
      if (
        event.button !== 0 ||
        event.ctrlKey ||
        event.metaKey ||
        event.shiftKey ||
        event.altKey ||
        !canPreview(event.target)
      )
        return
      event.preventDefault()
      event.stopPropagation()
      open(event.target)
    },
    true,
  )
  document.addEventListener("keydown", (event) => {
    if ((event.key === "Enter" || event.key === " ") && canPreview(event.target)) {
      event.preventDefault()
      open(event.target)
    }
  })
  document.addEventListener("prenav", () => {
    closePreview()
    dialog?.remove()
    dialog = null
  })
  window.addEventListener("resize", fit)
  document.addEventListener("nav", decorateImages)
  document.addEventListener("render", decorateImages)
  decorateImages()
})()

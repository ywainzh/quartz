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
    drag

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
    const ratio = Math.min(
      (innerWidth - 48) / previewImage.naturalWidth,
      (innerHeight - 120) / previewImage.naturalHeight,
    )
    fitWidth = previewImage.naturalWidth * ratio
    fitHeight = previewImage.naturalHeight * ratio
    scale = 1
    offsetX = 0
    offsetY = 0
    render()
  }
  function zoom(next, clientX = innerWidth / 2, clientY = innerHeight / 2) {
    const clamped = Math.min(8, Math.max(0.25, next))
    const multiplier = clamped / scale
    offsetX = (clientX - innerWidth / 2) * (1 - multiplier) + offsetX * multiplier
    offsetY = (clientY - innerHeight / 2) * (1 - multiplier) + offsetY * multiplier
    scale = clamped
    render()
  }
  function closePreview() {
    if (!dialog?.open) return
    const focus = sourceImage?.isConnected
      ? (sourceImage.closest("a") ?? sourceImage)
      : previousFocus
    document.documentElement.style.overflow = previousOverflow ?? ""
    previewImage.removeAttribute("src")
    drag = null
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
    hint.textContent = "滚轮缩放 · 拖动查看 · Esc 关闭"
    dialog.append(previewImage, close, toolbar, hint)
    document.body.append(dialog)
    dialog.addEventListener("click", (event) => {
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
    previewImage.addEventListener("pointerdown", (event) => {
      if (event.button !== 0) return
      drag = {
        id: event.pointerId,
        x: event.clientX,
        y: event.clientY,
        startX: offsetX,
        startY: offsetY,
      }
      previewImage.setPointerCapture(event.pointerId)
      previewImage.style.cursor = "grabbing"
    })
    previewImage.addEventListener("pointermove", (event) => {
      if (drag?.id !== event.pointerId) return
      offsetX = drag.startX + event.clientX - drag.x
      offsetY = drag.startY + event.clientY - drag.y
      render()
    })
    const endDrag = () => {
      drag = null
      render()
    }
    previewImage.addEventListener("pointerup", endDrag)
    previewImage.addEventListener("pointercancel", endDrag)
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

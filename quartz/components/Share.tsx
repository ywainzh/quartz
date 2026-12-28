import type { QuartzComponent, QuartzComponentProps } from "./types"
import style from "./styles/share.scss"
// @ts-ignore
import script from "./scripts/share.inline"

const Share: QuartzComponent = ({ fileData }: QuartzComponentProps) => {
  const slug = fileData.slug ?? ""
  if (slug === "index" || slug === "404" || slug.endsWith("/index") || slug.startsWith("tags/"))
    return null
  return (
    <>
      <button
        type="button"
        class="site-share"
        aria-label="分享笔记"
        data-tooltip="分享"
        aria-haspopup="dialog"
        data-share-slug={slug}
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
          <circle cx="18" cy="5" r="3" />
          <circle cx="6" cy="12" r="3" />
          <circle cx="18" cy="19" r="3" />
          <path d="m8.6 10.5 6.8-4m-6.8 7 6.8 4" />
        </svg>
      </button>
      <dialog class="share-dialog" aria-labelledby="share-heading">
        <div class="share-heading">
          <h2 id="share-heading">分享链接</h2>
          <button type="button" data-share-action="close" aria-label="关闭分享">
            <svg
              viewBox="0 0 24 24"
              width="16"
              height="16"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              aria-hidden="true"
            >
              <path d="m6 6 12 12M18 6 6 18" />
            </svg>
          </button>
        </div>
        <div class="share-body">
          <label class="share-expiry">
            <span class="share-expiry-info">
              <span>有效期</span>
              <span class="share-expiry-date" />
            </span>
            <select name="share-days" aria-label="分享有效期">
              <option value="7">7 天</option>
              <option value="15">15 天</option>
              <option value="30">30 天</option>
              <option value="0">永久</option>
            </select>
          </label>
          <div class="share-active" hidden>
            <div class="share-link-row">
              <input class="share-url" aria-label="分享链接" readOnly />
              <button type="button" class="share-primary" data-share-action="copy">
                复制链接
              </button>
            </div>
          </div>
          <button type="button" class="share-enable share-primary" data-share-action="enable">
            开启分享
          </button>
          <p class="share-message" role="status" aria-live="polite"></p>
        </div>
        <div class="share-footer" hidden>
          <button type="button" data-share-action="reset">
            <svg
              viewBox="0 0 24 24"
              width="14"
              height="14"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M3 10a9 9 0 1 1 2.6 8.4M3 4v6h6" />
            </svg>
            重置链接
          </button>
          <button type="button" class="share-danger" data-share-action="delete">
            <svg
              viewBox="0 0 24 24"
              width="14"
              height="14"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7M14 10v7" />
            </svg>
            删除分享
          </button>
        </div>
        <div class="share-confirm" hidden>
          <span></span>
          <div>
            <button type="button" data-share-action="cancel">
              取消
            </button>
            <button type="button" class="share-danger" data-share-action="confirm">
              确认
            </button>
          </div>
        </div>
      </dialog>
    </>
  )
}
Share.css = style
Share.afterDOMLoaded = script
export default Share

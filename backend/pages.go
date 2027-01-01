package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"golang.org/x/net/html"
)

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="referrer" content="no-referrer"><title>{{.Title}} · 个人知识库</title><link rel="icon" type="image/png" href="/_quartz/icon.png?v=0.0.3"><link rel="apple-touch-icon" href="/_quartz/icon.png?v=0.0.3"><link rel="stylesheet" href="/_quartz/web.css"><script src="/_quartz/web.js" defer></script></head><body><header class="web-header"><span class="brand">个人知识库</span><button class="theme-toggle" type="button" aria-label="切换主题"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7"><path d="M20.8 13A9 9 0 0 1 11 3.2 9 9 0 1 0 20.8 13Z"/></svg></button></header>{{if .Login}}<main class="login-main"><section class="login-card"><div class="login-mark"><svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M4 4h6a3 3 0 0 1 3 3v14a4 4 0 0 0-4-2H4zM20 4h-4a3 3 0 0 0-3 3M20 4v15h-3"/></svg></div><h1>登录知识库</h1><form id="login-form"><label for="username">账号</label><input id="username" name="username" value="admin" autocomplete="username" required maxlength="64"><label for="password">密码</label><input id="password" name="password" type="password" autocomplete="current-password" required maxlength="72"><label class="remember"><input type="checkbox" name="remember" checked>记住登录</label><p id="login-error" class="form-error" role="alert"></p><button class="primary" type="submit">登录</button></form><form id="mfa-form" hidden><div id="mfa-enrollment" hidden><img id="mfa-qr" alt="验证器绑定二维码" width="220" height="220"><p class="mfa-hint">使用验证器扫描二维码</p><details><summary>手动输入密钥</summary><code id="mfa-secret"></code></details></div><label for="mfa-code">验证码</label><input id="mfa-code" name="code" autocomplete="one-time-code" required maxlength="64" placeholder="6 位验证码或恢复码"><p id="mfa-error" class="form-error" role="alert"></p><button class="primary" type="submit">验证并登录</button><button type="button" id="mfa-back" class="secondary">返回</button></form><section id="mfa-recovery" hidden><p class="mfa-hint">保存恢复码，丢失验证器时使用</p><pre id="recovery-codes"></pre><button type="button" id="recovery-save" class="secondary">下载恢复码</button><button type="button" id="mfa-continue" class="primary">已保存，继续</button></section></section></main>{{else if .Error}}<main class="reading-main unavailable"><h1>分享已失效</h1><p>链接已过期或已被删除。</p></main>{{else}}<main class="reading-main"><div class="reading-title"><h1>{{.Title}}</h1><span class="reading-views" aria-label="浏览次数" title="浏览次数"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/></svg><span>{{.Views}}</span></span></div><article>{{.Content}}</article></main>{{end}}</body></html>`))

type pageData struct {
	Title        string
	Login, Error bool
	Content      template.HTML
	Views        int64
}

func renderWeb(w http.ResponseWriter, status int, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = pageTemplate.Execute(w, data)
}
func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	if a.authenticated(r) {
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), 302)
		return
	}
	renderWeb(w, 200, pageData{Title: "登录", Login: true})
}
func safeNext(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\\\r\n") || strings.HasPrefix(u.Path, "/login") {
		return "/"
	}
	return raw
}
func (a *App) sharedPage(w http.ResponseWriter, r *http.Request) {
	a = a.forRequest(r)
	token := r.PathValue("token")
	x, err := a.store.byToken(token, a.now().Unix())
	if err != nil {
		renderWeb(w, 404, pageData{Title: "分享已失效", Error: true})
		return
	}
	title, body, err := a.document(x.Slug, token)
	if err != nil {
		renderWeb(w, 404, pageData{Title: "分享已失效", Error: true})
		return
	}
	views, err := a.store.shareViews(x.ID, a.now().Unix(), r.Method == "GET")
	if err != nil {
		renderWeb(w, 404, pageData{Title: "分享已失效", Error: true})
		return
	}
	renderWeb(w, 200, pageData{Title: title, Content: template.HTML(body), Views: views})
}
func (a *App) sharedAsset(w http.ResponseWriter, r *http.Request) {
	a = a.forRequest(r)
	token := r.PathValue("token")
	x, err := a.store.byToken(token, a.now().Unix())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, _, assets, err := a.readDocument(x.Slug, token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(r.PathValue("asset"))
	if err != nil || !assets[string(raw)] {
		http.NotFound(w, r)
		return
	}
	target, err := a.safeFile(string(raw))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	http.ServeFile(w, r, target)
}

func attr(n *html.Node, name string) string {
	for _, x := range n.Attr {
		if x.Key == name {
			return x.Val
		}
	}
	return ""
}
func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}
func findTag(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findTag(c, tag); found != nil {
			return found
		}
	}
	return nil
}

var allowedTags = strings.Fields("article a p div span blockquote pre code strong em b i del s u mark br hr ul ol li h1 h2 h3 h4 h5 h6 table thead tbody tfoot tr th td img video audio source details summary sup sub kbd input")
var assetExtensions = strings.Fields(".png .jpg .jpeg .webp .gif .svg .avif .ico .mp4 .webm .mov .mp3 .wav .ogg .m4a .flac .pdf .apk .zip .7z .epub")

func contains(list []string, x string) bool {
	for _, v := range list {
		if x == v {
			return true
		}
	}
	return false
}
func (a *App) document(slug, token string) (string, string, error) {
	title, body, _, err := a.readDocument(slug, token)
	return title, body, err
}
func (a *App) readDocument(slug, token string) (string, string, map[string]bool, error) {
	if !validSlug(slug) {
		return "", "", nil, errors.New("Invalid slug")
	}
	filename, err := a.safeFile(slug + ".html")
	if err != nil {
		return "", "", nil, err
	}
	f, err := os.Open(filename)
	if err != nil {
		return "", "", nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8<<20+1))
	if err != nil || len(data) > 8<<20 {
		return "", "", nil, errors.New("Page exceeds limit")
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return "", "", nil, err
	}
	article := findTag(doc, "article")
	heading := findTag(doc, "h1")
	if article == nil || heading == nil {
		return "", "", nil, errors.New("Not a note")
	}
	assets := map[string]bool{}
	base, _ := url.Parse(a.origin + "/" + slug)
	rewrite := func(raw string) (string, bool) {
		u, err := url.Parse(raw)
		if err != nil || strings.ContainsAny(raw, "\\\x00") {
			return "", false
		}
		resolved := base.ResolveReference(u)
		if resolved.Host != base.Host {
			if resolved.Scheme == "https" || resolved.Scheme == "http" {
				return resolved.String(), true
			}
			return "", false
		}
		if u.Scheme != "" && u.Scheme != "https" && u.Scheme != "http" {
			return "", false
		}
		p := strings.TrimPrefix(resolved.Path, "/")
		if !contains(assetExtensions, strings.ToLower(path.Ext(p))) {
			return "", false
		}
		if _, err := a.safeFile(p); err != nil {
			return "", false
		}
		assets[p] = true
		link := "/s/" + token + "/a/" + base64.RawURLEncoding.EncodeToString([]byte(p))
		if resolved.Fragment != "" {
			link += "#" + url.PathEscape(resolved.Fragment)
		}
		return link, true
	}
	var clone func(*html.Node) *html.Node
	clone = func(n *html.Node) *html.Node {
		if n.Type == html.TextNode {
			return &html.Node{Type: html.TextNode, Data: n.Data}
		}
		if n.Type != html.ElementNode {
			return nil
		}
		classes := strings.Fields(attr(n, "class"))
		if contains(classes, "transclude") || contains(classes, "markdown-embed") {
			return nil
		}
		if contains([]string{"script", "style", "form", "button", "object", "svg", "template", "noscript", "iframe"}, n.Data) {
			if n.Data == "iframe" {
				if src, ok := rewrite(attr(n, "src")); ok {
					p := &html.Node{Type: html.ElementNode, Data: "a", Attr: []html.Attribute{{Key: "href", Val: src}, {Key: "target", Val: "_blank"}, {Key: "rel", Val: "noopener noreferrer"}}}
					p.AppendChild(&html.Node{Type: html.TextNode, Data: "打开附件"})
					return p
				}
			}
			return nil
		}
		if !contains(allowedTags, n.Data) {
			return nil
		}
		out := &html.Node{Type: html.ElementNode, Data: n.Data}
		for _, x := range n.Attr {
			if contains([]string{"id", "class", "title", "alt", "colspan", "rowspan", "start", "width", "height"}, x.Key) {
				out.Attr = append(out.Attr, x)
			}
			if contains([]string{"controls", "loop", "muted", "open"}, x.Key) {
				out.Attr = append(out.Attr, html.Attribute{Key: x.Key})
			}
		}
		if n.Data == "a" {
			raw := attr(n, "href")
			if strings.HasPrefix(raw, "#") {
				out.Attr = append(out.Attr, html.Attribute{Key: "href", Val: raw})
			} else if href, ok := rewrite(raw); ok {
				out.Attr = append(out.Attr, html.Attribute{Key: "href", Val: href}, html.Attribute{Key: "target", Val: "_blank"}, html.Attribute{Key: "rel", Val: "noopener noreferrer"})
			}
		}
		if contains([]string{"img", "video", "audio", "source"}, n.Data) {
			src, ok := rewrite(attr(n, "src"))
			if !ok {
				return nil
			}
			out.Attr = append(out.Attr, html.Attribute{Key: "src", Val: src})
			if n.Data == "img" {
				out.Attr = append(out.Attr, html.Attribute{Key: "loading", Val: "lazy"}, html.Attribute{Key: "referrerpolicy", Val: "no-referrer"})
			}
		}
		if n.Data == "input" {
			if attr(n, "type") != "checkbox" {
				return nil
			}
			out.Attr = append(out.Attr, html.Attribute{Key: "type", Val: "checkbox"}, html.Attribute{Key: "disabled"})
			for _, x := range n.Attr {
				if x.Key == "checked" {
					out.Attr = append(out.Attr, x)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if child := clone(c); child != nil {
				out.AppendChild(child)
			}
		}
		return out
	}
	clean := clone(article)
	var output bytes.Buffer
	for c := clean.FirstChild; c != nil; c = c.NextSibling {
		if err = html.Render(&output, c); err != nil {
			return "", "", nil, err
		}
	}
	return textContent(heading), output.String(), assets, nil
}

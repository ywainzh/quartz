# 登录与笔记分享

Go 标准库 HTTP 服务、SQLite 持久化。与 Quartz 同仓库；生产环境使用应用镜像，由 Go 校验登录并提供静态笔记，宿主机 Nginx 负责 HTTPS。分享访客访问独立的单篇阅读页面，不加载目录、搜索索引或 Quartz 管理脚本。

版本 0.0.3 的 Oracle 部署以 [deploy/DEPLOYMENT.md](../deploy/DEPLOYMENT.md) 为准。下文首次 systemd 安装步骤保留为之前方案参考，当前采用 Docker Compose。

## 数据和接口

数据库、WAL 和 share.key 位于 --data 指定的目录，独立于网站版本。会话保存随机 token 的 SHA-256 摘要；分享使用随机 ID 和持久化密钥生成 HMAC token，数据库不保存完整链接。密码使用 bcrypt，修改密码会撤销所有登录会话。

| 接口                     | 用途                   | 访问条件                             |
| ------------------------ | ---------------------- | ------------------------------------ |
| GET /login               | 简洁登录页             | 公开                                 |
| POST /api/auth/login     | admin 登录             | 同源 JSON，限速                      |
| POST /api/auth/logout    | 撤销当前会话           | 同源 JSON                            |
| GET /api/auth/session    | 登录状态               | 登录会话                             |
| GET /internal/auth       | Nginx 静态资源鉴权     | 登录会话，Nginx internal             |
| GET /api/shares?slug=…   | 当前笔记分享状态       | 登录会话                             |
| POST /api/shares         | 开启、调整有效期、重置 | 登录会话，同源 JSON                  |
| DELETE /api/shares       | 删除分享               | 登录会话，同源 JSON                  |
| GET /s/{token}           | 指定笔记阅读           | 未过期、未撤销的分享 token           |
| GET /s/{token}/a/{asset} | 笔记直接引用的附件     | 同一 token，且附件在此笔记引用清单内 |

管理请求 body：slug 为 Quartz 输出路径、不含 .html；days 取 7、15、30、0（永久）；reset: true 更换链接。调整尚未过期的分享有效期保留原链接；重新开启已过期分享会换新链接。删除及重置立即影响下一次页面和附件访问。已下载或已读到的内容无法从访客设备移除。

分享页面移除跨笔记嵌入内容及目录，站内其他笔记链接只保留文字。图片、音视频、PDF 和常见附件按本篇直接引用清单授权；外部资源保持原地址，外链在新标签页打开。分享响应禁止缓存并使用 no-referrer，日志不记录分享 URL。正文经过允许列表过滤，不执行笔记中的脚本或事件属性。

## 本地开发

    npm run site:build
    npm run site:check
    cd backend
    go test ./...
    go vet ./...
    go build -trimpath -ldflags='-s -w' -o ../.quartz/quartz-backend.exe .

首次设置本地测试密码时，将密码通过标准输入交给 --set-password，不能放进命令参数或项目文件。--set-password 只初始化/更新密码并退出，不启动 HTTP 服务。

    ../.quartz/quartz-backend.exe --dev --listen 127.0.0.1:8090 --origin http://localhost:8090 --data ../.quartz/auth-preview --site ../public

本地开发也校验登录，仅使用非 Secure 的独立测试 Cookie；--dev 必须搭配回环监听与 localhost 地址。生产环境不使用 --dev。网页和分享弹框应从 Go 服务端口访问，单独的 Quartz 预览没有管理 API。

## 首次统一部署

1. 在 Linux 构建，或交叉编译 CGO_ENABLED=0 GOOS=linux GOARCH=amd64。CPU 架构与服务器匹配。使用现有私人部署方式上传编译文件及 deploy/ 目录。
2. 确保现有 /srv/quartz/current 静态网站完整。将所选管理员密码通过现有私人凭据途径准备到 /root/quartz-bootstrap/admin-password（0600，知识库外），可使用原管理员密码。新服务不会自动读取 Authelia 的数据库或迁移旧会话。
3. 作为 root 执行 bash deploy/install-backend.sh /path/to/compiled/quartz-backend。安装专用非登录用户、systemd 服务、只允许无参数重启的部署权限和 Nginx 配置；配置检查失败会恢复旧 Nginx 文件。
4. 通过真实域名登录，检查静态笔记、未登录访问重定向、分享创建、访客阅读、重置、删除、到期及附件隔离。Go 服务 /healthz 应返回 200。
5. 发版后的静态页面退出按钮调用新 API。更新私人笔记仓库中的发布工作流为 deploy/notes-workflow.yaml。其同时测试并编译 Go，上传网站与隐藏的 .backend/quartz-backend，切换静态版本后以受限 sudo 命令更新并重启服务。网站根目录的点路径被 Nginx 拒绝读取。
6. 全部验证通过后，才停止旧 /opt/quartz-auth 中的 Authelia 与 Redis，保留其数据及 Nginx 备份用于回滚。清理一次性明文 bootstrap 密码。登录页面仍使用 admin，首次需要重新登录。

主要路径：/opt/quartz-backend/bin（程序）、/var/lib/quartz-backend（数据库和 share.key）、/etc/systemd/system/quartz-backend.service（服务）。systemd 配置 Go 软内存预算为 96 MiB、进程硬限制为 192 MiB；这是限制配置，不代表实际占用。服务日志不输出密码、会话或分享 token。

## 维护

    systemctl status quartz-backend
    curl -fsS http://127.0.0.1:8090/healthz
    nginx -t

备份应同时保留数据库和 share.key。数据库运行期间使用 SQLite backup API；也可在维护窗口停止服务后复制整个数据目录。不要把备份放入静态网站或 Git。丢失 share.key 会使旧分享链接失效。

改密码：通过标准输入运行程序 --data /var/lib/quartz-backend --set-password，使用服务用户的权限。它保留分享记录并撤销所有登录会话。

回滚新版：切换已有网站版本后执行 sudo /usr/local/bin/quartz-restart-backend。若回到 Go 上线前的旧网站，恢复 /opt/quartz-backend/backups/nginx-before-go.conf、验证 Nginx 后 reload，并启动旧 Authelia/Redis；旧版本没有新版 Go 二进制，不运行新版重启脚本。

# 私人知识库镜像部署方案（待实现）

推荐：GitHub Actions 构建 Go 程序和 Quartz 静态笔记，合并为一个私有 GHCR 应用镜像；服务器使用 Docker Compose 按镜像 digest 拉取运行。现有宿主机 Nginx 继续处理 HTTPS，转发到 Go。SQLite 和 share.key 使用独立持久化目录。

本文是部署方案，尚未实现对应容器配置或部署到线上。现有代码的 systemd、tar 上传方案不会同时作为最终部署方式。

## 运行结构

- 一个应用容器：编译后的 Go 程序、backend/web 内嵌登录/访客页面，以及已构建的 public/ 笔记。程序读取 /app/site，持久化写入 /data。
- 一个现有宿主机 Nginx：负责域名、TLS 证书、HTTP 跳转和反向代理。宿主机只发布 127.0.0.1:8090 到容器端口，外部流量经过 Nginx。
- 一个 SQLite 数据目录：建议 /var/lib/quartz-backend 挂载 /data，保留现有路径，包含数据库、WAL 和 share.key；按固定非 root UID 设置权限。
- 服务器不运行 Node.js、不安装 Go 工具链、不在启动时构建笔记。镜像运行阶段使用精简 Linux 基础镜像，带 CA 证书及所需时区数据。

普通已登录笔记由 Go 直接发送构建好的 HTML 和资源，不现场转换 Markdown。Nginx 的静态 gzip/缓存优化要在迁移中保留或由 Go 正确接管，不把预览的开发模式直接用在生产。

## GitHub Actions 与镜像

镜像建议命名 ghcr.io/ywainzh/quartz-notes，关联私人笔记仓库并保持 private，因为镜像内含完整私人笔记。程序源码仍在 ywainzh/quartz，笔记仍在现有 ywainzh/obsidian-vault，无需合并笔记到程序仓库或再增加后端仓库。

发布流程由私人笔记仓库中的工作流统一协调，定义文件继续维护在本仓库 deploy/ 下。笔记推送触发构建；程序这批需求收齐后，手动触发私人工作流选定程序版本。未确认发版的工作分支不部署。

工作流：

1. 检出私人笔记及明确的 Quartz 程序版本，记录两份完整 commit。
2. 执行后端测试、go vet、Quartz 构建和产物检查；用与服务器一致的架构编译 CGO_ENABLED=0 的 Go 程序。首次只支持服务器实际使用的 Linux 架构。
3. 用最小构建上下文打包“程序 + public/”镜像；不包含源码、node_modules、原始 Markdown、凭据、本地数据库及开发文件。运行镜像使用非 root 用户、只读根文件系统和必要的可写 /data 挂载。
4. 推送私有 GHCR。版本标签同时包含笔记 commit、程序 commit 和构建 run ID；发布使用实际 sha256 digest。方便查看的标签可保留，但部署与回滚不依赖可变 latest。
5. 发布前核对笔记最新 commit，避免旧构建覆盖新版；GitHub concurrency 负责串行发布，服务器再使用文件锁保护升级。
6. Actions 通过现有部署 SSH 身份调用服务器固定的部署脚本，并传入经过校验的镜像 digest。服务器自身 docker pull，再 docker compose up -d；不传源码 tar、不编译。
7. 验证本机健康、运行版本、真实 HTTPS 域名、未登录访问索引受保护、失效分享返回 404。首次上线额外人工核对管理员登录和完整分享生命周期。检查失败自动切回上一镜像并重新验证。

缓存 Go modules、npm 和 Docker 构建层。镜像标签和发布日志只包含版本，不输出笔记正文、会话或分享 token。

## 身份与配置

- Actions 使用该工作流自带的 GITHUB_TOKEN 发布 GHCR，权限为 contents: read、packages: write，必要时显式授权关联 package。
- 服务器拉取私有 GHCR 使用属于 ywainzh 账号的专用只读 packages 凭据。现有 GH_TOKEN_YWAINZH / GITHUB_TOKEN_YWAINZH 的权限未经确认，不能假定可以直接拉取镜像。
- 用 docker login --password-stdin 初始化，凭据保存在服务器受保护的 Docker 凭据配置或 credential helper；真实值不写入仓库、镜像、Compose 环境配置或日志。
- 部署 SSH 用户通过受限固定脚本执行 compose；不为 Web 应用挂载 Docker socket，不扩大为任意 root shell。
- 应用配置保存公开 origin、site/data 路径、时区和 Go 内存预算。密码通过一次性受保护标准输入初始化，数据库持久化保存哈希。
- 分享 token 和登录 Cookie 使用现有服务端校验。Nginx 关闭分享路径日志和代理缓存，保留 no-referrer/no-store，覆盖转发头，Go 只信任显式配置的代理来源。

参考 GitHub 官方文档：

- https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry
- https://docs.github.com/en/actions/tutorials/publish-packages/publish-docker-images

## 现有代码还要适配

1. backend/server.go 的普通静态页面目前只在 --dev 下提供。提取为生产可用的已认证静态服务，保留首页、目录、文件、404 和路径隔离；私有页面与访客页面分别采用合适 CSP，不能影响 Quartz 内联启动脚本。
2. backend/main.go 当前仅接受回环监听。新增明确的容器运行配置，支持容器内监听，Compose 宿主机发布仍限制 127.0.0.1。生产 Secure Cookie、同源请求和分享校验保持启用。
3. proxy IP 校验适配 Docker bridge 的实际代理来源。健康检查及版本接口报告当前发布版本，便于确认新容器已就绪。
4. 新增专用 release Dockerfile、Compose 和受限升级/回滚脚本，重写私人工作流的镜像构建发布步骤。现有顶层 Dockerfile 会在运行时启动 Node.js 构建，不用于此方案。
5. 新 Nginx 配置全部转发到应用容器，不依赖读取容器内部静态目录。精简到一个应用容器，已登录静态资源继续受保护。
6. 更新部署、备份与回滚文档，并实际验证容器模式：认证、目录导航、分享页面及附件、过期/撤销、重启后持久化、内存和资源加载。

## 首次上线

先完成容器适配和本地/CI 验证，再统一发版：

1. 首次私有镜像发布后确认 package private、服务器能拉取、架构匹配及数据目录权限。
2. 为 Go 初始化实际管理员密码；不会自动迁移 Authelia 登录会话。测试密码只用于本地。
3. 在临时回环端口启动新容器并检查，旧站点保持可用。备份 Nginx 和数据，完成正式域名配置后切换 upstream。
4. 用真实域名验证登录、退出、目录页、外链、分享创建/期限/重置/删除、无登录访客隔离。
5. 验证通过后停止旧 Authelia/Redis，保留备份供首次切换回滚。启用已验证的私人发布工作流并清理一次性明文初始化文件。

## 回滚与维护

- 每次升级记录上一镜像 digest，保留最近三个已成功运行的版本。小型单容器更新有短暂重启窗口；暂不引入多实例或蓝绿常驻部署。
- 正常回滚只切换镜像，保留 SQLite 和 share.key；未来数据库迁移要求向后兼容，破坏性迁移另行安排，不假定切镜像可自动回退数据库。
- 首次迁移失败可恢复旧 Nginx 并启动旧认证服务。部署脚本只有通过健康检查才记录为成功版本。
- SQLite 在线备份使用 backup API；也可在维护窗口停止服务再备份整个数据目录。备份含 share.key，保存在知识库外，不随镜像提交。
- restart: unless-stopped；日志轮转；沿用当前 Go 软预算 96 MiB 和进程硬限制 192 MiB，容器内实际占用需实测。本地 Windows 工作集约 21 MB 不能当作 Linux 容器保证。
- 服务器首次检查 GHCR 连通性、磁盘空间和 Docker/Compose 版本；若 GHCR 拉取受网络限制，再选择可达的私有镜像源，流程保持相同。

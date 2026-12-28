# 版本 0.01：镜像部署与维护

程序仓库 ywainzh/quartz，私人笔记仓库 ywainzh/obsidian-vault。GitHub Actions 构建、私有 GHCR 发布、服务器 Docker Compose 拉取运行；现有 Nginx 负责 HTTPS。Go 服务直接提供已构建笔记、登录及分享页面。

## 发布产物

- 程序 Release：ywainzh/quartz 的 v0.01，包含 Linux amd64 程序、Compose、Nginx、安装与升级脚本及 SHA256SUMS。公开附件不含笔记或凭据。
- 应用镜像：ghcr.io/ywainzh/quartz-notes，保持私有，包含 Go 程序和完整静态笔记。标签使用 Actions run ID，实际部署固定 sha256 digest。
- 数据：/var/lib/quartz-backend 挂载 /data，保存 SQLite、WAL 和 share.key。独立于镜像，不进入 Git 或 Release。

## 构建与升级

1. 程序推送 v5；release-personal.yaml 在 v0.* 标签或手动触发时构建并上传 Release 包。
2. 私人笔记推送 main 后，quartz-aliyun.yml 检出笔记与程序 v5，运行 Go race tests、go vet、Quartz 构建和产物检查，再构建和推送应用镜像。
3. QUARTZ_DEPLOY_ENABLED 仓库变量设为 true 时自动部署，也可手动触发工作流的 deploy。发布前检查笔记最新提交，防止过期构建覆盖新版。
4. Actions 使用当次 GITHUB_TOKEN 发布镜像，再通过 SSH 标准输入将短期 registry 凭据交给固定升级脚本。服务器自身登录 registry、拉镜像和 compose up，不需要新增长期 Packages token。
5. Actions concurrency 和服务器 flock 串行发布。升级检查容器 healthy、版本接口、HTTPS 健康和未登录索引保护，失败恢复上个镜像；首次失败恢复旧 Nginx。

服务器不编译 Go 或 Markdown，不运行 Node.js。新功能收齐后统一推送发布；笔记日常同步自动构建新镜像。

## 服务器路径

| 路径                                        | 用途                                  |
| ------------------------------------------- | ------------------------------------- |
| /opt/quartz-app/compose.yaml                | 容器配置                              |
| /opt/quartz-app/.env                        | 当前镜像 digest，供 Compose 读取      |
| /opt/quartz-app/image.current               | 当前成功镜像                          |
| /opt/quartz-app/image.previous              | 上个镜像                              |
| /opt/quartz-app/deploy-history.log          | 发布版本历史，无分享 token            |
| /opt/quartz-app/nginx-before-container.conf | 初次迁移前 Nginx 备份                 |
| /var/lib/quartz-backend                     | 数据库与 share.key                    |
| /usr/local/bin/quartz-deploy-container      | 受限升级入口，只接受本项目镜像 digest |

宿主机端口只发布 127.0.0.1:8090；容器内监听 0.0.0.0:8090。Nginx 覆盖客户端转发头，内部接口及点目录不公开。容器 UID/GID 为 10001，根文件系统只读，移除 capabilities，日志轮转，Go 软内存预算 96 MiB、硬限制 192 MiB。

## 初次安装

1. 服务器以 root 运行 install-container.sh，准备独立目录、Compose、固定升级脚本与受限 sudo。
2. 将 nginx-container.conf 放 /opt/quartz-app，将正式管理员密码通过私人途径暂放 /root/quartz-bootstrap/admin-password（0600），不使用本地测试密码。
3. 准备完成后创建 /opt/quartz-app/deploy-enabled，并触发私人工作流部署。
4. 首次升级拉取镜像，通过标准输入初始化 admin 密码，启动应用并检查健康；成功后备份和切换 Nginx。
5. 验证真实登录、退出、目录、外链和分享生命周期后，停止旧 Authelia/Redis，保留其数据与配置供回滚，并删除一次性明文初始化文件。

登录账号 admin，密码沿用用户选定的正式密码；旧会话不迁移，需要重新登录。正常笔记和资源均受会话保护。分享 token 逐次校验，访客没有知识库目录、搜索索引或管理入口。

## 检查与回滚

    cd /opt/quartz-app
    docker compose -f compose.yaml ps
    docker stats --no-stream
    curl -fsS http://127.0.0.1:8090/api/version
    nginx -t

确认 image.previous 为有效 digest 后，将 QUARTZ_IMAGE 设为其值再 compose up -d，随后验证健康与登录。已拉取的旧镜像可离线复用；拉取新镜像通过 Actions 短期凭据。回滚保留 SQLite 和 share.key，未来数据库迁移要求向后兼容。

首次回退：恢复 nginx-before-container.conf，nginx -t 通过后 reload，并启动旧 Authelia/Redis。新版使用 Docker Compose，旧 install-backend.sh/systemd/tar 上传方案只作历史资料。

SQLite 在线备份使用 backup API；维护窗口中也可停应用后复制完整数据目录。必须同时保留 share.key，备份放私人目录，不进 Git 或镜像。丢失 share.key 会使旧分享链接失效。

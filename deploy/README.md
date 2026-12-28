# 私人知识库部署与维护

新增的 Go 登录与限时分享部署方案见 [backend/README.md](../backend/README.md)，当前待整批统一发版。首次切换使用 install-backend.sh 和 nginx-go.conf；下文 Authelia/Redis 方案记录现有线上部署，供切换前维护和回滚使用。

知识库：`https://obsidian.0222999.xyz`。登录入口：`https://auth.obsidian.0222999.xyz`。

## 本地预览

```powershell
npm ci
npx quartz plugin install
npm run site:preview
```

脚本自动读取本机 Obsidian 当前打开的笔记库；也可通过环境变量 `OBSIDIAN_VAULT_PATH` 指定。预览仅监听 `127.0.0.1:8080`，保存笔记后重新构建，刷新网页查看变化。源笔记不被修改，临时内容放在系统临时目录。

图片点击后优先加载可用原图并适配窗口，支持手机双指缩放、单指拖动，以及电脑滚轮缩放、拖动、双击放大、适配按钮及 Esc/空白背景关闭。正文图片按需加载，关系图依赖使用固定版本的本地文件，页面预取在鼠标悬停时触发。

页面使用全宽顶栏，右上角集中放置主题切换、阅读模式和退出登录；电脑端正文居中且最大宽度为 760px，阅读列两侧各保留至少 48px 内边距，目录与大纲位于两侧。平板端内边距缩为 24px；手机端正文随屏幕宽度适配，工具按钮使用图标并保留 44px 点击区域，目录折叠为抽屉。阅读模式隐藏两侧导航，保持相同的正文宽度上限，顶栏仍可操作。

后台运行的预览进程 ID 保存在 `.quartz/preview.pid`，可用以下命令停止：

```powershell
Stop-Process -Id (Get-Content .quartz/preview.pid)
```

## 服务器布局

| 路径                                             | 用途                            |
| ------------------------------------------------ | ------------------------------- |
| `/opt/quartz-auth`                               | Authelia、Redis、账号及会话数据 |
| `/srv/quartz/releases`                           | 静态网站版本                    |
| `/srv/quartz/current`                            | 当前版本链接                    |
| `/etc/nginx/sites-available/quartz-private.conf` | 现有 Nginx 的新增站点           |
| `/usr/local/bin/quartz-activate-release`         | 验证、切换及保留最近三个版本    |

`compose.yaml` 固定镜像 digest，认证服务只绑定服务器回环地址 `127.0.0.1:9091`。Nginx 的服务器级认证保护正文、索引、附件和错误页。密码找回与修改入口关闭，第一版使用账号密码认证。

登录有效期统一为 30 天：普通登录、勾选“记住我”的登录和闲置超时均设置为 `30d`。主动退出登录仍立即撤销会话。配置更新后需要重启 Authelia；已有会话不会自动延长，退出后重新登录可获得新的有效期。

首次安装前，将本目录上传到 `/opt/quartz-auth/deployment`，并准备两个权限为 `0600` 的文件：`/root/quartz-bootstrap/admin-password` 和 `/root/quartz-bootstrap/deploy-key.pub`。随后以 root 运行：

```bash
bash /opt/quartz-auth/deployment/install.sh
```

安装会备份 Nginx 配置，验证 Authelia 配置，申请包含两个域名的证书，在 `nginx -t` 通过后 reload，并删除服务器上的初始明文密码。现有其他站点配置保持原位。

本机初始账号资料保存在 `.quartz/admin-login.txt`，该目录被 Git 忽略。登录账号是 `admin`；密码不会出现在仓库、构建日志或部署脚本中。

## GitHub 自动发布

将 `notes-workflow.yaml` 安装到**私有**笔记仓库的 `.github/workflows/quartz-aliyun.yml`。工作流从笔记仓库读取完整历史，从 `ywainzh/quartz` 的 `v5` 分支读取程序；使用 Node.js 24 构建并执行产物检查，上传后原子切换版本。过期构建会被跳过。

所需 GitHub Actions Secrets：`ALIYUN_DEPLOY_KEY`、`ALIYUN_KNOWN_HOSTS`、`ALIYUN_HOST`。使用专用 `quartz-deploy` 用户，SSH 主机密钥必须来自已验证的本机记录。

也可在推送 Quartz 代码后运行以下工具完成 Secrets 配置及工作流安装：

```powershell
python -m pip install --target .quartz/python PyNaCl
python scripts/configure-actions.py
```

工具只引用 `GH_TOKEN_YWAINZH` 或 `GITHUB_TOKEN_YWAINZH`，检查 token 所属账号与仓库私有状态，不打印或保存 token 值。

日常更新：继续在 Obsidian 编辑，现有 Git 插件每 10 分钟同步到 GitHub，随后触发网站发布。Quartz 代码更新后，在私有笔记仓库手动运行 `Publish private Quartz knowledge base`。

## 检查与回滚

```bash
cd /opt/quartz-auth
docker compose ps
nginx -t
curl -I https://obsidian.0222999.xyz/static/contentIndex.json
curl -I https://auth.obsidian.0222999.xyz/api/health
```

未登录读取索引应返回跳转登录的 `302`，登录服务健康接口应返回 `200`。Certbot 的现有续期机制配合新增 deploy hook 重载 Nginx。

回滚以 `quartz-deploy` 用户执行，版本必须来自 `/srv/quartz/releases`：

```bash
quartz-activate-release <release-id>
```

修改登录密码时，在服务器使用 Authelia 的 `crypto hash generate argon2` 命令生成新哈希，替换 `/opt/quartz-auth/config/users_database.yml` 中 `admin.password`，然后重启 Authelia。不得把明文密码写进版本库。

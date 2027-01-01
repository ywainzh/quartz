# 0.0.3 安全配置

知识库域名使用 Cloudflare 代理、严格回源 TLS、回源客户端证书和专用请求头。登录必须同时通过密码和 TOTP。已发出的分享链接继续有效，服务端逐次检查 IP 封禁与分享期限。

## IP 限制

- 同一 IP 在 15 分钟内第 4 次登录失败封禁 2 小时。
- 密码错误计 1 次失败，TOTP 每 6 次错误计 1 次失败。正确密码不清零计数，完整登录成功才清零。
- 同一 IP 滚动 60 秒内第 61 次分享正文 GET/HEAD 封禁 2 小时，有效和无效分享共同计数。
- 分享附件、样式和图标单独限流，每 IP 每分钟最多 300 次，超额返回 429，不增加永久拉黑次数。
- 登录和分享共用最近 30 天的封禁事件，第 4 次处罚永久拉黑。封禁中请求不追加事件或延长封禁。
- 状态保存在 SQLite，重启或升级后继续生效。临时封禁返回 Retry-After 和 429，永久封禁返回 403。

查看与解除指定 IP（服务器 root 终端）：

    cd /opt/quartz-app
    docker compose exec -T app /app/quartz-backend --data /data --ip-status 203.0.113.10
    docker compose exec -T app /app/quartz-backend --data /data --unban-ip 203.0.113.10

解除同时清除该 IP 的失败、封禁历史和短时访问计数。动态 IP 和共享出口可能共用处罚记录，需按实际地址核对。

## TOTP 与恢复

绑定只能通过服务器端生成的专用 setupKey 加正确管理员密码开始，不能仅凭密码注册新验证器。临时验证请求绑定来源 IP，5 分钟有效。TOTP 采用 SHA-1、6 位、30 秒周期，允许前后一个周期。已使用的验证码周期拒绝重复使用。

首次绑定返回 8 个恢复码，仅显示一次。下载到私人目录保存，不提交 Git。恢复码一次有效，服务端仅保存 SHA-256 摘要。TOTP 密钥使用 AES-GCM 加密保存在数据库，对应 totp.key 位于 /var/lib/quartz-backend，备份时需与数据库一同保留。

准备受保护的绑定文件：

    docker compose exec -T app /app/quartz-backend --data /data --prepare-totp /data/totp-enrollment.json

绑定链接使用 /login#setup=...，fragment 不发送到服务器且页面加载后立即从地址栏移除。setupKey 仅通过本机私人文件交付，不放入日志。页面先验证密码再显示二维码，验证器验证码通过后启用并撤销旧会话。

丢失验证器时先使用恢复码。所有恢复方式丢失时，服务器 root 可重置后重新绑定：

    docker compose exec -T app /app/quartz-backend --data /data --reset-totp

重置撤销 TOTP 和全部登录会话，随后需要再次准备绑定文件。不会重置已有分享链接。

## Cloudflare 与 Nginx

由 deploy/configure-security.py 配置，仅作用于 obsidian.0222999.xyz：

- Request Header Transform 覆盖写入 X-Quartz-Origin 随机值。
- Cache Rule 绕过缓存，保证封禁和撤销逐次校验。
- Configuration Rule 对该主机设置严格回源 TLS。
- Cloudflare 开启 Authenticated Origin Pulls，Nginx 校验官方回源证书。
- Nginx 使用 Cloudflare 官方 IP 列表识别连接与 CF-Connecting-IP，再覆盖发给 Go 的 X-Real-IP。
- Go 只信任 Compose 网络网关 172.28.250.1 和本机回环来源。

执行脚本需要 DNS 编辑、Zone Transform Rules Write、Configuration Rules Write、Cache Rules Write、SSL and Certificates Write，以及读取对应规则所需权限。使用已有 CLOUDFLARE_API_TOKEN，不保存其值。权限不足时先补权限，不能把缺少 Cloudflare 转换规则的 Nginx guard 配置启用，否则所有公开访问会被拒绝。

回源随机值保存在本机库外 quartz-security/origin.json 和服务器 0600 Nginx 配置。发布镜像和 Release 只包含引用路径，不包含真实值。更换密钥要先在两端准备新值并协调切换。

## 升级与回滚

1. 暂停私人工作流自动部署，备份 SQLite（online backup）、share.key、totp.key 和 Nginx。
2. 正式发布测试并编译 0.0.3，构建独立程序与 builder 镜像，校验 Release。
3. 通过受控回环预览完成真实 TOTP 绑定，确认恢复码已保存。
4. 配好 Cloudflare 规则，再开启域名代理，检查请求头和回源 TLS 后启用 Nginx guard。其余站点按自己的配置运行。
5. 用正式镜像切换服务，验证密码正确但无 TOTP 时无法登录，分享有效/失效行为、真实 IP 和图片正常加载，然后恢复自动部署。

回滚需同时恢复匹配的数据库、totp.key、share.key 与 Nginx。0.01 不强制 TOTP，不能仅换回旧镜像并声称二次验证仍有效。安全检查失败时优先恢复可用的匹配配置，记录剩余缺口。

## 分享浏览数与图标

分享正文成功 GET 计一次，HEAD、图片、附件、无效或被封禁请求不增加。数字是访问次数，不是去重访客数。计数绑定当前分享 ID，链接重置后重新计数。

普通笔记、分享、登录和失效页面使用 /_quartz/icon.png 的独立公开图标资源，解决登录状态或相对路径导致的标签图标加载失败。

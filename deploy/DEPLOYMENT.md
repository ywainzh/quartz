# Quartz 0.0.3：Oracle Webhook 部署

网站 https://obsidian.0222999.xyz，源站 oracle_vm / 163.192.25.13（ARM64）。程序仓库 ywainzh/quartz 的默认分支为 main，正式版本 v0.0.3，标题 Release v0.0.3。笔记来自私有仓库 ywainzh/obsidian-vault/main。

## 日常同步

GitHub push → POST /hooks/quartz → durable queue → git fetch → 预安装依赖的 builder 镜像构建 → 校验最新提交与产物 → 原子切换 /srv/quartz/current。

日常不拉取镜像、不安装依赖、不编译 Go、不重启后端。通知验证 HMAC-SHA256；2 秒合并推送；仅一个构建；失败 10/30/120 秒重试；每分钟检查漏送。独立用户 quartz-sync，服务监听 127.0.0.1:8093。构建限制 2 核、1536 MiB、300 秒且 network=none。

## 目录与运维

- /opt/quartz-app：root 管理的 Compose、image.current、builder.current、同步脚本。
- /var/lib/quartz-sync：私有 Git checkout、持久队列 state.json、待发布 build/。
- /srv/quartz：releases/ 与相对 current 链接，后端只读挂载整个父目录。
- /var/lib/quartz-backend：SQLite、WAL、share.key、totp.key，权限 0700/0600，UID 10001。
- /etc/quartz-sync：只读部署密钥、Webhook secret、SSH known_hosts；不入 Git。

查看：systemctl status quartz-sync；journalctl -u quartz-sync；curl http://127.0.0.1:8093/status；curl http://127.0.0.1:8090/api/version。

## 程序发布

release-personal.yaml 为 AMD64/ARM64 构建 backend 和 builder 两个匹配镜像，发布程序包、镜像 digest 清单和 SHA256SUMS。程序镜像无笔记。推送版本标签只发布产物，手动 workflow_dispatch deploy=true 才通过受限 quartz-program-deploy 脚本激活。

原私人笔记 quartz-aliyun.yml 已改为仅手动验证/应急通知；synchronize=true 可发送签名同步请求，不创建镜像。新的程序发布后更新该验证工作流的 ref 到对应正式标签。

升级脚本暂停同步，构建匹配笔记、切换后端并验证，再发布笔记；错误恢复后端、builder 和笔记指针。日常笔记回滚仅切 current 链接，无需重启。保留当前与前两版，清理至少等待 5 分钟让已有请求结束；仅继承前两版自己的带摘要 JS/CSS，删除的笔记及附件不继承。

## 迁移与数据恢复

先预部署与测试，再暂停阿里云写入，停止旧容器并复制完整数据；保持同一 origin、数据库及两个密钥，保留现有会话、TOTP 与分享。Cloudflare 仅更改本域名 A 记录源站，保留 proxy 与源站 TLS 保护。阿里云旧容器和迁移加密备份保留 7 天后按专属路径清理。

若迁移后回滚，先停止 Oracle 写入并复制最新数据回阿里云，再恢复原容器和 DNS。不得直接启动旧快照并丢失迁移后的数据。

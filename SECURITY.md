# 安全策略

简体中文 | [English](SECURITY.en.md)

## 支持的版本

只对**最新 release** 提供安全修复。报告前请先用 `neu version` 确认版本，并升级到 [Releases](https://github.com/kanson1996/neutrino/releases/latest) 的最新版本；如果问题在最新版已经修复，旧版本不再单独处理。

## 报告漏洞

**请不要开 public issue**，也不要在讨论区贴利用细节。请通过以下任一私密渠道报告：

- [GitHub Security Advisories](https://github.com/kanson1996/neutrino/security/advisories/new)（本仓库 **Settings → Security → Advisories**）——推荐；
- 在 GitHub 上私信维护者 [@kanson1996](https://github.com/kanson1996)。

报告里请包含：受影响的版本 / commit、运行平台、复现步骤、影响范围，以及（如果方便）修复建议。我们会在确认后尽快回复，并和你协商披露时间。

## 威胁模型

- **公网 hub ≈ 公网 SSH 入口**：hub 握着所有 node 的控制通道，能开终端、发 prompt、按键。它被打穿，等于所有机器都被打穿。
- **node 以你的 Unix 用户运行**：终端继承该用户的全部权限（包括 sudo），默认可访问 `$HOME`；能操作 hub 的人就能在你账号下执行命令。
- **hub 只存元数据**：transcript、代码和产物都留在 node 上；hub 里是节点、会话、通知、日报、推送订阅等元数据，以及由 Claude 生成并保存在 hub 的日报正文。
- **Web Push 走浏览器推送服务**：载荷会经过 Apple / Google / Mozilla 的推送服务。默认通知正文是固定状态文案，不发送 Claude 回复、代码或文件路径；开启 `notify_include_summary` 后，正文可能包含 Claude 的总结或 hook 消息，并会经过这些第三方服务（以及配置的 Bark 服务器）。通知标题仍包含节点名和会话标题。
- **无多租户、无团队共享**：没有租户隔离，也没有按用户 / 项目的权限划分；多人请各自部署实例。

## 加固清单

- 始终用 HTTPS：内置 autocert，或放在 Caddy / Nginx 后面；Web Push 也要求安全上下文。
- 放在反向代理后面时，把反代地址配置到 `trusted_proxies`，否则登录限流只能看到反代 IP；不要把来自任意来源的 `X-Forwarded-For` 当作客户端 IP。
- 用强密码（`neu hub passwd` 可改），不要复用其他站点的密码。改密会同时轮换 cookie secret；重启 `neu hub serve` 后，所有已登录设备立即退出。
- 优先只放在 Tailscale / 内网 / 公司 VPN 后，不要直接把 `0.0.0.0:8787` 暴露到公网。
- 用 `node join --roots` 收紧可访问目录，不要默认放开整个 `$HOME`。
- 共享服务器上一人一个 Unix 账号、一个 node；共用登录就没有会话隔离。
- Claude 的权限确认永远手动点；不要为了省事开 `bypassPermissions`（除非是一次性隔离环境）。
- hub / node 配置里有 Argon2id 哈希、cookie secret、VAPID 私钥和 token，保持 0600 权限，不要提交或贴给别人。
- 及时升级：`neu update` 或 PWA 的「版本与升级」。

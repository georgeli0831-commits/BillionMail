# 生产 MCP：SSH 强制命令 + Unix socket（只读）

2026-12-01。**源码和离线测试，未部署、未改宿主。** 宿主步骤由 root 按本文执行，另行批准。

## 路径

```text
Mac 桌面客户端（Claude / Codex，各自一把 SSH key、一个 agent token）
  → Node stdio（mcp/，SshCoreClient，固定 argv 调 /usr/bin/ssh，末尾命令 okwhip-mcp-v1）
  → sshd（22，key-only）→ 用户 okwhip-mcp（密码锁定，/bin/sh，无 docker 组、无 sudo）
  → authorized_keys: restrict,command="/usr/local/libexec/okwhip-mcp-relay <client>"
  → relay（Python，-I）→ /run/okwhip-mcp/agent.sock（宿主目录挂进 core）
  → core Go agent API（生产不开任何 TCP 监听）
```

host nft、guard、域名、Tunnel、Access 都不变；没有公网 agent 路径。

## 契约 v1

- **marker：** SSH 末尾只能是 `okwhip-mcp-v1`，relay 要求 `SSH_ORIGINAL_COMMAND` 完全相等。客户端身份只来自 authorized_keys 的 argv（`claude-remote` / `codex-remote`）。
- **stdin：** 严格 JSON，最多 80 KiB，不接受重复键、未知键、NaN/Infinity。
  - `{"version":1,"operation":"catalog","authorization":"Bearer bmcp_<43>"}`
  - `{"version":1,"operation":"call","authorization":"…","tool":"^[a-z][a-z0-9_]{0,63}$","arguments":{…≤64 KiB}}`
- **relay 自己构造：** 方法和路径（只有 catalog GET、call POST）、`Host: okwhip-mcp`、`X-Okwhip-Remote-Client: <argv>`。调用方不能提交 header、URL 或原始 HTTP。8 秒总超时，不重试。
- **stdout：** 拿到任何 HTTP 响应时一行 `{"version":1,"status":<int>,"body":<Go JSON 原文>}`，退出码 0；body ≤ 16 MiB。本地失败时 stdout 为空，stderr 一行固定文字，退出码 64（请求被拒）或 69（不可用）。

## Go 端的门（每个请求）

1. Host 等于 `okwhip-mcp`，无 Origin，恰好一个 `X-Okwhip-Remote-Client` 且是远程客户端。
2. agent token 有效、未撤销、未过期，账号有 agent 角色。
3. token 的客户端等于 relay 声明的客户端；scope 全在只读清单内；`expires_at - created_at ≤ 7 天`。
4. 每次工具调用仍按原 authz 复核 scope；写工具返回 FORBIDDEN 并审计。

**只读清单（封闭，按已启用能力求交集）：** suppression_check、get_task_overview、get_api_overview_stats、get_task_send_count_summary、get_mail_health_summary、sourcing_strategies_list/get、sourcing_companies_list/get、sourcing_search_get/results/provider_status/discovery_get、sourcing_ai_get/result/metadata。WhatsApp 读取和 local search 不在内。

启用 U3 后，管理员可在签发时为每个客户端单独勾选 `get_mail_health_summary`。默认不勾选，已有令牌的授权范围保持原样。该工具只接受空对象 `{}`，按通道和发件邮箱读取今日用量与限额、近七天退信、退订、回复和暂停原因。它不提供收件人、邮件正文或凭据，也不能恢复发送。关闭 U3 后即使令牌仍有效也无法调用该工具。

`rows` 中 `mailbox` 为空串表示该通道的合计。`bounce_pct_7d` 和 `unsubscribe_pct_7d` 以近七天服务商接受的邮件数为分母，返回百分数并保留最多两位小数。没有发送记录时返回 `null`。未配置服务商反馈时，`feedback_ready` 为 `false`，已记录的事件可能不完整。

**委托只读（AI 任务）：** sourcing_ai_get/result 原本只允许读同一 MCP 客户端建的任务，业主在后台建的任务（principal channel=ui、无 client）读不到。现加一条只给这两个读动作的分支（`authz.DelegatedOwnerRead`）：当前 token 有效未撤销未过期、`okwhip_agent_owner_audit` 里 action=issue 且 token_id 等于当前 token 的那一行的 actor_id 恰好等于任务的业主账号、该业主仍是可签发 token 的有效 admin，三者都满足才可读。其他业主的后台任务、其他 MCP 客户端的任务仍拒绝；cancel 不走这条分支；查库出错即拒绝；无迁移。策略/公司列表与详情、search get/results/discovery_get 本来就能读后台数据（独立审查已核）。

**签发：** 生产模式只能签发两个远程客户端；它们只能取只读 scope，有效期固定 7 天。

**UI metadata：** 生产返回四键 `{clients, agent_address:"unix:/run/okwhip-mcp/agent.sock", available_scopes, profile:"production-ssh-readonly"}`，本地仍是原三键。

## 生产配置

- runtime.env：`BILLIONMAIL_OKWHIP_MCP_ENABLED=true`、`BILLIONMAIL_OKWHIP_MCP_MODE=remote-readonly`、`BILLIONMAIL_OKWHIP_U1_ENABLED=true`。缺任何一项，或只设一部分，launcher 和 core_entry 都拒绝；不设则为关闭。
- compose：core 多一个可写 bind，`/run/okwhip-mcp`，`create_host_path: false`。validate 拒绝任何其他可写 bind，也拒绝把这个目录挂给别的服务。
- launcher 每次都校验宿主目录：真实目录、root:okwhip-mcp、2750（组只有 rx，不能删除或替换 socket）。所以本版本上线前必须先装好 tmpfiles（即使 MCP 关闭）。
- Go 启动时再校验一次：目录归属和权限；只删除自己留下的旧 socket；新建 socket 必须是 0660，并通过 setgid 继承组（不需要 CAP_CHOWN）。

## 宿主文件（`deploy/production/mcp/`）

| 文件 | 安装位置 |
| --- | --- |
| `okwhip-mcp-relay` | `/usr/local/libexec/okwhip-mcp-relay`，root 0755 |
| `okwhip-mcp.tmpfiles.conf` | `/etc/tmpfiles.d/okwhip-mcp.conf`，然后 `systemd-tmpfiles --create` |
| `okwhip-mcp.sshd.conf` | `/etc/ssh/sshd_config.d/60-okwhip-mcp.conf`；有 AllowUsers 时加上 okwhip-mcp；`sshd -t` 后 reload |
| `authorized_keys.example` | `/var/lib/okwhip-mcp/.ssh/authorized_keys`，root:root 0644（home 和 .ssh 也是 root 0755） |

用户：`useradd --system --home-dir /var/lib/okwhip-mcp --shell /bin/sh okwhip-mcp` 然后 `passwd -l okwhip-mcp`。不要用 nologin，否则强制命令无法执行。

## 验收（宿主实测，逐项记录）

- 两个客户端各自：tools/list 只出现只读清单；调用一个只读工具成功；审计里 client 和 token id 对得上。
- 拒写：suppression_add 返回 FORBIDDEN；签发写 scope 或非 7 天被拒。
- 越权：Claude 的 key 配 Codex 的 token 被拒；本地 full token 被拒；marker 不符、带参数的命令、请求 PTY、端口转发都被 sshd 或 relay 拒绝；`ssh okwhip-mcp@host` 拿不到 shell。
- 撤销：后台撤销一个 token 后该客户端立即 UNAUTHORIZED，另一个不受影响；删掉 authorized_keys 中一行后该 key 无法登录。
- 生命周期：重启后 tmpfiles 先于 docker 重建目录；core 重建 socket，权限 0660、属组 okwhip-mcp。

## 证据级别

本 PR 只有 L4：Go 测试（真实 PG、真实 Unix socket、真实 relay 端到端）和 Python 离线测试。宿主和两个桌面客户端的实测需要另行记录，不能用本 PR 的测试代替。

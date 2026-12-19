# 生产控制台 profile（production-v1）

2026-11-30。**只有源码和离线测试，没有部署，没有创建任何 Cloudflare 对象或凭据。** 实际上线前要经 root 和独立审查员交叉复审，Cloudflare 对象、凭据和主机操作另行批准。本 profile 与 `deploy/console`、`deploy/local-ai` 相互独立，不改动已验收的本地 profile（broker 代码只读挂载复用）。

## 登录方式（不变）

沿用已合并的统一登录（[UNIFIED-LOGIN](../../docs/okwhip/UNIFIED-LOGIN.md)）：账号或邮箱加密码、Google、Cloudflare Access 三个入口，都进入同一账号和同一会话，不需要重复登录。

- 整个控制台主机名只经 Tunnel 访问，源站没有公网入口，宿主不发布任何端口。
- Access 只保护 `/api/okwhip/auth/cf/login` 和 `/api/okwhip/auth/cf/bind` 两条路径。密码登录直接可用；点 Google 或 Access 时只走所选的身份链。
- API 仍用原版 JWT。connector 不做 Access 校验（不设 `access.required`），Access 断言由 core 自己按 team、AUD 和签名校验。`check_remote.py` 会拒绝覆盖整个主机或其他路径的 Access 应用，因为那样会把密码入口挡在 Access 后面。

## 拓扑

```text
浏览器 → Cloudflare 边缘（console 主机名；两条登录路径另有 Access）
       → Tunnel（http2，TCP 7844）→ cloudflared（connector-guard 命名空间，uid 65532）
       → https://172.29.252.12:443（验证源站证书：originServerName=console 主机名，caPool=内部 CA）
       → core（core-guard 命名空间）→ Redis 6379 / broker 8088；PostgreSQL 只走 Unix socket
broker（broker-guard 命名空间）→ 公网 TCP 443（协议白名单由 broker 代码执行）+ 一个固定 DNS 解析器
```

| 角色 | 入站 | 出站 |
| --- | --- | --- |
| core | 只接受 connector 到 443 的连接 | 只到 Redis 6379 和 broker 8088；没有 DNS、没有公网、没有 SMTP |
| broker | 只接受 core 到 8088 的连接 | 只到非内网地址的 TCP 443 和固定解析器的 53 端口。启用阿里邮箱后另允许经核准的 IPv4 到对应的 465 或 993 |
| connector | 只接受回包 | 只到 core:443、经审核的 Cloudflare 边缘地址的 TCP 7844，以及固定解析器的 53 端口 |

三个 guard 各自只改自己容器命名空间的 nftables（`guard/rules.py`），不动宿主防火墙。阿里邮箱出口限制见[宿主规则](host/README.md)，默认只供连接验证与手动同步。启用 [Amanda 直发](../../docs/okwhip/AMANDA-DEPLOY.md)需另行批准。core 带 `BILLIONMAIL_MAIL_DELIVERY_ENABLED=false`（通用 SMTP 关闭）和 `BILLIONMAIL_MAIL_HTTPS_PERMITTED=true`（仅允许业主在后台自行开启 HTTPS 邮件服务，默认未开，见 [MAIL-HTTPS-PROVIDER](../../docs/okwhip/MAIL-HTTPS-PROVIDER.md)），也没有邮件容器、队列或 Docker socket。MCP 只允许远程只读模式（SSH 强制命令 + Unix socket，见 [MCP-REMOTE-SSH](../../docs/okwhip/MCP-REMOTE-SSH.md)），默认关闭。

## 源站必须的修正：可信代理

公开后，GoFrame 的 `GetClientIp` 会信任访客自己发来的 `X-Forwarded-For` 等头，登录失败计数（`USER_LOGIN_RETRIES:<ip>`）和 IP 白名单就能被绕过。新增的中间件 `core/internal/controller/middleware/trusted_proxy.go` 在所有处理之前执行：

- 只有来源地址等于 `BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS`（connector 的两个内网地址）时，才把 `Cf-Connecting-Ip` 写成客户端地址；
- 其他来源的六种客户端地址头和 `Cf-Connecting-Ip` 一律删除，回退到套接字地址；
- 未设置该变量时什么都不做，本地 profile 行为不变。

功能版原先的全局 Host/Origin 钩子只允许回环地址加 http（本地 4361 UI）。生产必须显式设 `BILLIONMAIL_OKWHIP_DEPLOY_PROFILE=production-v1`，钩子才会改用 `console_origin.go` 的规则：

- 来源必须是 connector 的确切地址；
- Host 必须是控制台主机名（可带 `:443`）；
- Origin 必须为空或正好是 `https://<控制台主机名>`。

容器内健康检查只能是回环来源、`127.0.0.1:80`、不带 Origin。这个变量缺失、写错，或公开地址、connector 名单不完整时，core 拒绝启动，不会退回到宽松规则。未设置时，本地 profile 仍是原来的严格回环规则。

core 镜像必须带 `org.okwhip.core.trusted-proxy=v1` 标签（已加到 `Dockerfiles/local-ai-core/Dockerfile`），否则启动器拒绝。

## 业主放置的文件（全部不进仓库，脚本不生成、不打印）

`launch.py init` 只生成内部随机材料：数据库和 Redis 密码、broker 令牌、主密钥。管理员密码不由脚本生成，也不写进 `runtime.env`。其余文件由业主放进状态目录：

| 路径 | 内容 | 要求 |
| --- | --- | --- |
| `tunnel-token` | Tunnel 令牌 | 属主 65532，权限 0400 |
| `origin-ca.pem` | 签发源站证书的内部 CA 公钥证书 | 0444 |
| `origin-tls/cert.pem`、`origin-tls/key.pem` | 源站证书和私钥，SAN 覆盖 console 主机名 | 0444 / 0600 |
| `sso/google-client-secret` | Google 客户端密钥（可选） | 0600 |
| `admin/initial-password` | 首个管理员的密码，业主原密码原样写入，只去掉末尾一个换行 | 0600，1–72 字节、单行 |

`validate` 会离线做一次 TLS 握手，证明证书与私钥匹配、链到 `origin-ca.pem`、名字等于 console 主机名，三项缺一即拒绝。

`runtime.env` 里留有 `REPLACE_` 占位，需逐项审核后填写：五个镜像 digest、`RESOLVER_IPV4`、`EDGE_IPV4`（可选 `EDGE_IPV6`）。边缘地址必须是当天 Cloudflare 文档核对过的公网地址或 /24（IPv6 /48）以内的前缀，最多 64 项。Google 与 Access 各自可选，但填了就必须成对填全。允许登录的邮箱只写在 Access 策略和后台绑定里，不写进本仓库。

生产默认关闭新退订链接的签发。启用时，在私有 `runtime.env` 设置 `BILLIONMAIL_OKWHIP_U2_ENABLED=true` 和 `BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN`。后者必须等于已验证的控制台 HTTPS origin，U1 和 BM4 需要启用。启用前按 [退订运行手册](../../docs/okwhip/U2-RUNBOOK.md) 验证收件人在无需登录的情况下能使用退订路径，并核对实际投递邮件的 DKIM 签名。停用签发时保留 origin 和已发链接的接收服务。

## 管理员账号

管理员用户名写在 `runtime.env` 的 `ADMIN_USERNAME`，可以是业主原来的账号名（不含空白、`=`、`#`、引号、`$`、反斜杠）。管理员密码只放在 `admin/initial-password`，不限字符类型，长度不超过 bcrypt 的 72 字节。启动器只检查权限和大小，不读取内容；仓库、PR 和日志里都不出现密码。数据库、Redis 随机密码的格式限制不适用于它。

- 新库：core 只在 account 表为空时读这个文件，建立该用户名和密码的管理员。之后可以删掉文件。
- 导入原有数据库（原账号、原密码哈希）：生产固定 `BILLIONMAIL_OKWHIP_BM4_ENABLED=true`，初始化不会改写已有管理员；原版旧路径每次启动都会用环境值覆盖管理员密码，生产不走那条路径。导入时不需要这个文件。如果库是空的又没有文件，core 拒绝启动，不会生成默认管理员。数据库导入本身是单独的步骤，不在本 PR 内。

## 命令

```sh
python3 deploy/production/launch.py init /absolute/state repository@sha256:CORE console.example.com
python3 deploy/production/launch.py validate /absolute/state
python3 deploy/production/launch.py up /absolute/state      # 需另行批准
python3 deploy/production/launch.py status|stop /absolute/state
python3 deploy/production/check_remote.py /absolute/state tunnel.json access.json
```

`check_remote.py` 不调用 Cloudflare，只检查 root 用只读 API 导出的两份 JSON：

- Tunnel 远端配置只能有两条规则：console 主机名到 `https://<core>:443`（`originServerName`、`caPool` 固定，不允许 `noTLSVerify`、代理、`access` 块），以及 `http_status:404`；`warp-routing` 关闭。
- 覆盖该主机名的 Access 应用只能有一个，范围正好是两条登录路径，AUD 与 core 配置一致。

stop 只停自有容器，不删卷、网络和密钥。没有删除数据的命令。

## 部署前仍需核对（本 PR 无法离线证明）

1. 所选 cloudflared 镜像版本 ≥ 2025.4.0（`--token-file` 需要），以及 `cloudflared tunnel --metrics 127.0.0.1:20241 ready` 健康检查在该镜像上可用。版本不对会启动失败，不会放宽网络。
2. 当天的 Cloudflare Tunnel 边缘地址与解析器选择。
3. 在一台合成主机上验证三个 guard 的放行和拒绝计数，与 `qa/local-ai-runtime/network_stub.py` 同一方法。
4. 真实 Google 与 Access 登录、绑定的正例和负例，由业主操作；夹具通过不算真实验收。

## 测试

```sh
python3 -I -m unittest discover -s qa/production-profile -p 'test_*.py' -v
(cd core && go test ./internal/controller/middleware/ -run 'TrustedProx|NormalizeClient')
```

覆盖：渲染真实 compose 后的 32 种篡改（发布端口、共享错误命名空间、开 MCP、开发信、改 cloudflared 用户或协议、给 connector 环境变量、启动 broker UI、改解析器、放宽边缘地址等）全部被拒；运行环境的不安全值被拒；属主和权限检查；源站证书握手的正负例；三种角色规则的 `nft -c` 语法检查，且没有 SMTP 端口、core 没有 443 和 DNS 出站；远端 Tunnel 和 Access 配置的正负例。

# 控制台 Tunnel + Access 方案（待审核）

2026-11-30。对应 Claude 讨论串 276。**设计稿，未创建 Tunnel、Access 应用、DNS 或凭据，未部署。** 基线 `okwhip/main` 的 `2a912048`；已验收的 core/guard/PG/Redis 与禁发策略不因本文改变。遵守 [通用配置规范](GENERIC-CONFIG.md)：当前仅 okwhip，每个未来业务独立实例。

## 1. 目标与身份

- 唯一拟发布地址：`console.okwhipwholesale.com`，全路径受保护；不发布源站 IP 的 80/443，不改根 MX、官网路由、其他业务或 zelmo。
- Access 仅放行一个经业主确认的完整邮箱地址 `OWNER_EMAIL`，不使用邮箱域后缀、Everyone、Bypass、公共 service token 或额外成员。本文不猜测哪个历史邮箱应成为管理员。正式创建前在受限执行清单填写并复核，公开收据打码。
- 推荐应用和允许策略均设 1 小时会话；不修改账号级全局会话。采用既有 IdP 时保留其 MFA；若选邮箱 OTP，明确它依赖该邮箱安全，不声称 OTP 自带独立第二因子。
- Access 登录后仍需原版 BillionMail 管理员登录。它不是多租户权限，也不自动给 Claude、Codex 或 MCP 发长期访问凭据。

## 2. 与现有隔离 profile 的差异（不能直接拼接上线）

现有 `deploy/console/compose.yaml` **没有 cloudflared、无发布端口，启动器拒绝 overlay**；guard 仅允许 Redis 请求和 80 端口 HTTP 回复。不能拿此方案加一行服务便声称可用。

新提交须单独提供被启动器识别的严格 profile、固定 amd64 镜像 digest、入口白名单和验收。拟采用：

```text
浏览器 → Cloudflare Access → Tunnel
                             ↓
                    独立 cloudflared namespace
                             ↓ 仅指定 core 地址:443，验证原站证书
                    core/guard namespace → 精确 Redis:6379
                             ↓ Unix socket
                      无 IP 网络的 PostgreSQL
```

1. cloudflared 不共享 core/guard namespace，无 Docker socket、NET_ADMIN/RAW、宿主网络或宿主端口，配置/凭据只读，根目录只读。网络规则由独立 connector guard 管理；业务容器不能改规则。
2. connector 是唯一新增的外联方。候选使用 `http2` 的 TCP 7844，目的为实施日再次核对的官方 Tunnel 地址集合；不开通任意目标的 7844。若改 QUIC，UDP 7844 及对应正负例另审。
3. Access JWT 验证还需要到**本应用 team 域名**的 HTTPS 443。DNS/SRV 解析也须设计受限解析路径。不能用“Tunnel 只需7844”漏掉这些依赖，更不能为了正常启动给 core 或 connector 放通任意 DNS/443。固定IP/域名集合、解析刷新失败时的拒绝行为、证书轮换和实际目标须纳入下一份可执行网络方案；目前尚未实现、是发布阻断项。
4. core guard 只给确切 connector IPv4/IPv6 到 core:443 的新连接及其回复增加例外；保留精确 Redis 及必要 ND。其他入站、core 主动出站与转发仍默认拒绝。connector 不得访问 Redis、PG、宿主网关、SSH、其他 core 端口或业务网络。
5. host INPUT 对容器 bridge 来源的拒绝先于 SSH 放行；host FORWARD 对已批准的 connector 目的/端口及回复之外默认拒绝。连接建立回复不能成为邮件组件的通用出站例外。
6. 保留 `BILLIONMAIL_MAIL_DELIVERY_ENABLED="false"`。无 Postfix/Dovecot/Rspamd/Roundcube、无邮件队列卷。AI、Brave/网页抓取、WhatsApp 提供方不借此获得外网能力。

官方当前列出的区域/端点会变化。实施时保存文档日期、精确目标、实测解析和策略哈希；本稿不复制一个可能过期的通用 Cloudflare IP 段冒充最小权限。

## 3. 身份校验与 TLS

先建立 Access 应用和限制策略，再发布唯一 Tunnel 路由。connector 侧必须开启 **Protect with Access**，固定 `required=true`、正确 team 和本应用 AUD。只看见 Access 登录页或 connector Healthy 不构成通过。

拟采用远程管理 Tunnel；以下是需在已保存远程配置中读回的**字段示意**，不是可执行本地 YAML。远程管理 Tunnel 不会读取本地 ingress YAML 来替代远端配置：

```yaml
ingress:
  - hostname: console.okwhipwholesale.com
    service: https://<verified-core-ip>:443
    originRequest:
      originServerName: console.okwhipwholesale.com
      caPool: /etc/cloudflared/console-origin-ca.pem
      noTLSVerify: false
      access:
        required: true
        teamName: <verified-team>
        audTag: [<this-application-aud>]
  - service: http_status:404
```

core 离线生成证书或专用内部 CA 的 SAN 必须覆盖 `originServerName`；只把公有 CA/信任证书挂给 connector，不共享 core 私钥。错误 CA、名字不符、过期证书均须拒绝。不得以 `noTLSVerify=true`、浏览器跳过警告或 HTTP 回退解决证书错误。所有路径使用同一 hostname 保护；不另开低保护别名、path 例外或 TCP ingress。

Tunnel 凭据只在目标受限文件/secret 中保存，执行包不打印 token、Cookie、Access JWT、管理员密码、Cloudflare API token 或完整 Env。固定 cloudflared 版本/digest，禁自动更新；更新另走审核。仅为本 Tunnel/应用/zone 授权所需权限，不申请其他品牌域名权限。

## 4. 实施顺序与回退

1. CloudCone 救援实际登录恢复；主机补丁、重启、持久化防火墙与合成网络验收通过。此步骤当前等待官方，本文不批准执行。
2. 核定 OWNER_EMAIL、team/AUD、hostname 是否占用、独立 Tunnel 名/ID、connector 镜像 digest 与源站信任，记录变更前该 hostname 的 DNS/Access/Tunnel 状态。若占用或属于他人配置，停止并交审，不覆盖。
3. 用全新合成本地 profile 完成第5节；严格启动器的 schema/hash/nonce 清理规则同步接受审查。不得修改旧验收收据或把 overlay 带入原启动器。
4. Access 应用+单邮箱策略先创建并读回；connector 源站 JWT 拒绝验证通过后，才添加唯一 hostname 路由和对应 DNS。全过程不开放主机入站80/443。
5. 业主完成正例登录，再核对其他邮箱、匿名/伪造/过期 token 的负例。检查访问日志仅有必要元数据，公开收据脱敏。
6. 出错时先停 connector/撤除本次唯一路由，原 core 保持隔离禁发。仅恢复本次确有变更的 DNS/Access 对象；不删除复用对象、不改官网或其他业务。保留事务日志和旧版本，用原始ID核对，不按模糊名字清理。

## 5. 最小验收矩阵（目前未执行）

| 对象 | 必须有的证据 |
| --- | --- |
| 身份 | 允许邮箱真实登录；另一邮箱/匿名拒绝；BillionMail 二次登录仍在。 |
| 源站 JWT | 无 token、伪造签名、错误 AUD/team、过期 token 不达 core；有效本应用 token 为正例。不能只伪造一个 Header 名称。 |
| 旁路 | 源IP80/443不可达，无 host ports；未知 hostname、其他路径/编码路径/别名不能绕过；catch-all404。 |
| TLS | 正确信任+SAN可通；错误CA/SAN/过期拒绝；无 noTLSVerify、无明文回退。 |
| connector | 已审核Cloudflare端点/7844、team-JWT443与受限解析各有正例；双栈25/465/587/2525/443/高端口、非白名单、宿主网关、Redis、PG均有拒绝计数及先通后拒的合成对照。 |
| core | 无新增主动外联；请求/回复仅确切connector:443；14项既有隔离矩阵及9个禁用API继续通过。 |
| 生命周期 | guard不健康时connector/core不启动；停止guard后无默认网络回退；重启后规则先于应用；自动清理只删除自有nonce资源。 |
| 业务 | 原版中文侧栏、OK Whip Logo、返回后台、WhatsApp顶部入口、导入/AI页面、原版编辑器在Access后可达，无白屏。隔离提示清楚。 |

## 6. 官方依据（2026-11-30读取）

- [Self-hosted Access：先建限制策略，再发布路由，验证源站 token](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/self-hosted-public-app/)
- [Identity-gated edge：connector侧team/AUD校验与远程配置读回](https://developers.cloudflare.com/reference-architecture/design-guides/identity-gated-edge/)
- [Tunnel firewall：7844、受限目的及JWT的443依赖](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/configure-tunnels/tunnel-with-firewall/)
- [Origin parameters：Access required/teamName/audTag及TLS参数](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/configure-tunnels/origin-parameters/)
- [HTTPS origin：私有CA和SAN，保持证书校验](https://developers.cloudflare.com/tunnel/troubleshooting/https-origins/)
- [Access session management](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/session-management/)

结论：本稿可审核，不是已实现的 Tunnel profile 或已上线地址。网络依赖、固定镜像、精确身份、端到端正负例不齐时，继续保留当前禁发隔离控制台。

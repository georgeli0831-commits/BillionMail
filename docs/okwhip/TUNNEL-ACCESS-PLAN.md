# 控制台 Tunnel + Access 方案（待审核）

2026-11-30 修订。**设计稿，未创建 Tunnel、Access 应用、DNS 或凭据，未部署。** 可执行的 profile 见 [deploy/production](../../deploy/production/README.md)。已验收的 core/guard/PG/Redis 与禁发策略不因本文改变。遵守 [通用配置规范](GENERIC-CONFIG.md)：当前仅 okwhip，每个未来业务独立实例。

> 修订说明：初稿主张“整个主机放在 Access 后面，再登录 BillionMail”。这与业主确定的三入口统一登录冲突，已按 [UNIFIED-LOGIN](UNIFIED-LOGIN.md) 改为“整机走 Tunnel，Access 只保护两条登录路径”。冲突与取舍见第 1 节。

## 1. 目标与身份

- 唯一拟发布地址：`console.okwhipwholesale.com`。只经 Tunnel 到达，不发布源站 IP 的 80/443，不改根 MX、官网路由、其他业务或 zelmo。
- 三个入口进入同一账号和同一会话，不重复登录：账号或邮箱加密码、Google、Cloudflare Access。
- Access 只保护 `/api/okwhip/auth/cf/login` 和 `/api/okwhip/auth/cf/bind`。策略只放行经业主确认的完整邮箱，不用邮箱域后缀、Everyone、Bypass、公共 service token。邮箱是私密运营配置，只写在 Access 策略和后台绑定里，不进公开源码或 PR。会话 1 小时，不改账号级全局设置。
- Access 断言只用于“用已绑定的 Access 身份登录”，由 core 按 team、AUD、签名校验后签发原版 JWT；不会自动给 Claude、Codex 或 MCP 长期凭据。

### 为什么不把整个主机放在 Access 后面

| 整机 Access 的做法 | 与业主要求的冲突 |
| --- | --- |
| 先过 Access 再输密码 | 密码入口不再能直接用，而且要登录两次 |
| 保留应用内 Google | Google 用户还得先过 Access，等于取消了独立的 Google 入口 |
| Access 后直接免密进入 | 需要另写一套信任 Access 头的会话，与“Access 只是三个入口之一”不符 |

两条路径方案放弃的是“边缘先挡一层”。补偿措施：源站只经 Tunnel，宿主无端口；登录失败计数改为只信 connector 转来的 `Cf-Connecting-Ip`（可信代理中间件，访客伪造的转发头一律删除）；原版验证码与 5 次/300 秒封禁照旧；Access 和 Google 都要求事先显式绑定。若以后认为必须整机 Access，需要先由业主改登录要求，不能在部署里直接改。

## 2. 网络与容器

```text
浏览器 → Cloudflare 边缘 → Tunnel（http2，TCP 7844）
       → cloudflared（独立 connector-guard 命名空间，非 root）
       → 仅 core:443，验证源站证书
core（core-guard 命名空间）→ 精确 Redis:6379、broker:8088；PostgreSQL 只走 Unix socket
broker（broker-guard 命名空间）→ 公网 TCP 443 + 固定解析器
```

1. cloudflared 不共享 core 命名空间，无 Docker socket、NET_ADMIN/RAW、宿主网络或端口，根目录只读，令牌是只读挂载的文件（`--token-file`），不进环境变量。
2. connector 只能出站到经审核的 Cloudflare 边缘地址的 TCP 7844 和一个固定解析器的 53 端口。connector 不做 Access 校验，因此**不需要**到 team 域名的 443；初稿的这项阻断已消除。
3. Access 证书（`<team>.cloudflareaccess.com/cdn-cgi/access/certs`）由 core 经 broker 的 `auth` 用途获取，core 自身仍没有任何公网、DNS 或 SMTP 出站。
4. core guard 只放行 connector 两个确切地址到 core:443 的新连接及回包、Redis 和 broker；其他入站、出站、转发默认拒绝。connector 不能访问 Redis、PG、宿主网关或其他 core 端口。
5. broker 仍是唯一的通用外联方，只到非内网地址的 TCP 443；具体协议、主机、方法由 broker 代码白名单执行。
6. 保留 `BILLIONMAIL_MAIL_DELIVERY_ENABLED="false"`。无 Postfix/Dovecot/Rspamd/Roundcube、无邮件队列卷，三种角色都没有 25/465/587/2525 出站。

Cloudflare 边缘地址会变化。实施当天核对官方列表后填 `EDGE_IPV4`/`EDGE_IPV6`，启动器只接受公网地址或不宽于 /24（IPv6 /48）的前缀。

## 3. Tunnel 远端配置与 TLS

远程管理 Tunnel，读回的配置必须正好是：

```yaml
ingress:
  - hostname: console.okwhipwholesale.com
    service: https://172.29.252.12:443
    originRequest:
      originServerName: console.okwhipwholesale.com
      caPool: /etc/cloudflared/origin-ca.pem
  - service: http_status:404
```

不设 `access` 块、`noTLSVerify`、代理或 path 规则，`warp-routing` 关闭。`deploy/production/check_remote.py` 对 root 只读导出的 Tunnel 配置和 Access 应用列表做离线检查。

源站证书由内部 CA 离线签发，SAN 覆盖 console 主机名；connector 只拿 CA 公钥证书，不拿 core 私钥。启动器在启动前离线做一次握手，错误 CA、名字不符或私钥不匹配都拒绝。不得以 `noTLSVerify=true` 或 HTTP 回退解决证书错误。不另开低保护别名或 TCP ingress。

令牌、Cookie、Access JWT、管理员密码、Cloudflare API token 都不打印。cloudflared 固定 digest、禁自动更新；只为本 Tunnel、本应用、本 zone 授权所需权限。

## 4. 实施顺序与回退

1. CloudCone 救援实际登录恢复；主机补丁、重启、持久化防火墙与合成网络验收通过。此步骤当前等待官方，本文不批准执行。
2. 核定 OWNER_EMAIL、team/AUD、hostname 是否占用、独立 Tunnel 名/ID、connector 镜像 digest 与源站信任，记录变更前该 hostname 的 DNS/Access/Tunnel 状态。若占用或属于他人配置，停止并交审，不覆盖。
3. 用全新合成本地 profile 完成第5节；严格启动器的 schema/hash/nonce 清理规则同步接受审查。不得修改旧验收收据或把 overlay 带入原启动器。
4. 先创建只覆盖两条登录路径的 Access 应用和单邮箱策略并读回，再添加唯一 hostname 路由和对应 DNS；`check_remote.py` 通过后才公布地址。全过程不开放主机入站80/443。
5. 业主完成正例登录，再核对其他邮箱、匿名/伪造/过期 token 的负例。检查访问日志仅有必要元数据，公开收据脱敏。
6. 出错时先停 connector/撤除本次唯一路由，原 core 保持隔离禁发。仅恢复本次确有变更的 DNS/Access 对象；不删除复用对象、不改官网或其他业务。保留事务日志和旧版本，用原始ID核对，不按模糊名字清理。

## 5. 最小验收矩阵（目前未执行）

| 对象 | 必须有的证据 |
| --- | --- |
| 身份 | 密码、Google、Access 三个入口各自真实登录进入同一账号；未绑定身份、另一邮箱、匿名均拒绝；任一入口都不要求二次登录。 |
| 源站 JWT | 无 token、伪造签名、错误 AUD/team、过期 token 不达 core；有效本应用 token 为正例。不能只伪造一个 Header 名称。 |
| 旁路 | 源IP80/443不可达，无 host ports；未知 hostname、别名不能绕过；catch-all404；伪造 X-Forwarded-For 不能改变登录失败计数。 |
| TLS | 正确信任+SAN可通；错误CA/SAN/过期拒绝；无 noTLSVerify、无明文回退。 |
| connector | 已审核Cloudflare端点/7844与受限解析各有正例；双栈25/465/587/2525/443/高端口、非白名单、宿主网关、Redis、PG均有拒绝计数及先通后拒的合成对照。 |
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

结论：本稿可审核，对应的 profile 只有源码和离线测试，不是已上线地址。网络依赖、固定镜像、精确身份、端到端正负例不齐时，继续保留当前禁发隔离控制台。

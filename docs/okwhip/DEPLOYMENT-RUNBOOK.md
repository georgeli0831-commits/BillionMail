# OK Whip / BillionMail 部署 runbook

更新：2026-11-30。本文当前覆盖控制台与发信的阶段划分，以及原版 SMTP 中转的配置和验收；不是已部署、已配置凭据或已真实发信的记录。

## 1. 核实版本与结论

核实对象为上游 **v4.9** tag，提交 `8050523d2786cde0204736eaadd0d540b73e761a`，不是根据最新版文档或其他邮件软件推测。另对比了本项目已合并提交 `adf562ebadc4d3122900d6afc083a7cd2ec78af2`。

**结论：原版支持外部 SMTP relay / smarthost，支持自定义主机、587 端口和用户名／密码认证，原版中文界面已有入口。无需为增加这一入口另开发一套界面。**

- 587 会为对应 Postfix transport 生成 STARTTLS 所需的 `smtp_tls_security_level=encrypt` 和 `smtp_tls_wrappermode=no`。
- 有认证用户名时会启用 SASL；可选 `LOGIN`、`PLAIN`、`CRAM-MD5`，也有无认证的 `NONE`。实际采用供应商支持的认证方式。
- 中转按**发件域名**绑定，不是把全局 `relayhost` 自动设为这台中转。默认 `relayhost` 为空，不能认为所有域、未绑定域、空信封发件人都必定经过中转。
- 当前改造版保留上述入口与后端。所查相关 UI 差异仅为 HELO 字段的中文标签。
- 本轮是源码核实与文档更新，未连接外部 SMTP、未提交真实凭据、未发送邮件，也未验证实际提供方的可用性或投递率。

### v4.9 源码证据

下表行号均以该 tag 为准，可用 `git show v4.9:<文件> | nl -ba` 复查。

| 证据 | 源码位置与行为 |
| --- | --- |
| 请求字段 | [`core/api/relay/v1/relay.go`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/api/relay/v1/relay.go#L76)：`/relay/add` 接收 `sender_domains`、`relay_host`、`relay_port`、`auth_user`、`auth_password`、`auth_method` 等。 |
| 保存与同步 | [`relay_v1_create_relay_config.go`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/internal/controller/relay/relay_v1_create_relay_config.go#L127)：保存配置与域名映射后调用 `SyncRelayConfigsToPostfix`。 |
| 587 与认证 | [`config_sync.go:500`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/internal/service/relay/config_sync.go#L500)：587 强制加密、关闭 implicit-TLS wrapper；514–535 生成 SASL 配置。 |
| 中转密码表 | [`config_sync.go:592`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/internal/service/relay/config_sync.go#L592)：解密已保存密码，生成 `[host]:port username:password` 的 Postfix SASL 表；630–664 执行 postmap 与 reload。 |
| 按域路由 | [`config_sync.go:721`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/internal/service/relay/config_sync.go#L721)：查询启用的域名映射；776–778 写入 sender-dependent relay、SASL 和 transport maps。默认 [`conf/postfix/main.cf:41`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/conf/postfix/main.cf#L41) 的 `relayhost` 为空。 |
| 应用提交路径 | [`sending.go:118`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/internal/service/mail_service/sending.go#L118)：应用先向本地 Postfix 提交，容器内为 `postfix:25`；Postfix 再按映射向外部中转投递。 |
| UI 入口 | [`router/modules/smtp.ts:5`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/frontend/src/router/modules/smtp.ts#L5)、[`views/smtp/index.vue`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/frontend/src/views/smtp/index.vue#L3)：可见侧栏 SMTP、`/smtp` 页面及添加菜单。 |
| UI 表单 | [`SmtpForm.vue`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/frontend/src/views/smtp/components/SmtpForm.vue#L9)：域名多选、主机、数字端口、用户名密码；79 行和自定义预设均默认 587；114–124 为高级认证和跳过 TLS 验证选项。 |
| 中文文案 | [`i18n/lang/zh.json:1182`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/frontend/src/i18n/lang/zh.json#L1182)：原版 SMTP 页面及表单中文文案。 |

## 2. 部署分两阶段

### 接入真实中转凭据前的阻断项

以下两项已在 Claude 专用讨论串 201 的复核中确认为**接入真实 SMTP 中转凭据前必须完成**，不是可在真实发信后再处理的优化。本次仅记录要求；源码尚未修复，不能仅凭本文档合并就输入真实凭据或启用发送。

| 阻断项 | 单独修复 PR 的范围与最低验收 | 当前状态 |
| --- | --- | --- |
| B1：TLS 证书与主机名验证 | 实际 Postfix 中转与原版“测试链接”均验证证书链及预期主机名；信任来源可配置但不能自动跳过。合成环境中验证有效证书成功、未知 CA／过期证书／错误主机名失败，失败时不能发送认证凭据。测试与实际配置使用一致的认证／TLS 语义。 | 未修复，阻断真实凭据接入 |
| B2：总断发开关 | 控制台阶段默认禁发，覆盖应用营销／API、原版邮件提交入口、连接测试和 Postfix 的中转及 default transport；覆盖 IPv4、IPv6、Docker 出站和已在队列中的邮件。不能通过解绑／停用 relay 绕过。合成任务、已排队任务、未绑定域及中转路径的外部邮件连接／投递计数均为 0，重启和配置同步后仍有效。 | 未实现／未验收，阻断真实凭据接入 |

修复完成后分别审查、合并，再做实际目标环境验收。合成测试通过与生产网络策略生效是两项证据。总断发针对邮件发送及 SMTP 凭据使用，不应误伤既有官网、数据库、AI HTTPS 或其他项目；具体策略以届时独立 PR 为准，本文不假设已有开关名称或已安装防火墙。

### 仅控制台阶段

服务器可先运行控制台、数据库、导入与内部工作台。公网出站 25、发信域名、DKIM、PTR 不作为仅控制台上线的先决条件。

此阶段保持真实发送不可用：停用并拦截营销调度和发信 API，阻断邮件进程的外部投递。若已保存外部中转凭据，外部 587／465 同样能发邮件，**只封公网 25 不能证明零外发**。真实模型、搜索或 WhatsApp 未配置时继续显示未接通。

出站限制须覆盖 Docker 转发和 IPv6；按实际主机部署网络策略，不能只依赖入站安全组。不要把模块默认关闭或“不点击发送”当作所有原版发信入口的总开关。本文件没有替主机安装或验证这些限制。

### 外部中转发信阶段

公网投递路径为：应用 → 容器内 Postfix:25 → 外部中转:587 → 收件方。选择 587 中转后，应用服务器不需要通过公网 25 直接连接收件方 MX；**容器内提交用的 25 仍需可达**。不要把宿主机的 `SUBMISSION_PORT`（入站端口映射）误当成外部中转端口。

真实发信前需另验供应商允许的业务用途、账号及发件域授权、实际出站 587 连通性、TLS 身份验证、域名映射、退出／禁联与收件结果。按提供方要求配置 SPF／DKIM／DMARC，并检查最终原始邮件；界面里的服务商预设不是其业务准入或可用性承诺。外部投递 IP 的 PTR 由中转提供方负责，不能套用“应用 VPS 必须自己配公网直投 PTR”的条件。

## 3. 原版界面操作

在真实发信阶段、第 2 节 B1／B2 已修复合并并验收、已完成凭据和网络准备后执行；本轮没有执行以下步骤。

1. 在左侧点击 **SMTP**，进入 `/smtp`，页面标题为 **SMTP中继服务管理**。
2. 展开 **添加** 的下拉菜单，选择 **自定义SMTP**，打开 **添加SMTP** 弹窗。
3. 在 **绑定域名** 中选择已在 BillionMail 登记的发件域；域名可多选。营销／API 发信仍需配置原版本地发件邮箱及其凭据：`NewEmailSenderWithLocal` 会读取 `mailbox` 后向本地 Postfix 提交，外部中转凭据是下一层认证。不要仅填写邮件头 From 就假定任意发件人可用或绑定已生效，应核对实际信封发件域。
4. 填入以下参数：

   | 字段 | 值／说明 |
   | --- | --- |
   | SMTP服务器 | 提供方给出的主机名，例如 `smtp.provider.example`；不是 HTTPS URL，也不要在此重复附加端口。 |
   | SMTP端口 | `587`，是可编辑数字输入框。 |
   | 用户名 | 提供方的 SMTP 用户名；不一定等于登录邮箱或云账号。 |
   | 密码 | 对应 SMTP 密码／专用凭据，使用后台密码字段填写，不写进 runbook、命令历史或工单。 |
   | 高级选项 → 身份验证 | 按提供方选择 `LOGIN` 或 `PLAIN` 等；需要认证时不要选 `NONE`。 |
   | 高级选项 → 是否跳过TLS验证 | 选择“不跳过”；但此选项**不足以证明实际强制校验证书**，见第 4 节。 |

5. 原版按钮文案为 **测试链接**。它建立 SMTP／STARTTLS／认证连接后退出，不执行 `MAIL FROM`、`RCPT TO`、`DATA`，不发送测试邮件。它不接收高级认证、TLS 跳过和 HELO 设置，不能替代真实 Postfix 配置验收。
6. 点击 **确认**，核对卡片处于启用状态，再执行第 5 节的运行态检查。保存成功、状态显示连接正常均不是邮件已投递的证据。

原版没有独立的 TLS／STARTTLS 方式选择器。API 中虽有 `tls_protocol` 字段，但这里实际生成的 TLS 配置按端口判断；不要在部署脚本里把这个字段当作有效的协议切换开关。

## 4. 原版实现的部署注意点

### 保存结果与 Postfix 生效分开检查

创建控制器在数据库提交后，如果 `SyncRelayConfigsToPostfix` 失败，只记录错误，仍会返回创建成功（`relay_v1_create_relay_config.go:127–155`）。因此需核对应用安全日志、实际 Postfix maps、transport 与 reload 结果；有同步错误时停止发信验收，不反复点击发送。

### TLS 加密不等于中转服务器身份已验证

Postfix 的 587 配置使用 `encrypt`。按照 [Postfix 官方 TLS 说明](https://www.postfix.org/TLS_README.html)，它要求加密，但不保证拒绝不受信任或名称不匹配的证书。`skip_tls_verify=0` 本身没有将该 transport 提升为 `verify`／`secure`。

原版连接测试调用 `mail_service.EmailSender.Connect()`；[`sending.go:242–258`](https://github.com/aaPanel/BillionMail/blob/8050523d2786cde0204736eaadd0d540b73e761a/core/internal/service/mail_service/sending.go#L242) 在 587 上启用 STARTTLS，却硬编码 `InsecureSkipVerify: true`，随后使用 PLAIN 认证。因此测试通过不能证明证书链、主机名验证或选定 LOGIN 方式生效。

这是接入真实中转凭据前的阻断项 B1：需要为选定外部中转落实可持久化的证书身份验证，连接测试遵守同一要求，并验证无效证书／错误主机名会失败。当前文档只记录此问题，未修代码或应用 Postfix 策略。不要手改自动生成的 master.cf 区块后假定能长期保留；配置同步会重写该区块。

### 中转并非全量封闭路由

- 未绑定域或映射未命中可能回到默认 SMTP 直投。只走中转时，需保证所有允许发送的信封发件域有有效映射，并持续阻断公网出站 25，覆盖 IPv4／IPv6 与 Docker 出站。
- 源码没有配置 `smtp_fallback_relay`，不能宣称“中转连接失败就自动直投”。已匹配中转的失败应结合实际队列和日志处理。
- 停用／删除／解绑不能当作断发开关：有些情况会失去映射并回默认路由；全部配置停用时还可能遗留 transport 映射并导致 deferred。修改前先阻断发送，修改后重查运行态。
- 数据库中的密码经过加密，但生成的 SASL 文件及其 postmap 数据库包含可恢复的凭据。受限保存配置和数据库备份；检查文件权限，不将 SASL 文件或数据库密码配置复制到诊断记录中。

## 5. 运行态检查与真实验收清单

以下命令仅供之后在**已部署目标**只读检查，本轮未运行。服务名来自原版 compose；如部署已更名须对应调整。示例域名只作占位，需替换成实际已授权的发件域。

```sh
# 主配置只输出参数和映射文件路径，不读取密码表内容。
docker compose exec -T postfix-billionmail postconf relayhost sender_dependent_relayhost_maps smtp_sasl_password_maps sender_dependent_default_transport_maps smtp_fallback_relay

# 查看生成的 transport 名称和覆盖参数；按域映射返回值定位实际服务（可能为 smtp_Custom_* 或 smtp_Relay_*）。
docker compose exec -T postfix-billionmail postconf -M
docker compose exec -T postfix-billionmail postconf -P

# 两个查询均按实际信封发件域替换；预期分别返回 [中转主机]:587 与对应的 transport:。
docker compose exec -T postfix-billionmail postmap -q '@sender.example.invalid' pgsql:/etc/postfix/sql/pgsql_sender_relay_maps.cf
docker compose exec -T postfix-billionmail postmap -q '@sender.example.invalid' pgsql:/etc/postfix/sql/pgsql_sender_transport_maps.cf
```

还要检查优先级更高的 `sender_relay_maps_primary` 是否覆盖了目标发件人／域；SQL 查到正确结果不代表最终查表优先级一定命中它。**不要**为确认认证而打印 `sasl_passwd`、其 `.db` 或对它执行会输出用户名密码的查询。

| 检查 | 通过条件 | 本轮状态 |
| --- | --- | --- |
| v4.9 功能与 UI | 找到端口、认证字段、可见入口及 Postfix 生成链路 | 已静态核实 |
| 项目改造保留 | 对比指定主线提交，相关入口与后端仍在 | 已静态核实 |
| 控制台零外发（B2） | 发送入口、队列、default transport 和 Docker／IPv4／IPv6 外联限制均核验，不能经任意可用中转发出邮件 | 未实现／未验收，阻断真实凭据接入 |
| 运行态路由 | 允许发送的每个信封发件域命中预期 relay 和 transport；无高优先级覆盖或同步错误 | 未执行 |
| 587 与认证 | 从实际发信容器连到提供方，STARTTLS 与认证成功；错误密码失败 | 未执行 |
| 证书身份验证（B1） | 真实中转与连接测试均验证有效证书；无效证书／错误主机名失败，认证不先于验证 | 未修复，阻断真实凭据接入 |
| 受控投递 | 仅向业主指定测试邮箱发送，按队列 ID 核对中转日志、最终原始邮件和认证结果；未走公网直投 25 | 未执行 |
| 禁联与退订 | 中转路径仍执行 U1／U2；按 [U2 runbook](U2-RUNBOOK.md) 验证，不能用 SMTP 连接成功替代 | 未执行 |
| 失败及回退 | 目标中转不可用时保持可解释的失败／队列状态，无未授权直投；停用或解绑后仍不能绕过出站策略 | 未执行 |

验收失败时先停止新任务和外部投递，保留队列与退出记录。不要通过改成 `NONE`、跳过证书验证或临时开放公网 25 来“验证成功”；也不要在恢复时清空队列或无条件重发。


# W1a：WhatsApp 人工沟通工作区

W1a 在沿用原版后台导航的独立 WhatsApp 页面中，提供公司关联、人工时间线、草稿和跟进待办。服务代码位于 `core/internal/service/okwhip/whatsapp`，供受信任的后台和 MCP 适配器共同调用。

## 当前能力与连接状态

- 人工登记渠道身份，关联真实的 `okwhip_sourcing_companies.id`；详情读取公司当前名称、域名、版本和禁止联系状态。
- 保存人工备注或已发生沟通的人工记录、文本草稿、图片地址与说明草稿，创建、更新和完成跟进待办。
- 记录独立的 WhatsApp 同意来源、发生时间、声明人和状态；禁止联系及退出记录立即阻止继续准备外发草稿。
- `Metadata()` 返回 `provider=cloud_api`、`connection_status=not_configured`、`mode=manual_workspace`、`can_send=false`、`official_window_status=unknown`。启用人工工作区不代表账号已接通。

W1a 没有账号连接、扫码、发送、模板提交、Webhook 接收、实时同步或外部 API 请求。人工记录始终为 `source=manual`，不能显示成平台实收、已送达或已读。`direction=inbound|outbound` 只描述人工记录的方向，不能作为已发送或收到消息的证据。时间线以 `created_at` 录入时间为主，`occurred_at` 仅标记为人工声明的发生时间。

身份表预留 `official_window_status`、`last_official_inbound_at`、`official_window_expires_at` 供后续经验证的平台事件使用；W1a 对外始终返回 `unknown/0/0`，所有人工备注与同意记录均不打开、推算或续期官方 24 小时窗口。页面显示“未知（尚未接通）”。

## 身份、同意与禁止联系

身份唯一键为 `(account_ref,user_id)`；`user_id` 可容纳账号范围内的平台用户参考标识，但人工填写不等于已由平台核验的 BSUID。电话可留空，填写时须为 E.164；同一账号的非空电话不重复，不将电话作为跨账号的全局身份。账号参考标识在保存前转小写。创建之后账号、用户参考标识及电话不可通过资料更新改写。

新身份同意状态为 `unknown`。公司邮箱有效、邮件订阅状态、点击 WhatsApp／wa.me 链接或 AI 判断都不转化为 WhatsApp 同意。草稿 `purpose` 只支持 `service`，空值归一为 `service`，拒绝 `marketing`；`unknown` 允许准备内部服务草稿，没有营销模板入口，当前版本始终没有发送能力。

只有受信任的后台业主身份可登记 `opted_in` 或恢复为 `unknown`；MCP 可以登记 `opted_out` 或加入禁止联系，不能代表业主给出同意。W1a 不提供解除禁止联系或撤销 `opted_out` 的方法，业主也不能通过本版本取消已退出状态。再次加入禁止联系保留首次原因。

修改关联公司需要业主身份，并验证新公司存在；更换公司时原来的 `opted_in` 重置为 `unknown`，原有退出和禁止联系继续有效。跨公司关联不能用来恢复草稿权限。

每次读取和保存草稿时重新核对当前公司状态与全局域名禁止联系表；公司 `excluded` 或本域及上级域名的全局禁止联系也阻止草稿。返回 `draft_allowed` 和以下原因之一：`whatsapp_blocked`、`whatsapp_opted_out`、`company_excluded`、`company_domain_suppressed`。单个邮箱的退订不自动写入 WhatsApp 同意或禁止联系。人工历史记录与跟进待办仍可保存。

## 服务与请求约定

所有读写通过同一个 `Store`。读请求均受工作区开关控制，`Metadata()` 可用于展示关闭或尚未配置状态。

| 方法 | 请求主体／参数 | 结果 |
| --- | --- | --- |
| `List` | `ListInput`：company_id、query、consent_status、blocked_only、limit、offset | 身份列表及 total |
| `Get` | id | 当前身份与公司、各最近 50 条时间线／草稿／待办及各自 total |
| `Timeline`、`Drafts` | id、limit、offset | 独立分页与 total |
| `Tasks` | id、status、limit、offset；status 为空或 open/done | 独立分页与 total |
| `CreateIdentity` | identity、actor | Mutation，版本从 1 开始 |
| `UpdateIdentity` | id、version、profile、actor | Mutation |
| `SetConsent` | id、version、consent、actor | Mutation |
| `AddNote` | id、version、note、actor | Mutation |
| `SaveDraft` | id、version、draft、actor | Mutation |
| `SaveTask` | id、version、task、actor | Mutation |
| `CompleteTask` | id、version、task_id、task_version、actor | Mutation |
| `Block` | id、version、reason、actor | Mutation |

`Mutation` 为 `{identity,related_id}`。`version` 是会话身份的预期版本；更新草稿或待办还须给其自身 `id/version`。新草稿或待办使用 `id=0,version=0`。每次实际变更会话版本递增；新事件从不覆盖旧事件。重复完成已经完成的待办需要其当前版本，不产生第二条完成记录。子对象必须属于当前身份会话。

适配器写请求统一附带 `idempotency_key`，并由受信任的会话或代理鉴权生成 `sourcing.Actor`。请求 JSON 不能决定 `Owner`、Actor ID、来源或事务回调。MCP 来源不得拥有 `Owner=true`，必须提供同事务 `AfterTx` 审计完成回调。

服务先取得全局禁止联系共享锁，再取得工作区事务锁，校验预期版本、执行变更、追加工作区审计、执行 `AfterTx` 后共同提交。回调失败会回滚业务、时间线和审计。相同 Actor ID 与幂等键只接受相同动作、来源和输入；相同请求重放返回首次结果，也在事务内再次执行审计完成回调。**重放结果是首次执行的快照**，界面必须随后调用 `Get` 取得当前版本及当前联系策略，不据旧快照恢复可操作状态。存储异常仅返回固定错误，不回显客户字段或 SQL。

## 字段边界与渲染约定

所有长度按 Unicode 字符计数，拒绝无效 UTF-8 和 NUL；所有时间为 UTC Unix 秒。

| 字段 | 范围 |
| --- | --- |
| account_ref | 1–100；ASCII 字母或数字开头，后续允许 `._:@+-` |
| user_id | 1–200；同上字符集 |
| display_name / notes | 1–200 / 0–1000 |
| phone | 空或 E.164 `+` 后 7–15 位数字，首位非零 |
| consent.status / source / at | unknown、opted_in、opted_out；来源 1–1000；正数时间，不超过当前时间加 5 分钟 |
| note.direction / text / occurred_at | inbound、outbound、note；1–4000；0 表示未知，或不超过当前时间加 5 分钟 |
| draft.kind | text 或 image_caption |
| draft.purpose | service，空值归一为 service；不接受 marketing |
| draft.text | text 草稿非空且不超过 4000；不能同时带 caption/image_url |
| draft.caption / image_url | 图片说明 0–1000；HTTPS 图片地址 1–2048；不能同时带 text |
| draft.language | 空或 2–3 字母语言代码，可带 2–4 字母地区后缀 |
| task.title / due_at | 1–300；0 表示未指定，否则正数且不超过当前时间后 10 年 |
| block.reason | 去首尾空白后 1–500 |
| idempotency_key | 8–128，无首尾空白 |
| query / limit / offset | 0–200；1–50；0–1,000,000 |

图片地址仅保存引用；服务不请求地址，也不向平台转发。地址限 HTTPS、默认端口或 443，不接受用户密码、片段、IP 字面量、localhost 或 `.local/.internal` 名称。界面展示转义后的普通文本和链接，不能自动加载远程图片；打开链接须由用户主动触发。草稿内容不是 HTML 编辑器，不能通过 `v-html` 渲染。邮件的 HTML／模块编辑器仍是原版邮件模块的能力。

时间线事件名：`identity_created`、`identity_updated`、`consent_recorded`、`identity_blocked`、`manual_note`、`draft_saved`、`task_saved`、`task_completed`。

## 启用、迁移与验证

`BILLIONMAIL_OKWHIP_W1_ENABLED=true` 显式启用，默认关闭；必须同时启用 U3、U1、BM4。启动集成应先调用 `ValidateConfig()`，按 sourcing 公司表、WhatsApp 表的依赖顺序执行 `SchemaStatements()`。请求路径不运行 DDL。填入任何 WhatsApp 凭据均不会把本版本状态变成已连接。

服务测试只使用隔离 schema 和合成公司／身份，覆盖人工流程、当前公司策略、渠道独立同意、会话及子对象隔离、幂等并发、旧版本冲突、`AfterTx` 失败回滚及重放、分页和固定错误。PostgreSQL 测试使用全局 fixture lease：

```sh
# Point this variable at the existing disposable-Postgres lease runner.
W1_TEST_POSTGRES=true python3 "$OKWHIP_PG_FIXTURE_RUNNER" go test -race -p 1 ./internal/service/okwhip/whatsapp -count=1 -timeout 60s
```

2026-11-30 本地验证：17 个顶层服务测试通过，含 12 个 PostgreSQL 测试，race 与 `go vet` 均通过；覆盖手工入站不改变官方窗口、服务草稿目的和营销目的拒绝。服务级测试不代表实际 Claude Desktop MCP 调用、浏览器验收、合并、部署或真实 WhatsApp 接通，须分别验收。

## W1b 独立后续范围

真实官方 Cloud API／BSP 账号配置、平台核验身份、官方模板与状态、Webhook 签名校验及去重、实际收发、会话窗口约束和计费均不属于 W1a。后续应先核对届时官方文档和实际账号条件，再单独设计、配置并验证；不得把人工录入的同意、公司电话或按钮点击视作平台送达、平台认证或发送授权。

## 中央 API、原版入口与 MCP

原版侧栏新增单一 WhatsApp 入口；关闭开关时入口隐藏，直接路由显示不可用且不挂载工作区。版本接口仅报告能力开关，不代表已接通。所有 owner POST 接口位于 `/api/okwhip/v1/whatsapp/`：

- `metadata`；`identities/list|get|create|update|consent|block`。
- `notes/add`；`drafts/save`；`tasks/save|complete`。
- `timeline/list`、`drafts/list`、`tasks/list`。

14 个接口均为实时管理员权限；动态关闭 W1 后返回 404。MCP 仅有 13 个显式、可撤销的 WhatsApp scopes，未包含 `identities/update`；旧 token 不自动获得新权限。MCP 仅可记录退出，不能声明营销同意、重新关联公司、发送、解除禁联或配置凭证。工具和网页复用同一 Go 验证、版本、幂等及事务审计，`CONTACT_BLOCKED` 在传输层保持固定安全码。

页面在断网、取消或未知响应后保留原始幂等键及预期版本；服务器明确拒绝（例如版本冲突）则结束本次 intent，刷新当前策略与版本，下一次人工点击才建立新 intent。不会因刷新后继续使用旧版本陷入永久冲突，也不会自动重复写入。

2026-11-30 全量源码验收（`d37f3ebb`）：12 组合成 PostgreSQL 开关，Go build/vet 通过，571 个 pass 事件、33 包、0 fail；前端 122/122，通过实际 SDK HTTP/stdio 各 13 工具。此处是源码和工程传输验证；最终样式产物、浏览器、Ready PR 与实际主线合并应以发布收据为准。真实桌面 MCP、官方 WhatsApp 和生产部署尚未验收。

最终交付源码、正式/预览样式、真实浏览器文字/PG凭据及原Dockerfile镜像提取核验见 [W1a发布验收](W1A-VALIDATION.md)。

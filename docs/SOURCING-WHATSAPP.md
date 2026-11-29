# WhatsApp 获客：本地候选池筛选（W2）

W2 在原版中文后台的 WhatsApp 工作区增加候选查找入口。关键词、国家/地区、行业、公司类型等条件直接复用 U3 的 共享 `sourcingsearch.EvaluateWhatsAppCompany`（与原 EvaluateCompany 共用引擎，仅分开邮箱渠道禁联策略），再按联系方式、来源引用、真实身份关联和跟进任务筛选。这里的本地筛选不调用网页搜索、模型或 WhatsApp 服务，不消费这些服务的预算。

## 实现计划与所有权

- [x] 定义与原搜索结果兼容的扁平 JSON DTO。
- [x] 直接复用现有公司筛选引擎，叠加实际执行的渠道条件。
- [x] 从服务端数据库读取公司、证据、所属导入批次/行和 W1 身份/任务。
- [x] 原子保存有界、不可变的结果快照及幂等审计；支持 HMAC 游标分页。
- [x] 单测与隔离 PostgreSQL 回归覆盖资料不明、来源引用、任务汇总、快照、并发、回滚和预算边界。

本包所有权仅为 `core/internal/service/okwhip/whatsappacquire/**` 与本文档。中央动作、鉴权、MCP、路由、启动迁移、UI 和业主转入身份动作由各自模块接入。不能以服务包单测通过宣称整个界面、桌面 MCP 或生产部署已验收。

## 开关与依赖

`BILLIONMAIL_OKWHIP_W2_ENABLED=true` 才启用；默认关闭。必须同时启用 W1、U3、U1 和 BM4。不依赖 U3_SEARCH、U5、Brave 或任何模型密钥。表结构只由启动迁移注册，不在请求中执行 DDL。

## Go 接口与 JSON

```go
Store.Start(ctx, StartInput, limit /* 1..50 */, sourcing.Actor) (Page, error)
Store.Get(ctx, runID) (Run, error)
Store.Results(ctx, runID, cursor, limit /* 1..50 */) (Page, error)
```

`StartInput` 包含 `strategy_id`、`strategy_version`、原版 `filters` 和 `channel_filters`。渠道条件空字符串归一为 `any`；原版 filters 必须满足其 schema version 1。搜索不修改已保存策略。

| 渠道参数 | 允许值 | 实际判断 |
| --- | --- | --- |
| availability | any / whatsapp_link / phone_only / missing | 显式且有引用的 WhatsApp 链接；只有电话且没有显式链接；或没有已记录有效联系方式 |
| provenance | any / sourced / missing | 是否至少存在一条符合引用要求的联系方式；不代表来源真实性或公开性已核验 |
| identity | any / linked / unlinked | 当前公司关联的真实 W1 身份总数是否大于零 |
| followup | any / open / overdue / none | 全部关联身份的任务汇总；逾期为未完成且 due_at > 0 且早于快照时间；none 表示没有未完成任务，允许有已完成历史 |

`Run` 扁平嵌入原 `sourcingsearch.Run`，增加 `channel_filters`，`source=whatsapp_import_pool`。

`Hit` 扁平嵌入原 `sourcingsearch.Hit`，增加 `channel_contacts: channelcontact.Result`、`identities`、`identities_total`、`followup`。身份摘要仅含 id、version、display_name、phone、consent_status、blocked，最多显示 10 个；总数与任务数量覆盖全部身份，不能把列表截短误判为无身份或无跟进。`Page` 使用 `run/hits/unknowns/next_cursor/total`，total 为保留的匹配与待核实记录之和。

## 来源与未知资料

联系方式必须来自服务端公司证据。导入引用的批次、策略及行必须与该公司真实导入关联一致，不能凭客户端提交的批次号声明来源。文件内容是导入声明，公开性与账号状态未核实。非导入资料还须满足 channelcontact 的有效来源 URL、采集时间和包含原值的摘录要求。

只有显式 WhatsApp 链接才满足 whatsapp_link。普通电话号码不生成 WhatsApp 链接，不推断账号存在、身份 ID、同意或官方 24 小时会话窗口。所有联系资料保持 `source_unverified/consent_unknown/platform_verified=false`。

被拒绝或推断的联系资料保留在 `channel_contacts.unknown`；它们和截断均不能证明“没有联系方式”。已记录一条有效引用可证明存在；不能确认的缺失条件返回 unknown。证据达到读取上限时，依赖未读取证据的关键词缺失或完整度条件保留待核实，不宣称完整匹配；国家、州、客户类型等已记录字段的已知不匹配仍然失败。原公司排除、域名禁止联系和明确滥用证据继续优先排除。单个邮箱的禁联记录只约束邮箱渠道，仍在 ContactSuppressed 与公开邮箱参数中显示，不把邮箱退订当作 WhatsApp 联系许可或全公司排除。

## 快照、预算与事务

- 扫描当前策略候选池；使用指定的不可变策略版本，当前策略须为 active。
- 策略 scan cap 最大 1000；SQL 只取 cap+1 判断截断。16 公司一批，证据读取最多 201 条哨兵、只抽取其中最多 200 条联系方式；邮箱最多 51 条哨兵。既有异常超过 50 条邮箱时明确拒绝本次搜索并回滚，不以不完整的禁止联系状态判断结果。
- 单次 Start 总超时 20 秒；取消和 SQL 错误回滚全部结果。
- run 与 hits 编码合计最多 8 MiB，为 run 元数据预留 64 KiB。达到限制时标 `source_truncated/snapshot_bytes`，omitted 表示已扫描但因预算未保存的当前记录，未扫描部分不伪造计数。
- 搜索、模型、网页、token 消耗均为零；`local_rows` 是实际已扫描公司数。
- 事务中取得共享禁止联系锁与本动作幂等锁，保存 run、hits、audit 并调用可信 `Actor.AfterTx`。相同 actor/key/规范化输入/limit/source 重放原结果，内容不同报冲突。审计钩子失败连快照一起回滚。
- 每次运行生成独立的随机 32 字节 HMAC 密钥。游标绑定 run 和偏移，不接受修改、跨运行或越界游标。
- 分页读取保存的 JSON，不重新扫描公司、证据、身份或任务。后续业务变化不改写历史结果；新搜索才能得到更新状态。

## 验证方法与范围

```sh
# 在项目现有全局 PostgreSQL fixture lease 下运行，不能绕过租约占用共享测试库。
W2_TEST_POSTGRES=true "$OKWHIP_PG_FIXTURE_RUNNER" go test -race -count=1 ./internal/service/okwhip/whatsappacquire
```

数据库测试使用一次性 schema 与合成公司、联系方式和身份；结束清理。覆盖 1001 公司只扫 1000、2 万条证据触发 8 MiB 限制、201 条证据返回待核实、异常邮箱上限拒绝、真实 12 身份但仅显示 10 条仍汇总第 12 个身份任务、导入引用、公司与跟进快照、HMAC、幂等并发、审计回滚和取消。

本服务不创建身份、联系人、潜客、邮件、任务或草稿，不更新同意，也不打开聊天或自动发送。正式传输层、业主转入操作、真实浏览器与双客户端 MCP 验收须由集成验收另行证明。用户自行配置供应商后开展的真实搜索或模型运行也不在本地服务验收范围内。

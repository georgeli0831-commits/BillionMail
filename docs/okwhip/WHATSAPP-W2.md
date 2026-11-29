# WhatsApp AI 获客与筛选（W2）

本期沿用原版中文控制台、现有 OK Whip 标志及已合并 W1 工作台。W2 不是 WhatsApp 官方账号接通或发送能力；代码合并、容器构建和本机合成验收均不等于上线。实际服务器、HTTPS、模型、搜索服务及 WhatsApp 平台配置由业主后补。

## 新增与优化

- WhatsApp 继续位于侧栏第一项。页面新增“AI 获客与筛选”，默认仍进入沟通工作台。
- 新增关键词（全部／任一／排除）、国家、州省、企业类型、行业、规模、采购和证据参数与渠道条件的组合筛选。渠道条件区分有引用 WA 链接、普通电话、资料缺失、引用来源、已关联人工身份、未完成／逾期跟进。
- 新增不可变结果快照、未知原因、实际扫描计数、有界分页和来源卡片。普通电话不被当作 WhatsApp 账号，文件数据的公开性未核实。
- 优化共用 AI 研判：明确 `target_channel=whatsapp`，按原版保存的模型设置定向补充电话和 WA 链接，逐字引用来自实际抓取的公司网页。人工选择公司不会自动开始研究。
- 优化海关等文件导入：新增可选 `phone`、`phone_source_url`、`whatsapp_url`、`whatsapp_source_url` 列映射，保留原始单元格、客户端声明时间、批次和行号。不能把导入声明当实际抓取。
- 新增业主确认转入：服务端重新核对公司版本和来源，保存待确认人工身份、许可 unknown 与来源快照。转入不会确认平台身份或开启官方服务窗口。
- 新增 3 个显式 MCP scope，只能生成查询建议快照及读取结果；旧 token 不自动取得新 scope。
- 保留原版邮件营销、模板、AI／图文模块／HTML 编辑器、联系人、域名、邮箱、SMTP、日志及设置。没有用 WhatsApp 草稿替换原版邮件编辑器。

## 接口与权限

以下四个 POST 路由仅在 W2 及 W1/U3/U1/BM4 依赖全部开启时注册，均须有效业主 UI 身份。

| 路由后缀（`/api/okwhip/v1/whatsapp/acquisition/`） | 用途 | MCP scope |
| --- | --- | --- |
| start | 生成本地候选建议快照 | whatsapp_acquisition_start |
| get | 读取快照信息 | whatsapp_acquisition_get |
| results | 读取同一快照的有界分页 | whatsapp_acquisition_results |
| transfer | 明确业主决定转入待确认人工资料 | 不提供 |

Start 请求为 `{input:{strategy_id,strategy_version,filters,channel_filters},limit,idempotency_key}`。
渠道参数为 `availability:any/whatsapp_link/phone_only/missing`、`provenance:any/sourced/missing`、`identity:any/linked/unlinked`、`followup:any/open/overdue/none`。`none` 表示没有未完成任务，已经完成的历史记录仍保留。

Transfer 请求为 `{input:{company_id,company_version,contact_kind,canonical,account_ref,user_id,display_name,notes},idempotency_key}`。账户／用户参考由业主填写，仅为内部人工标识，不推断 BSUID。返回 `review_status=pending_confirmation`。号码从服务端引用推导，不能由请求直接指定另一个号码。转入及来源审计位于 W1 创建身份的同一事务；最终在 W1 锁内检查已有同公司／号码的退出和禁联，防止用新参考绕过。

## 数据与 AI 边界

- 开关 `BILLIONMAIL_OKWHIP_W2_ENABLED` 默认关闭。W2 本地筛选不依赖付费搜索或 U5；AI 补充资料另需 U5 及独立研究开关、原版模型配置、预算及相关显式 scope。
- 每次请求与提交重新校验权限。MCP WhatsApp 目标研究同时要求原 U5 action 与对应 W2 Start/Get/Results scope；取消对应 Start。
- 单一邮箱退出不推断为 WhatsApp 退出。公司已排除、域名禁联、非买方身份及明确不适合本项目的业务证据继续优先排除。显式邮件字段筛选仍按实际邮件记录执行。
- 联系方式语法只接受显式国际号码及受限 HTTPS wa.me 链接，不补国家码。未核实来源、平台账号和许可始终分开标识。
- 获客页、外部发现结果、共用 AI 结果及公司证据抽屉中的 WhatsApp 地址仅文本与复制，无发起聊天按钮。
- 本地筛选最多 1000 家、20 秒、8 MiB 快照；每页 1–50 条，HMAC 游标绑定同一运行。引用、邮箱和人工身份读取有明确上限与截断状态。已知参数不符不会因截断被改成匹配。
- 规则筛选、AI 引用研究和搜索提供方发现分别显示真实状态。未配置不会伪造结果或成功。

## 验证与交付记录

最终构建、测试、样式、镜像和真实 UI 验收以发布收据为准。工程 SDK HTTP/stdio 验证不等于 Codex／Claude 桌面客户端真实接管。没有发送真实 WhatsApp 消息、邮件或调用付费数据源。重新同意的证据路径是后续建议，当前版本不解除已记录退出。

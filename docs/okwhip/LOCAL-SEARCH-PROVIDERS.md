# 本地搜索与获客 API（2026-11-30）

本轮沿用原版中文界面，侧栏顺序调整为 WhatsApp → 设置 → 客户开发 → 其余原菜单。设置下新增独立的“搜索与获客 API”，与 AI 模型密钥分开；默认展示 Brave。配置保存、启用不执行搜索，用户点击“单次测试搜索”后才请求选中的服务。

| 服务 | 用途及本轮接入 | 实际账号状态 |
| --- | --- | --- |
| Brave | 网页搜索；关键词、国家、语言、结果数量 | 等用户填写 Key 测试 |
| Serper | Google 搜索结果；关键词、国家、语言、结果数量 | 依据公开集成实现，实际账号待测 |
| Tavily | 搜索摘要；固定 basic/general，无回答、原始全文或图片扩展 | 等用户填写 Key 测试 |
| Exa | 网页搜索及 highlights；固定 auto 搜索 | 等用户填写 Key 测试 |
| Hunter | 按用户明确输入的公司域名寻找带来源的 found 邮箱 | 等用户填写 Key 测试 |

服务各有独立开关、加密密钥和配置状态。读取只返回是否已保存，空密钥保留所选服务原值。切换服务清除未保存输入；页面加载、保存或启用不自动发起付费请求。单次请求 1–10 条、15 秒、响应上限 1 MiB，无自动重试、备用供应商、批量补全或邮箱验证调用。

搜索表单增加“邮箱 / WhatsApp / 不限”意图，关键词中附加相应查询词。它不是账号存在或联系许可的筛选证明。Tavily、Exa、Hunter 本轮未执行国家/语言条件时，结果明确列出未执行条件。Hunter 不支持 WhatsApp 搜索，按域名而非关键词检索；这些差异也会显示。

搜索片段中的邮箱、明确的 WhatsApp 链接均带来源且标为未核验。WhatsApp 链接使用现有解析器规范化，去除预填文本，不从普通手机号推断账号。Hunter 仅保留同公司域名、`provenance=found` 且有有效来源的邮箱；即使有来源的 inferred 邮箱也不返回，供应商 verification 状态只作为原值展示。

本轮新增四服务只有临时预览，不写客户、联系人、队列或发送任务，离页清除。Brave 既有持久发现仍保留原套餐存储权利、预算、取消和审批限制；不能通过网页设置授予存储权利。邮件和 WhatsApp 投递仍未开启。

MCP 的原有 catalog/action 未扩展，不能把新四服务的网页/API 预览说成已支持 MCP 接管。原有 Brave discover/MCP 不变；新增服务的 MCP action 和 Codex/Claude 双客户端验收需另行实现与验证。

协议依据：[Tavily Search](https://docs.tavily.com/documentation/api-reference/endpoint/search)、[Exa Search](https://exa.ai/docs/reference/search)、[Hunter v2 Domain Search](https://hunter.io/api-documentation/v2#domain-search)。Serper 的公开集成参照 [LangChain 官方仓库](https://github.com/langchain-ai/langchain-community/blob/main/libs/community/langchain_community/utilities/google_serper.py)，供应商账号与具体请求兼容性仍需用户实测。

针对性 Go race/vet、broker 协议及前端测试通过；普通与本地前端均构建为 283 个资源，97 样式 / 94 图标 / 28 MDI 无缺失。最终镜像、真实 Go/PG/broker 隔离协议全链、浏览器检查和部署结果按后续验收收据记录，不能用这些源码测试代替真实供应商账号验收。

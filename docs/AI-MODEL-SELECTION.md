# AI 模型选择与连接测试

保存 API 或切换供应商时，页面读取一次模型目录。用户可以直接选择模型并点击旁边的“测试连接”；默认测试提示已提供，无需查找模型 ID。刷新按钮仅在点击后重读，不会自动反复请求。

- **账户模型**：使用后端已保存的 Key，经现有固定供应商 HTTP 代理读取 `/models`；成功列出不等于已通过生成测试。只显示文本模型，保留已有名称、开关与手动模型。
- **官方预设／未验证**：目录不支持、空列表、连接失败或无 Key 时显示。预设不是该账户或地域的可用性保证，页面保留失败原因，允许直接选中测试。
- **已保存模型**：合并已有手动设置并按 ID 去重。高级手动管理折叠保留；账户目录项可停用。

连接测试只发起一次短文本生成请求，不发送邮件、不执行客户搜索、不自动重试。输出上限 256 token；DeepSeek 使用 `thinking: {"type":"disabled"}`，千问使用 `enable_thinking: false`，OpenAI 使用 `max_completion_tokens`。测试仍会消耗供应商额度。成功测试的新增预设写入原模型配置，便于邮件编辑器使用；已有停用状态和供应商开关不会被测试隐式修改。

API Key 不通过模型目录或测试响应返回。切换供应商或保存配置会使页面旧请求失效；后端在提交新目录／测试模型前复核当前配置。读取失败保留原模型文件。目录、响应及存储均有数量／字节限制，达到 1000 个已保存模型时保留现有设置并明确提示。

官方预设核对日期：**2026-12-01**。响应包含 `source`、`checked_on` 和 `source_url`。预设需随供应商官方目录更新。

| 供应商 | 预设文本模型 | 官方来源 |
| --- | --- | --- |
| DeepSeek | `deepseek-flash`、`deepseek-v4-pro` | [模型与价格](https://api-docs.deepseek.com/quick_start/pricing/) |
| OpenAI | `gpt-6-luna`、`gpt-6.2-sol`、`gpt-6.2-astra` | [模型目录](https://developers.openai.com/api/docs/models) |
| Claude | `claude-haiku-5-5`、`claude-sonnet-5-5`、`claude-opus-5-5` | [模型概览](https://platform.claude.com/docs/en/models/overview) |
| 千问 Qwen | `qwen3.7-flash`、`qwen3.7-plus`、`qwen4-max` | [官方模型示例](https://www.alibabacloud.com/help/en/model-studio/context-cache) |

千问本次复用原兼容接口的 `/models`，不扩大现有代理路由。若地域不支持该目录，使用明确未验证的官方预设；不伪称账户已开通。供应商返回 `has_more` 时仅显示当前页并提示。

验证使用本地合成供应商响应，覆盖四家鉴权／协议、保存与自动目录读取、空列表与 401／429、响应超限、配置变更、停用偏好、1000 项存储上限与生成测试。本改动的代码验收不替代部署后使用用户账户的一次真实生成验证。

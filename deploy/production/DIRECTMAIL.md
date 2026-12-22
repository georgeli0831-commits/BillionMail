# Amanda 的阿里云 DirectMail 订阅通道

本通道默认关闭。发布新版不会改变原有发信选择。负责人在「邮件营销」选好名单后，可切到「DirectMail 订阅邮件」写信、预览。只有名单内每位客户在后台都有有效订阅记录、整批通过审核且通道已配置时，才允许确认发送或定时。导入表格、加入客户分组、点过链接都不会生成订阅记录。

| 项目 | 生效方式 |
| --- | --- |
| 发件人 | `Amanda \| OK Whip <amanda@dm.okwhiptrade.com>`，SMTP 认证与信封发件人也使用这个地址 |
| 回信 | 显式设置 `Reply-To` 为 `amanda@okwhiptrade.com`，保留原始 Message-ID。继续在「邮件回复」用原阿里邮箱接收和人工回复 |
| 发送与统计 | 每个地址一封。沿用 Amanda 的负责人、额度、退订、禁联和历史记录。可选原有打开及点击统计，未加阿里云 `X-AliDM-Trace`。图片载入不能证明本人阅读 |
| 故障处理 | 不自动重试，不改用阿里企业邮箱、Gmail 或 Resend。受理只表示 SMTP 已接收。状态不明时先查 DirectMail 发送明细和后台记录，禁止直接重发 |

## 开启前准备

1. 在阿里云邮件推送控制台选择华东 1（杭州）。核对实际账号、域名和发信额度。按[阿里云发信地址说明](https://help.aliyun.com/zh/direct-mail/user-guide/setup-sender-addresses)核实 `dm.okwhiptrade.com` 的域名验证状态，创建并核实上述「批量邮件」地址，在该地址单独设置 SMTP 密码。按控制台要求验证回信邮箱。域名、DNS、付费和真实投递不属于部署脚本的操作。
2. 确认已有 [Amanda 生产配置](../../docs/okwhip/AMANDA-DEPLOY.md)通过验收，负责人、独立阿里邮箱密钥、已审核镜像版本、退订和禁联保护均有效。未结束的旧 A/B 批次和私有自测不能作为订阅通道。配置中不得启用 `OKWHIP_AB_TEST_RECIPIENTS`、`BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE` 或通用 SMTP。
3. 维护前备份数据库、私有配置、原镜像摘要、代理代码及宿主防火墙规则。记录已确认但尚未执行的计划，先处理在途批次。密钥备份与数据库分开保管。

## 收件人检查

生产核心保持无 DNS 和无公网出口。负责人主动检查时，仅由现有网页代理向 [Cloudflare DNS](https://developers.cloudflare.com/1.1.1.1/encryption/dns-over-https/make-api-requests/dns-wireformat/) 查询去重后的公开域名，查询 MX，必要时查询 A 和 AAAA。每次最多 50 个域名，并发限制为 3。不会把完整邮箱、邮件内容、收件人姓名或访问凭据交给解析器。代理不可用时不允许核心直接联网。上线前用示例域名复核代理可达性。无法确认的邮箱保留原勾选。检测不能证明邮箱存在。

## 私有配置

在现有生产状态目录放置独立文件 `directmail-smtp-password`，由部署账号持有，权限 `0600`，普通文件，单行 8 至 64 个 ASCII 可打印非空格字符，可带一个末尾换行 LF。通过受控的秘密管理工具写入。禁止复制原 Amanda 客户端密码、后台密码或代理令牌。禁止把密码放在命令行、聊天、日志、代码或环境变量中。

只在该目录的 `runtime.env` 中增加下面两项。示意中的占位符须替换，不能直接照抄。

```dotenv
BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED=true
DIRECTMAIL_SMTP_IPV4=<经复核的杭州SMTP公网IPv4清单>
```

- 按[阿里云 SMTP 服务地址](https://help.aliyun.com/zh/direct-mail/smtp-endpoints)复核 `smtpdm.aliyun.com` 的实时解析，填入 1 至 16 个准确公网 IPv4，用英文逗号连接，无空格、重复、网段或端口。与 `ALIMAIL_SMTP_IPV4` 分开，不能重叠。保留原 SMTP 和 IMAP 清单。
- 核心只读挂载为 `/run/secrets/directmail-smtp-password`。入口自动设置 `BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD_FILE`。勿在配置文件里覆盖路径。关停时核心不挂载真实密码，代理始终无权读取此文件。
- 按[宿主规则手册](host/README.md)同步复核宿主与 broker-guard 两层。仅代理到新增地址的 TCP 465 允许出站。核心不直接出网。代理只接受独立签名路径 `/v1/directmail-submit`，实时 DNS 必须匹配专属清单。由核心验证杭州端点的 TLS 证书，再进行 SMTP 认证。解析变化时重新审核清单，禁止放宽到任意地址。

## 验证和发布

从仓库根目录执行离线回归。发送测试在内存中的模拟服务器完成。

```sh
(cd core && go test -count=1 ./internal/service/brokerhttp ./internal/service/okwhip/outreachsmtp)
(cd deploy/local-ai/broker && python3 -B -m unittest test_outreach_smtp)
(cd qa/production-profile && python3 -B -m unittest test_alimail_profile test_alimail_egress)
```

在 Linux 发布环境核查未执行的防火墙语法测试，使用实际状态目录替换下方路径。遵循[生产操作手册](README.md)，经审核并获准后，在维护窗口同步更新前端、核心、代理、守护规则与宿主规则。先验证，确认通过后才发布。

```sh
python3 deploy/production/launch.py validate /absolute/state
python3 deploy/production/launch.py up /absolute/state
python3 deploy/production/launch.py status /absolute/state
```

先仅用合成数据检查普通 Amanda 入口不变、未订阅名单无法确认、预览能显示正确发件人和回信邮箱。后台配置状态只代表本机配置通过检查。要验证实际收件、鉴权、Reply-To、Message-ID、退订和跟踪，须在获准后使用已订阅的自有测试邮箱，并核对收件箱邮件原文及实际回执。

## 停用和回滚

1. 在维护窗口核对并停止待执行的 DirectMail 计划，保留发信记录。对已提交或结果不明的邮件先核对服务商记录。
2. 将 `BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED` 设为 `false`，删除 `DIRECTMAIL_SMTP_IPV4`。保留原 Amanda 和阿里邮箱设置。同步撤销两层规则中的新增地址，重新执行验证、发布与状态检查。
3. 确认 DirectMail 只允许预览，代理不再开放该路由，核心不再挂载真实密码。核对原邮箱的连接和回复同步。需要回退代码时，恢复相互匹配的镜像、配置及防火墙版本，保留最新退订、禁联和投递结果。停用专属账号时在服务商侧撤销其 SMTP 密码。

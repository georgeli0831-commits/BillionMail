# Amanda 阿里邮箱直发的发布与回滚

默认沿用[阿里邮箱连接验证与只读同步](ALIMAIL.md)，保留私有的五址测试范围。合并代码、保存邮箱、验证连接都不会自动开启客户发送。Claude 审核合并后，发布及开启客户发送仍须分别获准。客户名单由指定负责人自行选择导入，核对后在后台决定是否发送。

## 发布前

1. 备份数据库、私有配置、原核心镜像摘要及生产入口、代理代码。将邮箱密钥与数据库分开妥善保管，保留原五址配置。禁止把账号 ID、收件地址、凭据或退订码写进工单、源码和日志。
2. 核实原 A/B 批次已结案，无在途投递或待重试任务。切换前须在旧模式结案，核对 `SELECT COUNT(*) FROM okwhip_bulk_ab_runs WHERE closed_at=0` 返回 0。核对 Amanda 发件身份、收信地址和回复邮箱。按[退订运行手册](U2-RUNBOOK.md)验收退订、拒收和日志脱敏。阿里邮箱实际投递及签名需用单独获准的自有邮箱核验。历史 HTTPS 服务的测试结果不能代替阿里邮箱验收。
3. 构建同一审核版本的核心、前端、生产入口和代理。核对不可变镜像摘要、来源提交及审查记录。仅发布锁定版时，保留原五址限制，省略所有 `BILLIONMAIL_OKWHIP_AMANDA_*` 项。

## 获准开放后

在服务器私有 `runtime.env` 同一次变更中移除 `OKWHIP_AB_TEST_RECIPIENTS` 并配置以下三项。五址名单与 Amanda 直发互斥。保留原名单的私有备份供回滚。

| 配置项 | 要求 |
| --- | --- |
| `BILLIONMAIL_OKWHIP_AMANDA_ENABLED` | 仅 `true` 开启。核心与代理同时读取 |
| `BILLIONMAIL_OKWHIP_AMANDA_OWNER_ID` | 核实 指定负责人的后台账号数字 ID，为正的 64 位有符号整数。与部署环境的 `OWNER_ID` 无关，仅核心读取 |
| `BILLIONMAIL_OKWHIP_AMANDA_REVISION` | 审核通过的核心构建提交，40 位小写十六进制，与镜像的 `org.opencontainers.image.revision` 一致，仅核心读取 |

- 保持 `BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED`、`BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED`、`BILLIONMAIL_OKWHIP_U1_ENABLED`、`BILLIONMAIL_OKWHIP_BM4_ENABLED`、`BILLIONMAIL_OKWHIP_U3_ENABLED`、`BILLIONMAIL_OKWHIP_U2_ENABLED` 为 `true`。控制台主机为 `console.okwhipwholesale.com`，公开 URL 和 U2 退订来源都必须是 `https://console.okwhipwholesale.com`。
- 保持 `BILLIONMAIL_MAIL_DELIVERY_ENABLED=false`，禁止设置 `BILLIONMAIL_OKWHIP_OUTREACH_ENABLED`。阿里邮箱密钥与令牌继续由文件注入。生产代理只增加单独签名的 `/v1/alimail-submit`，沿用 `smtp.qiye.aliyun.com:465` 和原 SMTP IPv4 白名单。只读 IMAP 继续使用 993。无需新增网络出口。代理不解密 TLS，发件身份、账号和名单权限由核心校验。不得回退 Gmail、Resend 或直连。
- 按[生产手册](../../deploy/production/README.md)先执行 `validate`。获准发布后，在维护窗口同步更新核心和代理并核对健康状态。启动时另检核心可执行文件中的开关、账号和投递标记，以拦截旧二进制。标记检查不能替代构建来源审核。任何一步失败均停止，恢复锁定配置。
- 使用合成数据核对预览、未授权账号拒绝和状态查询。不要通过真实投递接口探测健康。启用开关不会替业主发送，也不会把已拒收或未获许可的客户自动转为可发送。

## 自有邮箱核验及每日上限

- 五址自测可选。仅在获准时给核心配置 `BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE`，值是 `AmandaSelfTest.scope()` 生成的单次承诺摘要。私下生成 32 字节随机盐，绑定到期时间（最多 24 小时）、五个有序且不同的自有地址及固定主题和正文。仅将摘要交给部署程序。请求、盐、名单及链接不得写入日志或版本库。未配置或已过期时拒绝自测。
- 负责人按索引逐封提交。首封受理后在收件箱核实本轮信件、发件身份、回信地址、SPF、DKIM、DMARC 和页脚。后四次提交必须明确确认首封验证通过并附首封回执。未知、被拒、退订或重复均停止。自测占用当日额度，不生成客户许可。核验结束后在下一维护窗口移除可选配置。
- 负责人可在 Amanda 页设置本系统每日上限（1 至 2,000）或恢复原分阶段设置。按 UTC 日期统计。改动留痕，原预览失效，已使用额度保留。保存不会送信。单批最多 50 个，另受服务商企业共享上限、频率及反滥用规则限制。客户名单仍需逐批预览与确认。

## 停用与回滚

先暂停新的提交，核对在途批次，结果不明的邮件不得直接重发。一次性移除上述三项及可选自测摘要，恢复原五址配置。恢复同一套已审核的核心、代理及生产入口后，重新校验配置并重启有关服务。核对原五址锁、代理仅保留验证与只读同步、无新增投递。保留已经签发的退订链接、拒收记录和投递记录。不要用旧数据库覆盖新回执。

## 离线回归

从仓库根目录运行。测试用合成数据、断开引擎的 Compose 配置渲染、临时 Unix 套接字和本机回环服务，无需真实邮箱。Linux 网络命名空间、nft 和特殊文件属主相关用例需要相应测试环境。

```sh
python3 -B -m unittest discover -s qa/production-profile
python3 -B -m unittest discover -s deploy/local-ai/broker
```

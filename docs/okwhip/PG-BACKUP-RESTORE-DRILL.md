# PostgreSQL 本地备份恢复演练

2026-11-30，对应 Claude 276。**本机合成数据演练通过，不是生产备份或全应用灾难恢复验收。** 当前 profile 的 PostgreSQL 17 保持不变，没有升级18、连接服务器、发送邮件或调用提供方。

## 已实际执行

- 使用现有 console 收据固定镜像 `postgres@sha256:f9cf3e1f0066f0eb0c48707d864f0ac5941e9ff454a072077d97a4d278d07d73`，`linux/amd64`，不拉镜像。
- 两个独立、全新 PostgreSQL 实例：network none、无发布端口/host bind、数据和socket在tmpfs、只读root。仅 `docker exec` 访问各自 Unix socket。fixture 使用本地trust；不是生产认证配置范例。
- 实际 server、`pg_dump`、`pg_restore`、`psql` 均为 **17.12**。备份使用PG容器内17版工具，**不使用core镜像内18版工具生成待恢复至17的备份**。
- 源 schema 逐字提取当前应用的12张代表表：原联系人组/联系人/邮件模板3表，以及 sourcing 策略、版本、公司、导入、证据、联系方式、合并建议、潜客、审计9表。各源文件哈希、提取边界和脚本哈希保存在本机收据。
- 填入22行合成数据，含16行非ASCII内容、UTF8、JSONB、HTML、NULL等，实际创建custom archive并恢复至另一实例的空库。

| 校验 | 结果 |
| --- | --- |
| 每张表有序全行内容SHA及行数 | 12张逐项一致，不只比较总count |
| 列定义 | 127项一致 |
| 约束定义 | 31项一致 |
| 索引定义 | 25项一致 |
| 序列状态/属性与实际nextval | 12项一致 |
| FK / UNIQUE / CHECK / NOT NULL实际非法写入 | 4项拒绝，SQLSTATE符合预期，行数据未改变 |
| 非法格式、截断archive恢复 | 均exit1；单事务回滚，空目标库保留0张public表；未标成功 |
| 资源清理 | 按nonce标签核对后按ID删除两个自有容器；剩余0 |

合成备份45,477 bytes，SHA256 `aa2c018a81b326be9fd5835dfbaac0b66a13073d7e0e91b8179f7b2233cc427c`，备份0600，运行目录0700。未上传备份或原始数据。

实际工具语义如下（仅说明已用方法，不是生产可直接执行命令）：

```text
pg_dump --format=custom --no-owner --no-acl <source>
pg_restore --exit-on-error --single-transaction --no-owner --no-acl <fresh-target>
```

`--no-owner/--no-acl`限定同一合成fixture角色的逻辑恢复。本次没有覆盖生产角色/授权、全部应用表、扩展、mail spool、附件、证书、完整卷、PITR/WAL或定时备份保留策略，不推导RPO/RTO。

## 部署 runbook 的工具选择

当前PG17服务端先采用相同固定PG17镜像内的备份/恢复工具，固定格式并保存版本与哈希。core里有18版客户端，不代表用它导出的内容一定可恢复进17；即使统一用psql18也不能改变PG17服务端的SQL能力。[PostgreSQL官方说明](https://www.postgresql.org/docs/18/app-pgdump.html)

若以后选择PG18，需单独审核镜像、PGDATA/volume路径、全新实例初始化及实际恢复；本文不能作为大版本升级或旧卷挂载的许可。

生产部署前还须单独完成：

1. 生产等价完整schema、角色/授权与应用数据的空库恢复，验证应用登录、导入/筛选、MCP权限与禁发状态。
2. PG之外的必需卷/密钥/模板/附件清单及加密保管、恢复顺序；备份与运行凭据分开，不把私钥/真实数据放进公共仓库。
3. 备份调度、保留与失败告警，磁盘/远端存储恢复演练；生产挂载和真实reload另验。未演练不能写成已完成。

[原始结构化收据](validation/pg-backup-restore-20261130.json)与本机 `artifacts/pg-backup-restore-validation/run-0658dc1be1db/result.json` 字节一致；证据脚本 `run.py`、`checks.py`、`fixtures.py` 与 README 留在本机同级目录。收据完整比较before/after并保留负例退出码；脚本是本轮本地Docker fixture，不是经过生产发布审核的通用运维工具。

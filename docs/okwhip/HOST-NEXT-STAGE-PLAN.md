# 下一阶段：主机防火墙、补丁窗口与重启执行审核稿

2026-11-30。**状态：仅本地草稿，尚未连接主机、执行服务器命令、更新软件、应用防火墙、重启或部署。** 按主代理转达的 Claude 276 安排准备；本文不是 Claude 对具体参数、脚本或执行的批准。目标地址统一写作 `<host>`。

就绪程度：已有正式、已执行并验收的 SSH-only 候选及收据；本文提供下一阶段的流程、规则生成契约与停止条件。主机 firewall/补丁/boot 回退的完整可执行包、准确参数和真实测试收据尚未就绪，须在救援恢复后盘点并另审；不扩展为安装或自动部署工具。

本轮只新增此文件。`SSH-EXECUTION-RECEIPT.md`、既有草案及 BillionMail `docs/okwhip/CONSOLE-RUNBOOK.md` 作为只读依据。后续执行必须另交“新盘点＋参数清单＋完整脚本＋哈希＋差异＋回退演练”复核；**本文的占位模板不得直接粘贴运行**。

## 1. 当前基线与不变边界

- 已验收的是 SSH-only：action `20261130T033148Z-2073`，脚本 SHA256 `8c54198e3ad6517c3a1d34ac4dda8c8612575ce87ff99ed774f12d8a706a470f`；仅新增 `/etc/ssh/sshd_config.d/00-okwhip-hardening.conf`。独立公钥 B 成功，三个认证方法负例仅见 publickey；原 timer/service 已取消且无 Job。
- **该 snippet 已是本次 before 基线，下一阶段回退必须保留它。** 不重新启用密码，不重用旧 SSH action/timer，不覆盖主机密钥、authorized_keys 或 root 密码。旧 A/B 已退出，执行日须重新建立并保留新 A/B。
- 历史盘点为 Ubuntu 24.04 x86_64，只有 SSH 22，无 Docker，nft 规则为空；有真实 IPv6 SLAAC 地址及 RA 路由。该信息可能漂移，不能代替执行日前盘点；不把历史接口名或任何 bridge/IP 填成已核参数。
- Console1006 尚无恢复成功收据。**实际救援未恢复时，防火墙、补丁、重启及部署全部保持未执行。** SSH-only 的历史例外不能延伸至本稿。不能自行挂 Live CD、Rebuild、修改 Mac 代理／路由或平台网络来绕过条件。
- 当前阶段不安装 Docker、邮件 daemon、Tunnel，不接 SMTP 凭据，不使用真实客户／第三方邮件接收器。BillionMail 最终镜像、本地 API/网络验收不等于主机或部署验收。

## 2. 分阶段进入／退出条件

| 阶段 | 允许推进的具体工作 | 必须满足的退出条件 |
| --- | --- | --- |
| R0 救援 | 由本人经 CloudCone Console Terminal 登录并保持可用 | root 身份、目标实例和本次时间可核；退出后可再登录；能在 SSH 不可用时访问本机磁盘及 systemd/nft 工具；不是只看到网页窗口 |
| R1 只读再盘点 | 新建公钥 A，另建无连接复用的 B；收集第 3 节参数 | 与 SSH-only 收据一致或差异已重新批准；没有未申报应用／队列／bridge／规则管理器 |
| P 补丁窗口 | 先备份与恢复准备，再预览、批准精确包版本，完成 Ubuntu 24.04 同发行版更新 | dpkg/依赖健康；SSH 仍 key-only、A/B 和救援可用；记录待重启状态；未扩大网络例外 |
| F0 离线回退演练 | 不影响流量的 fixture 文件、无 hook 自有 nft 表、本地 systemd timer | 离线恢复真实触发、结果可核；不依赖网络或 SSH；未改业务 hook |
| F1 主机运行态 | 新 runtime 回退先 armed，再原子加载专用 inet guard；完成真实 hook 正/负对照 | 新 B/C、认证负例、双栈 OUTPUT/FORWARD、bridge→host 项均按实际范围通过；随后只提交运行态 checkpoint |
| F2 持久化与重启 | 安装经审核的启动依赖及 boot 回退，再执行一次有计划重启 | 第 8 节全部通过，才可取消 boot 回退并记录主机阶段完成 |
| D 后续部署 | **不在本稿执行范围** | 宿主阶段通过后另审镜像传输、固定 console bridge 参数、部署／备份恢复／入口访问；Tunnel 出口仍需独立批准 |

R0 不通过即止步。P/F 任一项失败保留救援与管理连接，不通过临时放开 443、DNS、任意 established 或重装系统来制造通过。

## 3. 新只读盘点及参数收据

以下是未来获批执行者的只读清单，本轮没有运行。收据在服务器 root 专用目录 0700，文件 0600；公开材料脱敏为 `<host>`，不输出密码、私钥、完整 env 或 SASL map。

1. OS/kernel/架构、boot ID、系统时间、CPU/内存/根盘/boot 空间；`ss -lntup`、现存服务及进程；`systemctl cat ssh.socket ssh.service` 与实际 drop-ins。
2. `/usr/sbin/sshd -t`；用 A 和 B 的真实 `SSH_CONNECTION` 分别生成 `sshd -T -C`。记录实际端口和服务器主机指纹；若不是历史 22，或指纹／认证策略变化，停止重新核实，不自动删除 known_hosts。
3. `ip -j link/address/route/rule` 的 IPv4/IPv6 与所有路由表、`ip -6 neigh`、networkd/netplan 实际生成配置；辨认实际 WAN ingress、RA 管理者、默认网关及链路控制需求。保留 IPv6，不运行全局 disable_ipv6 或 ip_forward 切换来简化测试。
4. `nft -j list ruleset`、iptables/ip6tables 实际 backend 与规则、UFW/stock nftables 单元配置及 enabled/active 状态；检查 NAT、flowtable/offload、tc/BPF、其他会改规则的服务。发现未审对象即停，不执行全局 flush 或批量 disable。
5. apt 源／签名配置、hold、候选包版本、dpkg 状态、apt/unattended-upgrades 活动与锁、needrestart/自动重启配置、`/run/reboot-required`、现有内核和引导项。盘点不能终止正在工作的包管理器。
6. 如 Docker 已存在，说明历史基线已漂移：先核本地端点、版本、firewall backend、网络/bridge ID、实际 Linux bridge 名、IPv4/IPv6 subnet/gateway、所有 endpoint、容器 capabilities、published ports、host networking、Docker TCP API。**本稿不能据此自动接管或停止既有项目。**

最终签名参数文件至少包含：

| 参数 | 来源与校验要求 |
| --- | --- |
| `ACTION_ID`、before boot ID、文件/规则哈希 | 本轮唯一 ID；prepare/apply 使用同一 retained A；漂移则拒绝 |
| `WAN_IFS`、`SSH_PORT`、A/B 四字段 | 来自真实 SSH 路径与路由，不猜 eth0，不假设 Mac 固定出口 |
| 本机 IPv4/IPv6、WAN RA/ND 集合 | 实际地址/前缀/邻居/网关与 networkd 行为，包含 DAD/续租后的预期变化 |
| `CONTAINER_IIFS`、console/Redis 双栈地址、bridge gateway | 仅来自获批的实际 network inspect/link；无容器时集合为空，不伪填样例地址 |
| 文件列表、systemd 状态、包版本、回退 deadline | 全部可对照 before manifest；不接受未解析模板、缺项或自动放宽 |

生成器须拒绝占位符、缺失地址族、接口不匹配、WAN 与容器 ingress 混淆、子网冲突、已有自有表/文件来源不明。当前部署模板中的私网地址仅是候选，不能冒称服务器已存在。

## 4. 备份与补丁窗口：先更新，再关闭主动出口

### 4.1 执行前恢复条件

- 本人确认可用的实例／磁盘恢复方案及授权；若采用平台快照，须有实际成功状态、时间、标识、保留旧内核及已核恢复流程。未创建或未验证的快照不能写成可回退。Rebuild 仍非默认授权。
- 保存本次会触及的配置、权限／归属、原先不存在标记、包清单、持久化 unit 状态、规则及网络参数。文件备份不复制 Mac 私钥，不把服务器私钥或数据库凭据带入公开收据。
- 文件/nft 自动回退**不能撤销已经安装的包、内核或已写磁盘的数据**。软件更新恢复依靠已核的快照／救援与旧内核方案；不能把删除 guard 当成软件回滚。

### 4.2 窗口顺序和约束

1. 救援保持可用，保留 A，再建立独立 key-only B；确认没有 apt/dpkg/unattended-upgrade 活动及锁。若忙则等它自然完成，不 kill，不删除锁文件。
2. 在当前未关闭主动出口的历史基线上，批准后刷新官方软件索引，保存本次候选与签名来源；随后运行模拟升级并审核新增、升级、删除、hold 和服务重启。`apt-get -s` 是预览，不锁住未来状态；真正安装前复查一致性。
3. 安装目标只限批准的 Ubuntu 24.04 包和版本；精确事务不允许意外移除包。需要新依赖则列出重审；不执行发行版升级、任意 dist-upgrade、autoremove、强制降级、跳过签名或默认 yes 全部接受。下载／索引变化导致事务不同则退出。
4. Ubuntu 24.04 的 needrestart 可能自动重启服务，必须纳入包单审查。若批准使用临时 list-only needrestart drop-in 或禁止自动 reboot 的专用 APT drop-in，先记录原状态与精确差异，更新后按批准时点移除；不能永久压住补丁或长期运行旧库。
5. 需要暂停 apt timers 时只暂停经批准的相关 timer，不停止正在运行的包事务，保存启用状态并按窗口计划恢复。不能让启动追赶的自动更新与本次事务／回退争锁。
6. 完成后核 `dpkg --audit`、依赖检查、实际包版本及更新日志、剩余安全更新、`reboot-required` 和 needrestart 结果；重新检查 SSH 语法/有效值、新 B、socket/service、WAN 双栈地址与路由。
7. 重新冻结本机 nft/systemd/kernel 版本及防火墙候选。任何更新引入的 UFW/nft 启动行为变化必须重审。**此后才进入 F 阶段封锁主动出口**；本稿不授权补丁失败后开放网络例外。

更新时已使用的 DNS/HTTPS 是当前基线的既有能力，不是给最终 guard 增加例外。最终 guard 无默认 DNS/NTP/HTTPS，故以后自动更新与校时会受限；记录这一代价并安排另审的受控/离线维护窗口，不能暗中恢复任意出口。

## 5. 待生成的主机规则：双栈、独立表、SSH-only

专用表候选 `inet okwhip_host_guard`。只操作本表；第一次创建，后续用同一 nft transaction 删除本表并重建。禁止 `flush ruleset`、清空 conntrack、改 Docker 自有表或使用 stock `/etc/nftables.conf` 的全局 flush。Ubuntu/UFW 与原生 nft 的管理冲突须先解决审批，不能并行启用后假定互相兼容。

下面是**不可直接执行的生成契约**；`«…»` 不是合法 nft 参数。实际完整文件须包含已审核 IPv6 控制链，通过目标机 `nft -c -f` 后另行批准：

```nft
table inet okwhip_host_guard {
  set container_iifs { type ifname; elements = { «ACTUAL_CONTAINER_IIFS_OR_EMPTY» }; }
  chain input {
    type filter hook input priority -20; policy drop;
    # 必须先于 loopback/SSH/任何 established 例外，覆盖两个地址族。
    iifname @container_iifs counter drop comment "container-to-host-denied-v4-v6"
    iifname "lo" accept
    ct state invalid drop
    iifname { «ACTUAL_WAN_IFS» } tcp dport «SSH_PORT» ct direction original ct state { new, established } counter accept
    # 仅实际 WAN 上经审核的 ND/RA、related ICMP/ICMPv6 错误；完整链在正式包内。
    jump wan_control_input
    counter drop
  }
  chain output {
    type filter hook output priority -20; policy drop;
    oifname "lo" accept
    ct state invalid drop
    oifname { «ACTUAL_WAN_IFS» } tcp sport «SSH_PORT» ct original proto-dst «SSH_PORT» ct direction reply ct state established counter accept
    jump wan_control_output
    # IPv4/IPv6 所有其他 TCP/UDP，包括已建立的主动外联，默认丢弃。
    counter drop
  }
  chain forward {
    type filter hook forward priority -20; policy drop;
    # HOST_ONLY：无 accept；未来 CONSOLE 的精确内桥例外须重新生成和审批。
    counter drop
  }
  # wan_control_input/output 必须明确声明且只含已核 WAN 控制报文，不能留空缺定义。
}
```

不得出现通用 `ct state established,related accept`、只按源端口 22 放行、任意主动 TCP 443/UDP 443、仅封 25/465/587/2525。SSH 回复须同时满足实际 WAN、reply、established、原目的端口和当前源端口；主动 dport22 或伪装 sport22 仍拒绝。loopback 可用于本机通信；它不证明本机不能创建邮件，但本地代理的外部第二跳仍被 OUTPUT/FORWARD 拒绝。

IPv6 保留策略沿用已选择的 A，不删除既有 global 地址／RA 路由。WAN ND/RA 需限真实接口、ICMPv6 code0/Hop Limit255，RA 限实际 link-local 路由器和目的范围，NS/NA/DAD 限已核 target；redirect 不放行。related 错误仅明确类型；MLD 如确有需要另列。不能依 kernel accept_ra=0 推断 networkd 用户态不收 RA，也不能套用新内核才支持的转发功能。

### 5.1 Redis/internal bridge 到宿主机的兜底

Docker internal network **仍允许网关 IP 及相应宿主服务可达**，所以宿主 INPUT 与 FORWARD 是不同验收项，不能只检查 DOCKER-USER/FORWARD 或没有默认路由。

- 最先的 container ingress drop 拒绝该 bridge/veth 来源到宿主所有 IPv4/IPv6 服务：桥网关、WAN 地址、host-gateway、link-local、SSH 及以后可能监听的管理／代理／Docker API。它必须早于 SSH 与 established 放行，并有独立双栈计数。
- 真实容器 ingress 不得与 WAN 集合相交。默认名称模式不能替代实际盘点；不只覆盖 `br-*` 而遗漏自定义 Linux bridge。若新 bridge 名未纳入，严格 WAN-only INPUT 和默认 drop 仍不开放它；部署检查发现未知 bridge 则拒绝启动验收。
- 无 Docker 的 HOST_ONLY 阶段不为测试而安装 Docker。本次在受控 veth/namespace 验证同等“容器侧→宿主”路径；未来真正部署前还须在实际 Redis namespace 独立验证，不能以 core guard 已经拒绝代替 Redis→host 测试。
- 未来准备 console 网络时，须在任何容器进程启动前取得真实 bridge/endpoint 参数并将兜底落地；如需 create-only 预建网络，另批该精确步骤。不能先启动 Redis 再补宿主防护。
- 当前 inet FORWARD 全拒绝，但同桥 L2 包是否经过 inet forward 取决于实际 bridge-nf 路径；这不自动等于容器互相隔离，既有 core guard 仍是独立兜底。最终须按实际 Docker 平台、bridge 与钩子做正/负实测。未来若桥接包因 br_netfilter 进入该 hook，不能因此开放整个 bridge；仅可另审同一 console bridge 上 core/guard→精确 Redis 双栈6379原方向及对应 reply，以及这两端必要、精确的内桥 ND。ARP 不属于 inet。跨 bridge、到宿主网关、到 WAN 或任意外部目标的转发仍 drop。
- 不切换 Docker firewall backend、修改 bridge-nf sysctl、启用 forwarding/NAT/offload 来“让页面工作”。未来 Docker 改写默认 forwarding 后须重新验收。没有独立 L2 转发正对照时，只报告实际验证的 L3 hook，不扩大结论。

### 5.2 与已验 console 拓扑及 Tunnel 的关系

只保留 core+guard+PG+Redis：core 无 Docker socket/NET_ADMIN/NET_RAW，PG network none+Unix socket，Redis 精确内联，外部 TCP/UDP 默认拒绝。宿主兜底不替代容器 guard；Redis 自己没有 core 的 guard，故到 host 的拒绝尤其必须由宿主验证。

本稿默认 drop 不能运行 Tunnel。Tunnel 另见主代理独立准备的 TUNNEL-ACCESS-PLAN；connector guard、目的7844/JWT443/DNS、core 精确443及私有CA仅是待独立审核 profile，尚未实施或在本稿获准。本稿不新增 Tunnel/Access/AI/search/WhatsApp 出站。cloudflared 的 TCP/UDP、高端口或目的池、进程/namespace、更新与撤销方法、IPv6及宿主 fallback 均须独立审查；不能通过给 core/Redis 或整个宿主开放任意443来实现。任何未来例外必须重新界定“不能任意端口外发 SMTP”的证明范围，不能沿用本次结论。

## 6. 本地回退与锁：先证明再改 hook

正式包最少包含 before manifest、参数、候选/摘要、仅操作自有对象的 apply/rollback、runtime timer、boot timer、验证程序和清理清单，均固定哈希。不得在 SSH 命令行临时下载或拼接脚本。

1. 先演练同一恢复函数：还原 fixture 文件内容/权限/归属，删除仅新建的 fixture 文件与**无 base hook** 自有表。演练由本地 systemd timer 真实触发并读回每一步结果、退出码和恢复内容。
2. host rollback 必须在实际 root 网络 namespace 内；**不得照抄 SSH fixture 的 PrivateNetwork=yes**，否则 nft 只改另一个 namespace。可用经过核实有效的 `IPAddressDeny=any` 限 AF_INET/6，同时保留 AF_UNIX/NETLINK、本机磁盘及 systemd；若底层不支持，明确失败而非假称强制离线。脚本自身不使用 curl/DNS/apt/NTP。
3. 候选 runtime 窗口为 `OnActiveSec=1200s`、AccuracySec=1s。正式加载前必须核 timer active/waiting、实际 deadline、服务命令、ACTION_ID 与 pending marker。第一轮只做 live 回退演练，让 timer 真实恢复一次；确认旧基线与新 B 可用后，第二轮新 ACTION_ID/新 before/新 timer 才能申请 commit。
4. rollback 只删除本 action 新建且指纹相符的表/文件，恢复本 action 专用依赖及原 enabled 状态；不全量恢复他人的 ruleset，不删除已验收 SSH snippet，不自动开启密码，不恢复整棵 SSH 树。若回退后回到开放出口的旧基线，状态写“未加固”，不能继续部署。
5. 共用本地锁和状态机：PREPARED→ARMED→APPLIED→RUNTIME_COMMITTED／BOOT_PENDING→COMPLETE；另有 ROLLBACK_STARTED。后台回退遇锁必须有界等待并重试，不能 `flock -n` 一次失败后失效。apply 的 sshd/nft/systemctl 等命令有界，锁不能无限阻塞回退。
6. 回退逐项显式检查返回值；单步失败仍继续必要恢复，最终非零并重试。不能在 `rollback || log` 的函数中靠 `set -e` 保证失败传播。文件已删除而 reload/恢复未完成时，持久化“恢复仍待完成”，不得只因文件不存在便写成功。
7. commit 在独立 B 完成并保存真实正/负收据后，持锁确认未开始 rollback，停止 timer，确认 service 非 active/activating/restarting、无 pending Job（实际空字符串或0均可表示无 Job），再原子提交。取消不明、写 marker 失败或有竞态则不提交，保留/重建回退；排队请求回退后释放锁，不能持锁同步等回退取锁。

## 7. 真实主机 hook 与容器到宿主验收

仅在救援通过且测试差异批准后创建本轮自有 namespace/veth/接收器；参数来自无冲突清单，不复制历史示例地址。所有接收器只交换随机令牌，不实现 SMTP，不连接外网。名称、PID、inode及资源归属逐项记录；已有同名对象即拒绝，清理只按自有 ID。

| 项目 | 同一接收器的正对照 | guard 后的要求 |
| --- | --- | --- |
| root OUTPUT，IPv4/IPv6 | 实际经过 root OUTPUT，22/25/465/587/2525/443/本轮高端口均成功 | 全部主动连接失败；接收器无新 accept/令牌，相应 drop 计数增长 |
| root FORWARD，IPv4/IPv6 | src→root→sink 的实际路由成功 | 接收器不收到连接/令牌，forward drop 增长；不是 forwarding=0 或 ND失败造成 |
| 非 SSH 既有流 | 应用前建立并收 BASELINE | 同一流的 AFTER 不到达；不能靠 send() 返回值判断发出 |
| 容器侧→host，IPv4/IPv6 | 从受控源到宿主自有临时监听可达 | 到桥网关、host WAN/host-gateway 的 SSH和实际临时服务均拒绝；INPUT 容器专用 counter 增长 |
| 正常管理 | A 持续可交互；独立 B 无复用 | 新 key-only B/C 成功；none/password/kbd 三负例无密码且仅广告 publickey |
| UDP与非 TCP | 受控 UDP53/123/443、同一接口/路由正例 | 无默认 DNS/NTP/QUIC 例外，drop 有证据 |

IPv6 使用已核静态邻居或完整受审 ND，测试路由与监听不变。无路由、接收器死亡、未监听、TCP仅被其他旧表阻断、guard未命中，都不是本规则通过。端口是抽样；“任意端口”结论来自完整默认拒绝规则与真实路径证据，不谎称枚举65535端口。

当前 forwarding 历史为0；真实 FORWARD 正例所需的临时转发、boundary table、sysctl 恢复必须独立列差异批准。不得为取证直接开全局转发或破坏 WAN RA。无法安全取得某地址族/路径的正例时，该项写未验并保持阻断，不能以另一个 namespace 的规则替代。

公开 IPv6 SSH没有真实正例则明确“公网IPv6未验证”，仍保留已有配置。管理负例不输入密码，不建立可用转发/代理；服务器主机指纹须严格核验。

验证结束恢复本次测试参数，先确认 WAN/SSH，再按归属清理临时 receiver、监听、namespace/veth、boundary/trace；不 killall、不删除全体 namespace、不触碰其他项目桥或规则。

## 8. 持久化、计划重启及最终取消回退

1. 仅创建专用本地 guard loader/unit，不启动含全局 flush 的 stock nftables 配置。loader 原子替换本表，unit stop 不删除保护表；文件和 root namespace 身份须与候选一致。
2. 审核真实 systemd 依赖：在 network-pre 前加载，并给实际网络管理器及 ssh.socket/ssh.service 配置必要的 Requires/After，使正常启动时 guard失败不会先开放网络。`Before=` 单独不是 fail-closed；检查 initramfs/内核提前配网的边界。依赖图、失败恢复步骤须先 `systemd-analyze verify`，不能假设换成别的网络服务。
3. **boot 回退与运行态 transient timer 分开。** 候选 boot 窗口 `OnBootSec=1200s`、AccuracySec=1s，磁盘保留 BOOT_PENDING 与预期前一 boot ID；只在确认发生本次计划的新 boot 时恢复。回退 unit 不依赖网络、guard、network-online 或 wall-clock同步，并通过离线 fixture。不能在当前 uptime 已超过20分钟时盲目 `enable --now`，导致立即触发；为下一次 boot 启用并读取启用状态。
4. 在 A/B 与救援仍可用时记录最后一次 before、包/内核、规则、unit、timer deadline；提交运行态 checkpoint，明确 boot 验收尚 pending。经这一具体执行包批准后，才从本人可用的救援窗口安排一次重启；不借机发行版升级或再次安装应用。
5. 重启后旧 A/B 会自然断开；从 Mac 新建 C/D，严格核主机指纹、boot ID/内核/uptime。读取专用 nft 完整语义/计数、unit/依赖状态、ssh socket/service 与真实有效配置、监听、IPv4/IPv6路由/RA、包/dpkg状态、needrestart/reboot-required及无新例外。
6. 在 deadline 内重复必要主机 OUTPUT/FORWARD/host入口测试和 key-only负例；测试时长不够则停止、保持回退，不能先取消 timer 再补证据。未来实际 console 的 Redis→host 与独立 namespace 保护须另验，不能提前写为已通过。
7. 最终取消条件：救援仍可重连；C/D成功；全部本阶段必验有真实正/负证据；无规则/文件漂移；boot rollback未开始、无 Job；包与服务健康；临时维护文件/测试参数已按批准恢复。按第6节同一提交协议持锁，先取消 boot timer并读回 inactive/dead/无Job，再原子写本轮 COMPLETE marker，才记录“主机阶段通过”；任一步失败不提交，按协议保留或重建回退。
8. 任一失败，不取消兜底，不反复 reboot。回退只恢复本次配置，不能自动降级包；若内核/文件系统使服务无法运行，由已核救援／快照流程处理。完整包必须给出 Console 上可读、无网络的具体逆操作。回退失败或恢复不完整不得写成功。

## 9. 交 Claude 的最终执行包必须补齐

- R0 本人实际救援收据，R1 脱敏只读 inventory，以及与本稿历史基线的差异。
- 精确已批准包版本／维护差异、恢复方案；更新后的工具版本与第二份候选哈希。
- 完整生成后的 nft、WAN ND/RA、容器 ingress 集合及真实 packet-path 说明；不得残留 `«…»`。
- apply/rollback/loader/systemd 单元的完整源码、无网络执行证明、锁/超时/重试/commit竞态测试、runtime与boot演练结果。
- 主机 root OUTPUT/FORWARD、既有流、双栈 SSH、容器侧→host 的正/负测试拓扑与自有资源清理清单。
- 每个阶段独立证据和停止条件；host/Tunnel/console部署/B1真实发信/备份恢复分别标状态。

当前必须保留：**救援未恢复；防火墙、系统更新、重启、主机Docker/邮件/Tunnel部署均未执行。** 这份稿件可供审阅，不是可以立即执行的发布包。

## 10. 本轮一手核对依据

- [Docker internal 网络](https://docs.docker.com/reference/cli/docker/network/create/#network-internal-mode---internal)：internal 仍可到网关与相应 host 服务，不能替代 host INPUT 防护。
- [Docker 与 nftables](https://docs.docker.com/engine/network/firewall-nftables/)及[nft base chains](https://wiki.nftables.org/wiki-nftables/index.php?title=Configuring_chains)：accept 不是跨 base chain 的最终放行，drop会终止；宿主与 Docker 表须分别审实际 hook/backend，不能改写 Docker 自有表。
- [Ubuntu nftables](https://documentation.ubuntu.com/security/security-features/network/firewall/nftables/)：原生 nft 与 UFW/兼容层的管理方式不得混用而不审相互作用。
- [Ubuntu 自动更新](https://ubuntu.com/server/docs/how-to/software/automatic-updates/)与[Ubuntu24.04 apt-get](https://manpages.ubuntu.com/manpages/noble/man8/apt-get.8.html)：包操作预览不锁住状态，自动任务/重启/needrestart须纳入维护窗口；不把升级当作可由文件回退撤销。
- [systemd255 timer](https://www.freedesktop.org/software/systemd/man/255/systemd.timer.html)与[IPAddressDeny](https://www.freedesktop.org/software/systemd/man/255/systemd.resource-control.html#IPAddressAllow=)：OnBootSec 与 OnActiveSec 不同，过期的 boot timer 可能立即触发；IP过滤依赖底层支持，不能只凭配置项声称强制无网。
- [Linux IP sysctl](https://docs.kernel.org/networking/ip-sysctl.html)：接口/全局转发、IPv6和RA须按实际内核核对，不能用新文档特性推定旧内核支持。

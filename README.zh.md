<picture>
  <source media="(min-width: 720px)" srcset="docs/readme/hero-zh.svg">
  <img src="docs/readme/hero-zh-phone.svg" width="100%" alt="Dunvex：万线归一。九条协议线路通向一道过滤墙，闸门逐一关闭，仍然畅通的线路继续通往 Dunvex 和它背后的世界。">
</picture>

<p align="center">
  <a href="README.md">English</a> &nbsp;&nbsp;|&nbsp;&nbsp; <a href="README.fa.md">فارسی</a> &nbsp;&nbsp;|&nbsp;&nbsp; <a href="README.ru.md">Русский</a> &nbsp;&nbsp;|&nbsp;&nbsp; <b>简体中文</b>
</p>

<h3 align="center">应对封锁与断网的 VPN 面板</h3>

<p align="center">
  一条命令，就能在一台干净的 Linux 服务器上搭好完整的 VPN 服务：41 个协议预设；每位客户一条链接，所有服务器通用；还有为只剩 DNS 或 Ping 的日子准备的隧道。
</p>

<p align="center">
  <a href="https://github.com/pedramrj/Dunvex/releases/latest"><img src="https://img.shields.io/github/v/release/pedramrj/Dunvex?style=flat-square&label=release&labelColor=16181c&color=2f6af0" alt="最新版本"></a>
  <a href="https://github.com/pedramrj/Dunvex/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/pedramrj/Dunvex/ci.yml?branch=main&style=flat-square&label=tests&labelColor=16181c&color=2f6af0" alt="测试"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--only-2f6af0?style=flat-square&labelColor=16181c" alt="许可证：AGPL-3.0-only"></a>
  <a href="#安装"><img src="https://img.shields.io/badge/linux-amd64%20%7C%20arm64-2f6af0?style=flat-square&labelColor=16181c" alt="Linux，amd64 和 arm64"></a>
</p>

```bash
bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh)
```

<picture>
  <source media="(min-width: 720px)" srcset="docs/readme/tour-zh.svg">
  <img src="docs/readme/tour-zh-phone.svg" width="100%" alt="Dunvex 面板导览：地图与地球仪上的实时网络、以线路呈现的每个协议、从伊朗和俄罗斯境内进行的协议检测、用户、客户在手机上看到的专属页面，以及数据分析。">
</picture>

<p align="center"><sub>真实的面板，数据为示例。</sub></p>

## 为什么选择 Dunvex

- **一个端口。** 只要 TCP 443 空闲，面板、订阅页面和 Reality 就共用它。不知道你的秘密路径的访客，只会看到普通的 404，或 Reality 借用的那个网站。
- **从境内实测。** 受审查国家境内的中转会从当地网络测试你的 TCP 配置，测到 TLS 握手为止。哪一条在当地被封，你的 Telegram 机器人就会告诉你。
- **按运营商排好顺序。** Dunvex 会统计各条 Xray 和 sing-box 配置在每家运营商上实际跑了多少流量，直连和经中转的都算；用户用哪家运营商，就把在那家跑得最好的配置排在最前面。
- **断网之前就已备好。** DNS 隧道、Ping 隧道、有多条通道随时接替的 Bridge，以及离线应急包，都在等着用得上它们的那一天。
- **每位客户一条链接。** 服务器和中转用一条命令即可加入。订阅保持不变，用量、设备和限额统一计算。
- **搬家不用换链接。** 从 3X-UI、Marzban 或 Hiddify Manager 的备份导入用户，连同限额和用量。等原来的域名和端口指向这台服务器，用户手里的订阅链接就能继续打开。
- **自带商店。** 套餐、银行卡转账凭证、加密货币、代理商、免费试用、Telegram 机器人和客服收件箱。
- **你的用户始终是你的。** 用户 IP 的归属地在你自己的服务器上查询；仍在开发中的 Dunvex 应用直接从这台服务器接收通知，不经过 Google 或其他服务。

## 安装

以 root 身份运行上面的命令。支持 Ubuntu、Debian、Fedora，以及 9 或更新版本的 CentOS Stream、AlmaLinux 和 Rocky Linux，架构为 amd64 或 arm64。

1. 整个过程都看得见：步骤、正在运行的代码，以及每条命令的输出。完成的部分变绿，失败的部分变红并说明原因。安装程序会检查服务器，下载并校验发布文件，配置 PostgreSQL、代理内核和网络；如果启用了 ufw 或 firewalld，还会开放端口。
2. 最后给出一个**一次性设置链接**，终端至少有 26 行、50 列时，还会显示它的二维码。打开链接，设置你自己的用户名和密码，不需要复制任何自动生成的密码。
3. 面板起初以普通 HTTP 运行。先在**域名**页面为你的域名或服务器 IP 申请证书，再到**设置**中开启 HTTPS。
4. 添加用户，把链接发给他。八个不需要域名的协议已经开启：TCP 443 上的 VLESS Reality、Reality XHTTP、TrustTunnel 和 Telegram 代理，UDP 443 上的 Hysteria2，各占一个端口的 AmneziaWG 和 Mieru，以及 xICMP Ping 隧道。

<picture>
  <source media="(min-width: 720px)" srcset="docs/readme/terminal.svg">
  <img src="docs/readme/terminal-phone.svg" width="100%" alt="终端中的 Dunvex：一条命令分十步装好面板，屏幕上显示正在运行的代码和输出，随后 dunvex menu 打开控制中心，实时显示服务器负载、流量、用户、分析和协议。">
</picture>

<p align="center"><sub>一次真实的安装（有剪短），以及使用示例数据的 SSH 菜单。</sub></p>

在面板所在的服务器上，`dunvex menu` 会打开控制中心；root 通过 SSH 登录时它也会自动启动。在这里可以添加用户、续费、增加流量，并显示带二维码的链接。十个分区对应按键 <kbd>1</kbd> 到 <kbd>0</kbd>，<kbd>Ctrl</kbd>+<kbd>P</kbd> 打开命令面板，<kbd>?</kbd> 显示按键说明，卸载 Dunvex 或删除用户之前会先请你确认。在手机的 SSH 应用里，它在 40 列宽的屏幕上一次显示一页：用编号、带下划线的字母或点按来打开分区，<kbd>Space</kbd> 显示更多，<kbd>q</kbd> 返回。

<details>
<summary><b>更新、添加服务器、卸载，以及其他安装方式</b></summary>

<br>

在安装命令末尾加上以下参数之一：

| 参数 | 作用 |
| --- | --- |
| `update` | 安装最新版本。 |
| `node` | 让这台机器成为又一台服务器。完整命令连同一次性代码由**服务器 › 添加服务器**给出。新服务器会主动连接你的面板，因此加入时不需要在它上面开放端口。 |
| `uninstall` | 先把数据库备份保存到 `/root`，再移除 Dunvex。PostgreSQL 及其数据库会留在服务器上。 |

下面这些放在安装命令前面：

| 设置 | 作用 |
| --- | --- |
| `DUNVEX_USER`、`DUNVEX_PASS`、`DUNVEX_PORT` | 事先给出用户名、密码和面板端口，装完后不再询问。 |
| `DUNVEX_DB=postgres://…` | 使用你自己的空 PostgreSQL 数据库。 |
| `DUNVEX_BINARY=/root/dunvex` | 服务器下载不了 Dunvex 时，安装你自己拷贝上去的程序文件。内核仍从 GitHub 下载。 |
| `DUNVEX_PLAIN=1` | 纯文本输出，没有颜色和动画。 |

安装途中如果连接断开，再运行一次同样的命令，安装就会接着往下进行。

在服务器上，`dunvex info` 会再次显示还没用过的设置链接；`dunvex login-menu off` 让菜单不再随登录启动。进不去面板了？`dunvex admin <username>` 会把所有者账户的用户名改成这个名字，设置新密码，并关闭它的两步验证。

</details>

## 协议

共 41 个预设，其中 30 个稳定，11 个为测试版；已使用 Xray 26.11、sing-box 1.14、mtg 2.3、amneziawg-go 3.1、mita 3.39 和 TrustTunnel 1.3 测试。

| 类别 | 预设 |
| --- | --- |
| **Reality** | VLESS 搭配 Vision、Vision (universal)、XHTTP 或 gRPC；Trojan |
| **TLS 与 CDN** | VLESS 走 XHTTP、WebSocket、HTTPUpgrade 或 gRPC；Trojan 走 TLS 或 WebSocket；VMess 走 WebSocket，可带或不带 TLS；后量子 VLESS Encryption 走 XHTTP |
| **QUIC 与 UDP** | 基于 Xray 或 sing-box 的 Hysteria2，支持端口跳跃和 Salamander 或 Gecko 混淆，在 sing-box 上也可以改用伪装网站；TUIC v5；VMess 走 mKCP |
| **VPN** | AmneziaWG 3.1 和 2.0、WireGuard、基于 UDP 或 TCP 的 OpenVPN |
| **形似 HTTPS** | NaiveProxy、AnyTLS、ShadowTLS v3、TrustTunnel、MASQUE |
| **Shadowsocks 与代理** | Shadowsocks 2022、用于 Outline 的 Shadowsocks、SOCKS5、HTTP |
| **应对断网** | 共用 53 端口的 DNS 隧道（XDNS、dnstt、Slipstream、VayDNS），以及 xICMP Ping 隧道 |
| **其他** | 基于 TCP 或 UDP 的 Mieru、SSH、MTProto Telegram 代理，以及供 Dunvex 应用使用的 Velox |

测试版：OpenVPN、四种 DNS 隧道、xICMP、VLESS Encryption、VMess 走 mKCP、MASQUE 和 Velox。有两个预设还在等待流量测试：NaiveProxy 和 VayDNS。各协议可用的应用、限制和测试情况见[协议](docs/PROTOCOLS.md)。

**入口网络**可以位于用户与你的服务器之间：过滤系统只看得到这个网络；出口地址仍是你服务器的地址，用量照常统计，流量限额照常生效。在支持链式代理的应用里，流量先经过 Psiphon、WARP、Tor 或你自己的代理，再到你的服务器（Psiphon 和 Tor 仅限 Hiddify）。Cloudflare Tunnel 或 Worker 承载 CDN 协议，不需要专门的应用。

## 网络关闭时

网络是一级一级关闭的，每一级 Dunvex 都有准备。

| 还能通什么 | Dunvex 走什么 |
| --- | --- |
| **大部分流量**，黑名单上的除外 | Reality、Hysteria2、AmneziaWG 等；在该用户的运营商上实际跑过流量的排在前面 |
| **一周比一周少**，境外地址陆续被封 | 经 CDN 优选地址或入口网络的配置、境内中转，以及分布在多个境外地址上的 Bridge |
| **只剩白名单** | 使用中转自有境内域名的应急配置；流量由 Bridge 以 TLS 经 CDN 或仍被放行的中转送到境外 |
| **只剩 DNS** | XDNS、dnstt、Slipstream 和 VayDNS，经由你选择的 DNS 解析器，公共的或境内的都行，只要它还能解析境外域名 |
| **只剩 Ping** | xICMP 隧道，以及走 ICMP 的 Bridge |
| **什么都不通** | 没有软件能穿过已经关闭的网关。境外服务器会不断尝试重新连接各自的中转，一旦有路可走，连接就会恢复 |

处于 Bridge 模式的中转会监视自己所在的网络。当网络收紧到白名单或彻底关闭时，它会唤醒备用通道和用户手里已有的应急配置。每位用户都可以提前保存**应急包**：一个离线文件，包含这些线路、需要安装的应用，以及如何连上 Psiphon 和 Tor。延伸阅读：[为断网做好准备的中转](docs/SHUTDOWN-RELAYS.md)和[应急包](docs/EMERGENCY.md)。

2026 年 12 月在伊朗的一条家庭宽带上实测，经中转和 Bridge 到德国：fake TCP、UDP 和 Ping 都开放时，Reality 的速度为 3.5&nbsp;MB/s；我们切断前两者、只给 Bridge 留下 Ping 之后，为 2.5&nbsp;MB/s。同一条线路直连德国为 4.5&nbsp;MB/s。测试方法和全部数据见 [Bridge](docs/BRIDGE.md#across-the-real-border-december-2026)。

## 内部结构

<picture>
  <source media="(min-width: 720px)" srcset="docs/readme/layers-zh.svg">
  <img src="docs/readme/layers-zh-phone.svg" width="100%" alt="展开后的 Dunvex 分为三层：面板；装有各引擎的主板（Xray、sing-box、AmneziaWG、Mieru、MTProto、TrustTunnel 和 Dunvex Core）；最下面是服务器和中转。">
</picture>

面板、用户页面、商店、Telegram 机器人和 API 都在同一个 Go 程序里，数据库用 PostgreSQL。外部代理内核各自以独立进程运行，由 Dunvex 配置、监视和重启；SSH、dnstt 和 Velox 则是内置的。服务器和中转以 agent 身份运行同一个程序，通过双向 TLS 和固定证书（certificate pinning）与面板通信。面板宕机时，它们靠自己的数据副本继续服务，等面板恢复后再补报用量。

项目也有自己的引擎。**Dunvex Core** 由三个引擎组成：Velox 和 Nox 共用一个会话层，具备前向保密、自适应丢包恢复，以及每次安装都不同的填充；Lynx 将负责在两者之间做选择。

| 引擎 | 职责与现状 |
| --- | --- |
| **Velox**<br>迅捷 | 平常的日子：形似 HTTPS 的 TCP 和端口跳跃的 UDP 合为一个会话，谁来探测 TCP 端口，看到的都是一个真实的网站。<br>**测试版**，仅服务器端：在 Dunvex 应用发布之前，没有应用能使用它。 |
| **Nox**<br>黑夜 | 最糟的日子：一个会话同时走 Ping、DNS、CDN 和 UDP。<br>**实验室阶段**；目前由 Bridge 承担这项工作。 |
| **Lynx**<br>锐眼 | 读取两者的测量结果，判断网络关到了哪一级，并调度流量。<br>**实验室阶段**，尚未接入中转。 |

设计、威胁模型及其局限见 [Dunvex Core](docs/CORE.md)。

## 面板的全部功能

<details>
<summary><b>用户与订阅</b></summary>

<br>

- **账户。** 可设流量限额和到期日期，有效期可从首次连接时算起，用量可按日、周或月重置；可按协议分配权限，也可对任意标签或筛选结果批量操作。[标签与筛选](docs/USERS.md)
- **实时生效。** 新增或续费的用户几秒内就会在 Xray 的 VLESS、VMess、Trojan、Shadowsocks 和 Hysteria2 上生效，无需重启。
- **用量。** 每位用户在所有协议和服务器上的流量汇总在一起，附带逐小时历史、实时速度和在线名单。只有 Telegram 代理和没设密码的 DNS 隧道无法按用户统计。
- **设备。** 当前连接的地址，以及同时在线设备数的上限。Mieru、DNS 隧道和 Ping 隧道不提供地址，因此不计入。
- **适配各应用的订阅。** 链接、Clash Meta 配置文件、sing-box JSON，以及为 v2rayNG、v2rayN 和 Streisand 准备的、带路由和 DNS 的完整 Xray 配置。每个应用都可以有自己的订阅链接，里面只放已知它能打开的配置。用户页面提供二维码和一键导入，支持 Hiddify、v2rayNG、Happ、Streisand、V2Box、Shadowrocket、Karing、Stash、sing-box、FlClash、Clash Verge Rev 和 Clash Party。[Xray JSON](docs/XRAY-JSON.md)
- **迁移。** 3X-UI、Marzban 和 Hiddify Manager 的用户可以从备份导入，保留流量限额、用量和到期时间；来自 3X-UI 的还会保留设备数限制。

</details>

<details>
<summary><b>销售与客服</b></summary>

<br>

- **商店。** 用户从网页商店、自己页面上的“续费”按钮或 Telegram 机器人都能选购套餐，标价可用一种或多种货币：托曼、里亚尔、美元、USDT、卢布、人民币、里拉、阿联酋迪拉姆、巴基斯坦卢比，或你自定义的货币。[销售](docs/BILLING.md)
- **支付。** 银行卡转账，凭证一键批准；ZarinPal，在线核验；TRON 或 TON 上的 USDT 以及 Toncoin，自动在链上查到，不需要账户，也不需要 API 密钥。
- **充值页面。** 开启后，套餐已结束的用户在几天内仍能连接，但只能打开你的商店和客服。
- **代理商。** 他们给钱包充值，再从钱包里为每个用户付费，价格按你设定的代理商折扣计算。
- **Telegram 机器人。** 你可以用它查看状态、用一行文字新建用户、续费和备份，也会收到警报和每日报告；绑定了 Telegram 的用户会收到流量和到期提醒。
- **免费试用。** 一键领取短期订阅，每个 Telegram 账号一次，限额由你定，可以要求先加入频道，并设有每日上限。[免费试用](docs/TRIAL.md)
- **群发消息。** 通过 Telegram 或 Dunvex 应用，发给绑定了其中之一的所有人，或你选定的一组人；每个人的名字、剩余天数和流量会自动填入，可以预览，也可以先发给自己测试。[群发消息](docs/BROADCAST.md)、[应用通知](docs/NOTIFICATIONS.md)
- **客服收件箱。** 用户可以写给机器人，也可以在自己的订阅页面留言；每段对话旁边就是他的订阅信息，你可以在面板或 Telegram 里回复。[客服](docs/SUPPORT.md)

</details>

<details>
<summary><b>服务器、中转与域名</b></summary>

<br>

- **多台服务器。** 在新机器上运行一条命令，它就会自己加入；然后选择每个协议在哪里运行。服务器可以一键升级到面板的版本：先升级一台，确认它恢复正常后，其余的才会跟上。[服务器](docs/NODES.md)
- **中转。** 受审查国家境内的服务器把你的协议原样转发到境外服务器，协议自身的加密到那里才解开。反向模式下由境外服务器主动连进来，境内不需要向外发起任何连接。NaiveProxy、CDN 配置以及 DNS 和 Ping 隧道不经过中转。[中转](docs/RELAY.md)
- **Bridge。** 中转与境外服务器之间的加密隧道，可以走 ICMP、fake TCP、UDP、DNS 和经 CDN 的 TLS，哪条能通就换到哪条。[Bridge](docs/BRIDGE.md)
- **IP 磨损。** 据报道，伊朗会在一个地址跑满 50 GB 流量或用了 4 天之后将其封锁；每台服务器都会对照这个阈值，显示自己的地址磨损到什么程度。该换地址时，你会收到警报。
- **域名。** 所有域名集中在一页，逐个检查 DNS，并可通过 Cloudflare 一键修复。一张 Let's Encrypt 证书覆盖你为面板服务器选定的域名，并自动续期；其他服务器各有自己的证书，没有域名的服务器可以为 IP 申请证书。证书到期之前你会收到提醒。[域名](docs/DOMAINS.md)
- **CDN 助手。** 先经 CDN 域名测试面板服务器上的每个 CDN 协议，再用其中一个能通的协议测试每个优选地址。它会解释 Cloudflare 的错误，并用你自己的令牌修复域名配置；只有你要求时才会保存令牌。面板启用 HTTPS 之后，CDN 协议可以共用它的端口，各走各的路径。[CDN](docs/CDN.md)

</details>

<details>
<summary><b>路由与抗审查</b></summary>

<br>

- **国家。** 十九份档案：伊朗、中国、俄罗斯、土库曼斯坦、缅甸、巴基斯坦、土耳其、阿联酋、沙特阿拉伯、卡塔尔、阿曼、埃及、白俄罗斯、越南、乌兹别克斯坦、哈萨克斯坦、委内瑞拉、古巴和埃塞俄比亚。每条结论都注明来源。[国家](docs/COUNTRIES.md)
- **路由与 WARP。** 屏蔽广告、成人网站、BT 下载或你自己的名单；让某个国家的本地网站直连；把选定的网站或全部流量交给免费的 Cloudflare WARP 设备，一键注册。AmneziaWG 和 Telegram 代理不受这些规则约束。[路由](docs/ROUTING.md)
- **过滤与安全。** 屏蔽网站，用标签开设儿童 VPN，拦截钓鱼、恶意软件和诈骗网站。走 HTTP 时，访客会看到带有你的品牌和原因说明的页面；走 HTTPS 时，连接会被关闭。[过滤](docs/FILTERING.md)
- **选项。** ECH、多路复用、WireGuard 噪声、上下行分离的 XHTTP 和 TLS 分片，每一项都按支持它的应用能读懂的方式写出。Reality 也可以使用你自己的域名，背后是一个真实的 HTTPS 网站。[抗审查](docs/ANTI-CENSORSHIP.md)
- **配置健康状况。** 每台服务器上的配置每三小时测试一次，经 CDN 和中转的副本也不例外，所用内核与各应用相同。暂时没有测试客户端的，如 AmneziaWG、Mieru、TrustTunnel 和 Telegram 代理，会显示为“未测试”。[配置健康状况](docs/CONFIG-HEALTH.md)

</details>

<details>
<summary><b>运维</b></summary>

<br>

- **备份。** 每六小时一次，留在服务器上，同时发送到你的 Telegram 机器人和你接入的任意 S3 兼容存储桶，可选加密。从面板更新之前会先备份一次。恢复时要么全部完成，要么什么都不改动。[备份](docs/BACKUP.md)
- **恢复到任意时刻。** 在能安装 pgBackRest 的系统上，面板的数据库可以恢复到最近一到两周内的任意一秒。另一台服务器可以实时同步这个数据库，并用 `dunvex db promote` 接替它。[数据库](docs/DATABASE.md)
- **每晚自动更新。** 每天凌晨 4 点，面板会把自己和所有服务器更新到最新版本，这项功能始终开启。只安装带有 Dunvex 签名的版本；新版本在某台服务器上无法正常工作时，会自动回到上一个版本。如果你的版本是 v1.46.2 或更早，请最后再按一次更新按钮。[更新](docs/UPDATES.md)
- **PostgreSQL。** 由安装程序在面板、服务器和中转上配置好，密码绝不离开本机。
- **服务器时钟。** 在 NTP 被封锁的地方，每台服务器会从知名的 HTTPS 网站获取时间，因为时钟不准会让连接中断。[服务器时钟](docs/CLOCK.md)
- **Webhook 与指标。** 每个事件都可以用签名的 JSON 发出，或发到 Slack 和 Discord；`/api/metrics` 供 Prometheus 使用。[集成](docs/INTEGRATIONS.md)
- **故障自愈。** 端口被占用时，只暂停使用该端口的协议；代理内核崩溃后会自动重启。

</details>

<details>
<summary><b>访问与安全</b></summary>

<br>

- **角色。** 所有者、管理员和代理商，团队还可以使用客服和财务角色。代理商只能看到自己的用户，并受额度限制。
- **登录。** 两步验证码；面板有了带 HTTPS 的域名后，还可以用通行密钥。距上次输入密码超过十分钟，敏感操作会要求重新输入密码。
- **会话与 API 密钥。** 在任何地方都能让任意一个浏览器退出登录；密钥分只读和完全访问两种，可以设定有效期。[API](docs/API.md)
- **审计记录。** 在面板或通过 API 做出的每项更改，以及每次被拒绝的更改，记录都保留 180 天。[审计记录](docs/AUDIT.md)

</details>

<details>
<summary><b>界面与语言</b></summary>

<br>

面板的布局像一间控制室：地图、地球仪或设备机架上的实时网络，可以缩放的用量图表，可以逐层点开的数据分析，实时日志，警报中心，以及全屏的任务控制中心。<kbd>Ctrl</kbd>/<kbd>Cmd</kbd>+<kbd>K</kbd> 打开命令面板；主题有藏青、OLED 和浅色；演示模式会遮住 IP 地址、域名、链接、密钥、二维码和客户消息，方便投屏和截图。

面板、用户页面、商店、应急包和机器人都有波斯语、英语、中文、俄语、阿拉伯语和土耳其语版本。乌尔都语、缅甸语和土库曼语目前只有应急包。在面板和自己的页面上，每个人看到的都是自己的语言、数字、日历和时区，从右到左书写的文字也按从右到左排版。波斯语和英语以外的译文还需要母语者把关，欢迎指正。[语言](docs/LANGUAGES.md)

</details>

## 文档

| 主题 | 指南（英文） |
| --- | --- |
| **连接** | [协议](docs/PROTOCOLS.md) · [抗审查](docs/ANTI-CENSORSHIP.md) · [国家](docs/COUNTRIES.md) · [伊朗的过滤，2026 年末](docs/IRAN-2026.md) · [路由与 WARP](docs/ROUTING.md) · [过滤与安全](docs/FILTERING.md) · [Xray JSON 与 TLS 分片](docs/XRAY-JSON.md) · [SSH 代理](docs/SSH.md) |
| **断网** | [应急包](docs/EMERGENCY.md) · [为断网做好准备的中转](docs/SHUTDOWN-RELAYS.md) · [Bridge](docs/BRIDGE.md) · [DNS 隧道](docs/DNS-TUNNELS.md) · [xICMP Ping 隧道](docs/XICMP.md) · [Dunvex Core](docs/CORE.md) |
| **服务器** | [服务器](docs/NODES.md) · [中转与反向隧道](docs/RELAY.md) · [域名](docs/DOMAINS.md) · [CDN 助手](docs/CDN.md) · [配置健康状况](docs/CONFIG-HEALTH.md) · [服务器时钟](docs/CLOCK.md) |
| **用户与销售** | [标签与筛选](docs/USERS.md) · [销售与支付](docs/BILLING.md) · [免费试用](docs/TRIAL.md) · [群发消息](docs/BROADCAST.md) · [应用通知](docs/NOTIFICATIONS.md) · [客服收件箱](docs/SUPPORT.md) |
| **运维** | [更新](docs/UPDATES.md) · [备份](docs/BACKUP.md) · [数据库](docs/DATABASE.md) · [审计记录](docs/AUDIT.md) · [Webhook 与指标](docs/INTEGRATIONS.md) · [API](docs/API.md) · [分析 API](docs/ANALYTICS.md) |
| **项目** | [语言](docs/LANGUAGES.md) · [路线图](docs/ROADMAP.md) · [参与贡献](CONTRIBUTING.md) · [安全](.github/SECURITY.md) |

## 从源码构建

需要 Go 1.26 和 Node.js 22：

```bash
cd web && npm ci && npm run build && cd ..
go build -o dunvex ./cmd/dunvex
```

测试方法以及本页图片的绘制方式，见[参与贡献](CONTRIBUTING.md)。安全问题请[私下报告](.github/SECURITY.md)，不要发到公开的 issue。

## 许可证

**GNU AGPL-3.0-only**，© 2026 Pedram。你可以使用、研究、修改和分享 Dunvex。如果你把修改版分享给他人，或者为他人运行修改版，就要以同一许可证向他们提供完整源代码，在界面中保留作者署名，并给它另取一个名字。条款见 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)；Dunvex 的名称和标志，以及 Dunvex Core、Nox、Velox 和 Lynx 这几个名称，以 [TRADEMARKS](TRADEMARKS.md) 为准，不在 AGPL 许可范围内。任何其他条款只能由 Pedram 以书面形式给出。

<br>

<p align="center">
  如果 Dunvex 为你守住了一条线路，一颗 ★ 能帮下一个人找到它。
</p>

<p align="center"><sub>作者：<a href="https://github.com/pedramrj">Pedram</a>。各内核在安装时或首次用到时下载，并保留各自的许可证。</sub></p>

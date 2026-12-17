# Connaio 版本历史

历史版本已整合为里程碑小版本。每个版本末尾的链接指向对应的 GitHub Release，可下载各平台安装包。

## 2.5.11 · 应用列表不再列出内核自己的 mihomo

- **内核自己的连接** 开启 `dns.respect-rules` 后，内核自己的 DNS 查询也走规则，进程名是 mihomo。「增强」页的应用列表曾把它当作一个有连接的进程列出，但它既不能被接管，出口规则也匹配不到它，现在不再列出。
- **添加规则** 从内核自己的连接添加规则时，对话框副标题显示 Connaio，与「连接」页一致，不再是 mihomo。

[下载 2.5.11](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.11)

## 2.5.10 · 未运行的应用也显示图标并放宽列间距

- **未运行的应用** 勾选过或有出口规则、但当前没在运行的应用（如 Homebrew），按可执行文件名在应用文件夹里查到对应的应用后，显示它的名称和图标，不再是命令行图标。macOS 和 Linux 支持，匹配不区分大小写。
- **列间距** 「增强」页应用列表右侧的状态、出口、接管三列间距加大，出口一列加宽，不再挤在一起。

[下载 2.5.10](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.10)

## 2.5.9 · 精简应用列表并补全图标

- **出口一列** 不再是每行一个带边框的按钮，改为左对齐的文字加箭头，鼠标悬停时才显示底色；端口限制显示为出口名后的小标签。表头与每一行的各列对齐。
- **状态一列** 只显示有用的信息：连接数、「未运行」或「随应用接管」，不再每行重复「正在运行」。
- **命令行工具** 去掉了预置的命令清单和分组。要按名称接管或指定出口的命令（如 `ssh`、`git`、`kubectl`），在搜索框输入名称后点「按名称添加命令」；已勾选的命令保留，作为普通行显示。
- **应用图标** Windows 和 Linux 的应用列表也显示应用图标。

[下载 2.5.9](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.9)

## 2.5.8 · 部分增强与应用出口合并为一个应用列表

- **一个列表** 「增强」页原来的「部分增强」和「应用出口」两张卡片合并为「应用」列表：每个应用一行，依次是状态（活跃连接数）、出口和接管开关。部分增强的总开关移到卡片标题右侧，关闭时只隐藏「接管」一列，仍可设置出口。
- **应用图标** macOS 上正在运行的应用显示 Finder 图标；命令行工具和未运行的应用显示命令行图标。
- **对齐** 各列改为固定宽度并加了表头，出口按钮等宽，名称过长时截断，端口限制以小字显示在按钮右侧。
- **更多可设出口的对象** 命令行工具和应用启动的子进程也可以单独指定出口。

[下载 2.5.8](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.8)

## 2.5.7 · 同名应用按安装位置决定显示哪一个

- **明确的优先级** 两个应用的可执行文件名只差大小写时，列表显示哪一个不再取决于路径的字母顺序，而是按安装位置：先 `/Applications` 和 `/System/Applications`，再用户自己的 `~/Applications`，最后是其他位置（如应用放在 Application Support 里的私有副本）。
- **常见情况不变** Claude 桌面版与 Claude Code 自带的 `claude.app` 同时运行时仍显示 `Claude`；应用规则的匹配同样不受影响。

[下载 2.5.7](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.7)

## 2.5.6 · 修复同名应用的显示名来回变化

- **应用列表** 两个应用的可执行文件名只差大小写时（如 Claude 桌面版和 Claude Code 自带的 `claude.app`），「增强」页的应用出口和部分增强列表里的名字不再在 `Claude` 与 `claude` 之间跳动，固定显示路径靠前的那个（通常是 `/Applications` 下的）。
- **分流不受影响** 应用规则匹配本来就不区分大小写，此前名字变化时规则也一直对两者生效。

[下载 2.5.6](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.6)

## 2.5.5 · 在增强页按应用管理出口

- **应用出口** 「增强」页新增卡片，每个应用一行，显示当前出口和活跃连接数。点出口按钮即可切换到固定节点或策略组，选「按默认规则分流」则移除该应用的规则。
- **仅 80/443 端口** 默认开启，生成 `AND,((PROCESS-ANCESTOR,应用),(DST-PORT,80/443)),出口`，SSH（22）等其他端口不受影响；关闭后该应用全部端口都走所选出口。
- **同一批规则** 卡片读写的就是「规则」页里的应用规则：应用已有规则时改写原规则，不会新增第二条，两处修改互相可见。`PROCESS-NAME` 或带其他条件的规则仍在「规则」页编辑。

[下载 2.5.5](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.5)

## 2.5.4 · 优化锐捷 VPN 默认 MTU 并支持自定义

- **锐捷 VPN** 默认隧道 MTU 从 1400 调整为 1380，减少部分网络中因封装后数据包过大引起的重传和连接延迟。已明确配置的 MTU 会继续生效。
- **自定义 MTU** 在「VPN」或「策略」中编辑 Ruijie 节点即可设置，也可在 YAML 节点下填写 `mtu: 1280`。支持 68 到 4096 之间的整数，留空恢复默认值。
- **配置生效** 仅当 MTU 实际变化时才会因此重建隧道，现有连接可能短暂中断。网关多次断开后的自动重连保护仍然有效。

[下载 2.5.4](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.4)

## 2.5.3 · 精简规则列表与合并 VPN 路由

- **规则列表** 改为单行显示，移除规则名下方的灰色 IP 和行尾备注。VPN 来源统一显示为 `VPN`，具体出口保留在策略列。
- **VPN 规则文件** 已保存的 VPN 路由合并到 `local_vpn.txt`。同一出口的连续路由合为一行，不同出口和中间穿插的规则保留原顺序。
- **搜索与编辑** 仍可用 IP 或域名查找合并后的规则。支持整组移动、启用和停用，点「编辑」可逐条修改或删除。

[下载 2.5.3](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.3)

## 2.5.2 · 锐捷唤醒重连与本地规则文件

- **锐捷 VPN** 检测到休眠唤醒后立即发送心跳，收到回包就沿用原隧道。连续约 8 秒无回包时主动重连，无需等待应用发起连接。登录失败退避和网关连续断开保护仍然生效。
- **本地规则文件** 部分增强的应用列表和永久添加的常用 IP、域名、进程规则自动生成 TXT 文件，保留规则顺序和原有编辑方式。文件名仅在重名时添加编号。
- **规则来源** 规则列表显示来源，能按原始 IP、域名、进程名和来源搜索。与已保存 VPN 路由完全匹配的规则会标注 VPN 名称。
- **规则编辑** 修复开启部分增强时，移动、编辑或删除规则可能选错行的问题。

[下载 2.5.2](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.2)

## 2.5.1 · 统一规则入口与手写规则

- **统一规则入口**：应用规则并入「规则」列表，原有规则保留。普通表单仍可选择固定节点或策略组。
- **手写规则**：在「规则 → 添加规则 → 手写规则」输入一条完整规则，支持临时或永久生效。编辑组合规则时直接显示原文，避免拆错嵌套条件。
- **按应用和端口分流**：例如 `AND,((PROCESS-ANCESTOR,Claude),(DST-PORT,80/443)),HOME` 只匹配 Claude 及其子进程访问 80、443 端口的连接。SSH（22）等其他端口继续按后续规则分流。若已有全端口规则，请直接编辑替换原规则。
- **macOS**：移除可能导致应用程序全部变灰的文件筛选条件，选择后再校验应用信息。

[下载 2.5.1](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.1)

## 2.5.0 · 应用分流与固定节点出口

- **应用分流**：在「规则 → 应用分流」选择应用或输入进程名，直接指定节点，不必创建策略组。默认包含子进程，也可只匹配应用自身。普通规则和连接页的添加规则窗口也支持选择节点。
- **固定出口**：切换策略组不影响固定节点。仅在动态节点集里出现的成员不能直接指定；固定节点被删除或改名后，对应规则失效，流量将按后续规则分流。
- **内核退出与重启**：退出时让后台内核释放代理监听并检查 TUN 状态；快速重开时等待上一实例完成清理。已安装的后台服务暂时无响应时优先重连，避免重复启动内核争抢端口。
- **锐捷 VPN**：显示网关最近一次结束会话的时间和原因码（如有），不再将网关断开直接判定为异地登录。保留 10 分钟内累计断开 3 次后暂停自动重连的保护。

[下载 2.5.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.5.0)

## 2.4.9 · 新增节点与策略组默认追加到末尾

- **本机覆写与配置编辑器**：
  - 通过界面新增的代理节点、VPN 与策略组改为写入 `append-proxies` / `append-proxy-groups`，合并后排在订阅原有项之后（规则继续使用 `prepend-rules` 以保证优先于 `MATCH` 生效），同时完全兼容已有覆写中的 `prepend-proxies` / `prepend-proxy-groups`。
  - 配置格式化、目录解析与「完整配置」覆写行高亮同步支持 `append-proxies`、`append-proxy-groups` 与 `append-rules`。

[下载 2.4.9](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.9)

## 2.4.8 · 配置编辑器目录图标与工具栏对齐优化

- **统一配置编辑器**：
  - 将「目录」文字按钮替换为标准侧边栏折叠图标并移至「配置文件」标题紧右侧，展开状态清晰直观。
  - 统一标题栏内折叠按钮、视图切换器、搜索框与右侧操作按钮的高度（`24px`）、圆角（`6px`）与字号（`12px`），同时固定目录项行高使其与代码首行垂直居中对齐。

[下载 2.4.8](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.8)

## 2.4.7 · 修复 TUI 并发误报、表格着色与正文对齐

- **CLI / TUI 修复**：
  - 为每次 CLI/TUI RPC 请求生成唯一 `call-id`，彻底修复并发请求触发 Wails `422 ambiguous call id` 导致顶部偶发误报「内核未运行」的问题；`summary()` 仅在服务端明确返回未运行时才显示「内核未运行」。
  - 修复 `连接`、`配置`、`VPN` 等多列表格因旧键值正则按空格错切导致行内随机灰白的问题，改为按列固定着色。
  - 将列表选中竖条 `▎` 移入卡片左侧留白槽，使上方状态摘要、分隔线、选中行与未选中行严格落在同一条垂直左对齐线上。

[下载 2.4.7](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.7)

## 2.4.6 · 精简配置编辑器工具栏

- **统一配置编辑器**：
  - 移除标题栏中的「覆写 N 行」跳转胶囊按钮，保留编辑器内覆写行高亮与目录分段小圆点，工具栏更简洁。

[下载 2.4.6](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.6)

## 2.4.5 · TUI 界面重构、规则集更新与访问令牌清理

- **Linux 无界面版 TUI 重构**：
  - 采用顶部状态栏 + 横向标签页 + 全宽原生圆角卡片的现代控制台布局（支持 `Tab` / `← →` / 数字键 / 字母键切换），统一自定义列对齐列表组件并增加舒适行距，修复 CJK 字符错位与未连接时重复报错的问题；精简帮助页与列表冗余文案。
- **规则集与 GeoIP 更新**：
  - CLI 新增 `connaio resources [update [名称]|geo]` 命令，TUI「配置」标签新增「更新规则集」与「更新 GeoIP 数据库」操作。
- **服务端与 CLI 清理**：
  - 访问令牌文件从 `web-token` 更名为 `token`（服务端启动与 CLI 读取均自动兼容/迁移旧 `web-token`），移除遗留 `web` 命名并精简 CLI 客户端冗余代码。

[下载 2.4.5](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.5)

## 2.4.4 · 配置目录覆写圆点对齐优化

- **统一配置编辑器**：
  - 为配置目录右侧计数预留固定对齐列宽，使各分段（无论有无条目计数）的本机覆写小黄点严格垂直对齐。

[下载 2.4.4](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.4)

## 2.4.3 · 配置排版与目录顺序优化

- **配置格式化与目录排序**：
  - 统一配置编辑器与格式化功能按逻辑顺序重排顶层配置：将 `mixed-port`、`allow-lan`、`mode`、`ipv6`、`unified-delay` 等基础标量项聚在最顶部的「基本配置」，随后依次排列 `capture`、`tun`、`dns`、`sniffer`、`proxies`、`proxy-providers`、`proxy-groups`、`reverse-tunnels`、`rule-providers`、`rules`，目录顺序同步更清晰。
  - 节点与策略组内部将 `name`、`type`、`server`、`port` 置顶，`dns` 与 `capture` 内部按逻辑排序；统一 2 空格缩进，并在顶层分段以及 `proxies`、`proxy-groups`、`rule-providers` 等多行条目之间自动插入空行分隔（单行列表保持紧凑）。
  - 移除「本机覆写」标签上的黄点及多余悬停提示，保持工具栏简洁。

[下载 2.4.3](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.3)

## 2.4.2 · 配置编辑器覆写可视化与对齐修复

- **统一配置编辑器**：
  - 「配置文件」标题栏新增「完整配置 / 本机覆写」视图切换，可直接查看、编辑或清空当前激活配置的 `override.yaml`（两视图草稿独立保留）。
  - 在「完整配置」视图中精准标注来自本机覆写的行（左侧橙色竖条与淡底色），标题栏显示 `覆写 N 行` 支持一键跳转，左侧目录中含本机覆写的分段同步显示橙色圆点。
  - 编辑器底层改为单一共享滚动容器，彻底修复跳转到文件底部或触控板回弹时选区与语法高亮文字垂直错位的问题。

[下载 2.4.2](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.2)

## 2.4.1 · Linux 无界面版目录更名与多用户 TUN DNS 隔离

- **Linux 无界面版**：
  - 数据目录从 `/var/lib/connaio-web`（非 root 安装为 `~/.local/share/connaio-web`）更名为 `/var/lib/connaio-server`（`~/.local/share/connaio-server`），安装脚本、原地升级（`connaio update`）与 CLI 自动兼容并平滑迁移旧目录。
  - 修复 `install.sh` 校验 SHA-256 时 GitHub API 回退正则被嵌套 `uploader` 截断的问题，新增 GitHub Release `.sha256` 直链回退，并增加 `/latest` 重试、回退与详细错误提示。
- **多用户 TUN DNS 隔离**：
  - 修复 Linux 设置 `connaio tun-users`（`tun.include-uid` / `tun.include-uid-range`）时 `auto-route` 仍劫持系统共享 `systemd-resolved` DNS 的问题：未显式指定 `dns-mode` 时自动禁用系统 DNS 劫持并启用 `sniffer` 域名嗅探，不再向非 TUN 用户下发 Fake-IP。

[下载 2.4.1](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.1)

## 2.4.0 · 全仓安全加固、配置编辑与跨平台稳定性

- **配置合并与统一编辑器修复**：
  - 统一配置编辑器改用逻辑合并视图（`EditableFor`），保存不再把未登录的订阅 VPN 节点覆盖为 `type: reject`，也不再把运行时合成的 `TUNNEL-DIRECT` 固化进覆写；编辑非当前激活配置时隔离全局 `override.yaml`，杜绝 VPN 密码、TOTP 与 WireGuard 私钥串写泄漏。
  - 删除来自原配置或默认值的字段时写入显式删除标记，重载不再静默回弹；修复隐藏最后一条规则无效、`dns.fake-ip-filter` 重复追加与异常 `proxy-groups` 元素的空指针隐患。
  - 远程订阅新增剥离 `tuic-server`、`iptables`、`external-doh-server` 与 `dns.listen`，防止订阅开放外部端口或篡改宿主机防火墙。
  - 前端编辑器修复搜索框按回车抢占焦点导致误删 YAML 的问题、保存期编辑竞态与旧内容闪回、CRLF 配置偏移错位、跨 token 搜索高亮缺失，并支持流式数组 URL/IPv6 高亮与目录稳定展开。
- **安全与跨平台底层修复**：
  - 修复 macOS `freeWebView` 在 MRC 下的释放后使用（UAF）风险、`pngOf` 零尺寸除零、`SMAppService` 空错误指针解引用及 `kqueue` 关闭竞态。
  - 加固 Windows 守护进程与自动更新：规范化 Program Files 路径校验、收紧 `ProgramData\Connaio Core` 访问权限至当前用户、转义 PowerShell 单引号、等待服务彻底停止后再覆盖文件、移除固定 `%TEMP%` 更新文件路径，并修正安装包清单版本号与卸载时 WebView2 数据目录清理。
  - 收紧 Unix 运行目录、日志、PID 与 `traffic.json` 权限至 `0700`/`0600`，子进程内核直设 `CONNAIO_SOCKET_UID` 消除控制套接字 `0666` 窗口；加强备份恢复 zip 总大小与文件数上限校验并加锁保护。
  - Linux 无界面版：`install.sh` 新增强制 SHA-256 校验和与严格版本号检查，修复多项 Shell 边界问题与非默认监听地址兼容；CLI 新增 `connaio update`，TUI 更新改为调用带 SHA-256 校验的内置更新器；修复非 root 升级误判系统 unit 与 SysV `connaio.init` 参数展开问题。
- **并发、功能与前端体验**：
  - 修复 `VPNTest` 面对 SSH（`:22`）等服务端先发包协议误判失败与 CRLF 校验问题；修复 IPv6 单主机策略误用 `/32`、32 位平台排序溢出、测速耗时除零与多处 Go 数据竞争。
  - 修复前端活动页 `useWholeRows` 窄屏双列除零与 `ResizeObserver` 未绑定、窄矮窗口流量排行塌陷、出口 IP/国旗异步竞态、增强页开关冒泡折叠、设备策略弹窗串态、VPN 改名后断开失败与多处 CSS 优先级/对比度问题，并清理遗留冗余样式与未用导出。
  - 补充前端单元测试、开启 TypeScript `noImplicitAny`、加固 CI 竞态与多平台测试、统一 macOS 15 部署目标，并全面同步更新 README 与使用说明。

[下载 2.4.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.4.0)

## 2.3.0 · 锐捷 SSL VPN、Bento 卡片改版与统一配置编辑器

- 内核原生实现锐捷 RG-SSLVPN 2.5.0 协议（HTTPS 登录认证、DTLS 1.2 + HMAC-SHA1 Cookie 握手、LZO 压缩与用户态 IP 协议栈，免驱动免 root），支持多 IP 网关选路、心跳保活与 TLV `0x89` 动态分流规则；桌面端 VPN 页、订阅待登录与 CLI/TUI 全面支持 Ruijie。
- 内核同步上游 mihomo 至 v1.19.34，包含 Tailscale、DNS 切网重置、Linux 进程规则、Sniffer、XHTTP 与内存优化等修复。
- 全应用统一为 20px 圆角 Bento 卡片布局：彩色图标与标题内置卡片顶部、整页不溢出且内部滚动、纤细半透明滚动条，窗口支持按屏幕自适应缩至半屏；侧边栏底部精简为轻量「事件」入口；「关于」合并至「通用」页；「DNS」页上游服务器整合为左右分栏卡片，「不分配虚拟 IP 的域名」改为独立弹窗。
- 「配置」页改版为直接展示并编辑合并覆写后的完整配置（保存按差异写回），配套可折叠 YAML 结构目录、语法高亮、搜索跳转与格式化。
- 代理编辑弹窗全面支持 Tailscale、EasyConnect、Ruijie、OpenVPN 等全部协议及按节点自定义测速地址。
- 安全与可靠性加固：收紧 Windows 管道与本地配置权限、限制远程订阅敏感字段与 32 MB 体积上限、防止更新并发下载、流量账本仅保留本月明细，并修复嵌套 `claude.app` 归并、覆写规则顺序及 macOS 菜单栏内存泄漏等问题。

[下载 2.3.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.3.0)

## 2.2.0 · 实时连接、TUI 菜单升级与配置可靠性

- 命令行菜单的「连接」页每秒自动刷新并保持滚动位置，菜单支持 Nerd Font 图标、字母快捷键、整行高亮、底部状态栏与边框内嵌标题（可通过 `CONNAIO_ICONS=plain` 隐藏图标）。
- TUN 模式切换统一写入设置、校验和重载配置，失败时完整回滚先前的设置、覆写与启动配置。
- 桌面端共用连接视图、出口 IP 查询和隧道路由展示；服务端统一管理连接快照与流量采样。
- 优化 macOS 菜单栏图标尺寸与垂直居中对齐；由其他应用启动的子程序（如 Claude Code）归并计入父应用。

[下载 2.2.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.2.0)

## 2.1.0 · Linux 命令行与全屏管理菜单

- Linux 无界面版推出命令行与全屏 TUI 管理菜单，支持节点选择与测速、配置增删改与更新、VPN 登录与断开、TUN 开关、按 Linux 用户限制 TUN 接管范围（`tun-users`）及服务管理。
- 修复无界面版开启增强模式后未启用 TUN 的问题，完善订阅内 VPN 手动登录、Tailscale 节点命名与 VPN 网段系统代理处理。

[下载 2.1.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.1.0)

## 2.0.0 · 桌面端体验与订阅 VPN 管理

- 改进 macOS 菜单栏进程流量展示与刷新策略，避免菜单打开时行数抖动和裁切。
- 完善订阅内 VPN 管理并保持配置页与规则同步，修复 Linux 用户安装下的服务管理问题。

[下载 2.0.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.0.0)

## 1.1.0 · 安装体验、安全加固与内核子模块

- 改进 Linux 安装脚本交互与进度条，支持非 root 用户安装及 `connaio enable` / `disable` 快速切换当前终端代理变量。
- 收紧订阅可下发的配置范围，修正规则编辑、流量账本并发保存与服务更新边界情况，优化 macOS 空闲 CPU 占用。
- 将 `connaio-core` 纳入仓库子模块，便于跟踪和统一构建配套内核。

[下载 1.1.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v1.1.0)

## 1.0.0 · 桌面端与 Linux 无界面版初版

- 提供跨平台桌面端（macOS / Windows / Linux）与 Linux 无界面版，支持规则分流、系统代理、增强模式与部分增强、EasyConnect/WireGuard/OpenVPN/Tailscale VPN、WireGuard 反向隧道、配置覆写以及实时连接与流量监视。
- Linux 无界面版支持指定监听地址、无 systemd 容器环境运行（`/etc/init.d/connaio`）、`connaio run` 单命令代理、部分 TUN 管理与应用自更新。

[下载 1.0.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v1.0.0)

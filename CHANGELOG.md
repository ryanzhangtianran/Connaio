# Connaio 版本历史

历史补丁按系列合并在下面。每组末尾的链接指向该系列最后一个正式发布，可下载对应的安装包。

## 2.3 系列 · 锐捷 SSL VPN（2.3.0–2.3.4）

- 内核原生实现锐捷 RG-SSLVPN 2.5.0 协议（HTTPS 登录认证、DTLS 1.2 + HMAC-SHA1 Cookie 握手、LZO 压缩与用户态 IP 协议栈，免驱动免 root），支持多 IP 网关端点自动选路与心跳保活。
- 解析网关下发路由（TLV `0x89`），新增 `RUIJIE` 动态分流规则、`/ruijie` 状态与测试登录接口。
- 桌面端 VPN 页、配置拆分/订阅待登录及 CLI/TUI 菜单全面支持 Ruijie，可在页面内一键测试登录并勾选网关下发路由。
- 内核同步上游 mihomo 至 v1.19.34 / Alpha，包含 Tailscale、DNS 切网重置、Linux 进程规则、Sniffer、XHTTP 与内存优化等修复。
- 通用设置页移除静态说明文字与全局测速地址，日志级别改为分段选择器；测速地址移至代理节点编辑弹窗，支持按节点自定义测速地址。
- 代理编辑弹窗全面支持 Tailscale、EasyConnect、Ruijie、OpenVPN 及其他所有协议节点，支持为 Tailscale 等 VPN 节点自定义测速地址。
- 修复应用更新可并发触发多次下载导致进度条抽搐的问题，并在切换页面或重开窗口后恢复进度显示；修复策略页编辑 VPN 节点后草稿未同步、测速组未跳过内置目标、配置页防重入及代理编辑弹窗边界问题。
- 窗口按屏幕大小打开，最小宽度降到半屏（1440px 以上屏幕为 720px），支持半屏分屏；各页面样式随窄布局自适应。
- 安全加固：Windows 下 root 内核与子内核的控制管道只允许 SYSTEM 和安装用户访问；订阅不能再开启 `allow-lan`、`listeners` 等对外端口；`settings.json`（含 VPN 密码）与子内核控制套接字改为仅本人可读写。
- 修复覆写页保存后规则顺序被打乱、恢复备份后配置索引可能被覆盖、内核拒绝的首个配置仍被设为当前配置、重启内核失败后不再推送配置、重连订阅中的 VPN 会生成覆写副本等问题；超过 32 MB 的订阅改为报错而非截断。
- 流量统计只保留本月明细，traffic.json 体积与写盘量大幅下降；「仅代理」排行改为按代理流量取前列；出口 IP 缓存 10 分钟后刷新；修复 macOS 菜单栏菜单重建时的内存泄漏。

[下载 2.3.4](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.3.4)

## 2.2 系列 · 实时连接与配置可靠性（2.2.0–2.2.4）

- 命令行菜单的「连接」页约每秒自动更新，尽量保留滚动位置。离开后停止刷新。
- 命令行菜单的选中项改为整行高亮，不再显示箭头，各项文字左对齐。
- 命令行菜单增加 Nerd Font 图标和字母快捷键，状态改为底部状态栏，标题与按键提示嵌入边框。终端未使用 Nerd Font 时可设置 `CONNAIO_ICONS=plain`。
- TUN 模式切换统一写入设置、校验和重载配置。操作失败时恢复先前的设置、覆写和磁盘启动配置。
- 桌面端共用连接视图、出口 IP 查询和隧道路由展示。服务端统一管理连接快照与流量采样。
- macOS 菜单栏图标缩小并垂直居中，与相邻图标高度、位置一致。
- 由其他应用启动的程序计入该应用，如 Claude Code 计入 Claude，不再单列。

[下载 2.2.4](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.2.4)

## 2.1 系列 · Linux 命令行管理（2.1.0–2.1.9）

- Linux 无界面版改用命令行和全屏管理菜单。菜单支持节点选择与测速、配置管理、VPN 登录与断开、TUN 设置及服务管理。
- 支持编辑订阅地址、删除配置和按 Linux 用户限制 TUN 接管范围。修复无界面版开启增强模式后未启用 TUN 的问题。
- 完善订阅内 VPN 的手动登录、Tailscale 节点命名和 VPN 网段的系统代理处理。

[下载 2.1.9](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.1.9)

## 2.0 系列 · 桌面版与 VPN（2.0.0–2.0.1）

- 改进 macOS 菜单栏的进程流量展示和刷新，避免菜单打开时的行数抖动和裁切。
- 完善订阅内 VPN 管理，配置页与规则保持同步。修复 Linux 用户安装下的服务管理。

[下载 2.0.1](https://github.com/ryanzhangtianran/Connaio/releases/tag/v2.0.1)

## 1.1–1.2 系列 · 安装与配置管理（1.1.0–1.2.0）

- 改进 Linux 安装界面和进度提示，支持从当前 shell 开启或关闭代理环境变量。
- 收紧订阅可下发的配置范围，修正规则编辑、流量账本保存和服务更新的边界情况。
- 将 `connaio-core` 纳入仓库的子模块，便于跟踪和构建配套内核。

[下载 1.2.0](https://github.com/ryanzhangtianran/Connaio/releases/tag/v1.2.0)

## 早期版本至 1.0.2 · 桌面与 Linux 无界面版

- 逐步提供规则分流、系统代理、TUN、VPN 和反向隧道，以及配置管理、连接与流量监视。
- Linux 无界面版支持指定监听地址、在无 systemd 环境运行，并提供 `connaio run` 和部分 TUN 管理命令。

[下载 1.0.2](https://github.com/ryanzhangtianran/Connaio/releases/tag/v1.0.2)

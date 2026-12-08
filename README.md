<h1 align="center">
  <img src="./build/appicon.png" alt="Connaio" width="128" />
  <br>
  Connaio
  <br>
</h1>

<h3 align="center">
基于 <a href="https://github.com/MetaCubeX/mihomo">mihomo</a> 的代理客户端，规则分流、VPN 与反向隧道，界面基于 <a href="https://github.com/wailsapp/wails">Wails 3</a>。
</h3>

## Preview

| Dark                             | Light                             |
| -------------------------------- | --------------------------------- |
| ![预览](./docs/preview_dark.png) | ![预览](./docs/preview_light.png) |

## Download

请到发布页面下载对应的安装包：[Release page](https://github.com/ryanzhangtianran/Connaio/releases)。各系列的主要变更见[版本历史](CHANGELOG.md)。

支持 macOS 15+（Apple 芯片）、Windows 10 1809+ / 11（x64）和 Ubuntu 22.04+（x64）。使用方法见 [使用说明](./usage.md)。

---

## Features

- 内置 [connaio-core](https://github.com/ryanzhangtianran/connaio-core) 内核，基于 mihomo，增加了按进程接管、进程祖先规则和 VPN 出站。
- 三种接管方式：系统代理、增强模式（TUN 接管全部流量）、部分增强（只接管勾选的应用及其子进程）。
- VPN：EasyConnect（深信服 SSL VPN）、Ruijie（锐捷 RG-SSLVPN）、WireGuard、OpenVPN、Tailscale；只有网关下发或手动列出的网段和域名走 VPN，可指定在某些网络时直连；订阅可带 VPN，需登录的（EasyConnect、Ruijie、Tailscale）在 VPN 页或用 `connaio vpn login` 手动登录，账号只保存在本机。
- 反向隧道：WireGuard，由一个密码生成两端密钥；服务器端程序经 SSH 一键安装，无需 root；局域网设备可把本机当作代理或网关。
- 活动页：网络延迟、出口 IP（按节点或 DIRECT）、实时速度、今日流量、按应用的流量排行、进程监视、测速、DNS 泄漏检测、网络修复与诊断。
- 流量按应用归类：子进程和从终端启动的命令算到它所属的应用。
- 订阅与本地配置管理，覆写叠加在配置之上，订阅更新不会覆盖。
- 菜单栏 / 托盘：出站模式、策略组、VPN、网络质量、接管开关和配置切换。

## 无界面版（Linux）

不带窗口的 Connaio，用命令行和管理菜单控制，适合服务器、NAS 等没有桌面的 Linux（amd64 / arm64，无需图形库）。一行安装：

```sh
curl -fsSL https://connaio-dl.ryanzhangtianran.top/install.sh | sudo sh
```

- 安装到 `/opt/connaio`，以 systemd 服务 `connaio` 运行，数据在 `/var/lib/connaio-server`。再次运行即更新。
- 无 root 权限时去掉 `sudo` 运行，为当前用户安装到 `~/.local/share/connaio`，以 systemd 用户服务运行（无 systemd 时在后台运行），不支持 TUN 模式。
- 首次安装且在终端中运行时，会提示输入订阅地址以导入配置，可留空跳过。
- 未使用 systemd 的系统（如容器）由 `/etc/init.d/connaio start|stop|restart|status` 管理，日志位于 `/var/log/connaio.log`。容器重启后服务不会自动启动，请将 `/etc/init.d/connaio start` 加入容器的启动命令。
- 命令行经本机 `127.0.0.1:9090` 控制服务。如需从其他电脑控制，安装时指定监听地址：`curl -fsSL https://connaio-dl.ryanzhangtianran.top/install.sh | sudo CONNAIO_LISTEN=0.0.0.0:9090 sh`，再在那台电脑上用 `connaio --addr <服务器 IP>:9090 --token <令牌> status`；该地址保存在 `/etc/default/connaio`，更新时保留，修改后重启服务生效。此方式连接未加密。
- 部分 TUN：只接管选中的程序及其子进程，不读代理变量的程序（如 ssh）也能走代理，不影响登录本机的 SSH 连接。可在管理菜单或命令行（`connaio partial on`、`connaio partial add python`）中设置。
- 让单条命令经代理联网，无需 export：`connaio run curl https://example.com`（为该命令设置 `http_proxy`、`https_proxy`、`all_proxy`，对读取这些变量的程序有效）。
- 当前终端设置或取消代理变量：`connaio enable`、`connaio disable`（bash，安装后重新登录生效）。
- 以 root 运行，可开启 TUN 模式（接管本机全部流量）；系统代理、开机启动、托盘等桌面功能不提供。
- 也可从 Releases 下载 `Connaio-<版本>-linux-<架构>.tar.gz` 手动运行：`./connaio --listen 127.0.0.1:9090`。
- 在终端中直接运行 `connaio` 打开全屏管理菜单：左边选功能（方向键、回车，或各项右侧的字母键），右边显示结果，底部状态栏显示出站模式、服务与内核状态；启停服务、查看日志、更新、切换节点与配置、登录 VPN 等都在其中。菜单图标需要终端使用 Nerd Font，否则可设置 `CONNAIO_ICONS=plain` 隐藏图标。
- 命令行控制运行中的 Connaio。安装时执行 sudo 的用户会获得访问令牌（`~/.config/Connaio/web-token`），无需 sudo；其他用户需 sudo 或 `--token`：

  ```sh
  connaio status                 # 运行状态
  connaio mode global            # 出站模式：rule / global / direct
  connaio groups -a              # 策略组与节点；select <策略组> <节点> 切换，test <策略组> 测延迟
  connaio profiles               # 配置；profile use|update|remove <名称>，profile add <URL>，profile edit <名称> <URL>
  connaio tunnels                # 反向隧道；tunnel start|stop <名称>
  connaio vpns                   # VPN；vpn login|logout|reconnect <名称>
  connaio update                 # 校验 SHA-256 并自动更新到最新版本
  connaio help                   # 全部命令
  ```

- 卸载（以 root 安装、systemd 运行时；无 systemd 时把第一行换成 `/etc/init.d/connaio stop` 并删除 `/etc/init.d/connaio`）：

  ```sh
  sudo systemctl disable --now connaio
  sudo rm -rf /opt/connaio /usr/local/bin/connaio /etc/default/connaio /etc/profile.d/connaio.sh /etc/systemd/system/connaio.service ~/.config/Connaio/web-token
  ```

  为当前用户安装的：`systemctl --user disable --now connaio`，再删除 `~/.local/share/connaio`、`~/.local/bin/connaio`、`~/.config/systemd/user/connaio.service`、`~/.config/Connaio/connaio.env` 与 `~/.config/Connaio/web-token`，以及 `~/.bashrc` / `~/.zshrc` 中 Connaio 的两行。

  配置与流量统计在数据目录（`/var/lib/connaio-server`，或为当前用户安装时的 `~/.local/share/connaio-server`），卸载时保留，不再需要时一并删除。

## Contributions

Issue and PR welcome!

## Acknowledgement

Connaio was based on or inspired by these projects and so on:

- [MetaCubeX/mihomo](https://github.com/MetaCubeX/mihomo): A rule-based tunnel in Go.
- [clash-verge-rev/clash-verge-rev](https://github.com/clash-verge-rev/clash-verge-rev): A Clash Meta GUI based on Tauri.
- [wailsapp/wails](https://github.com/wailsapp/wails): Build desktop applications using Go and web technologies.
- [vitejs/vite](https://github.com/vitejs/vite): Next generation frontend tooling.
- [Lucide](https://lucide.dev): The sidebar icons.
- [Maple Mono](https://github.com/subframe7536/maple-font): The monospace font in the logs and editors.

## Privacy

Connaio 不收集任何用户数据，配置、日志和流量统计仅保存在本地。App 只在以下情况访问外部服务：测量延迟与连通性（gstatic.com、captive.apple.com、connect.rom.miui.com）、服务状态检测（默认 Google、GitHub、Claude、ChatGPT，可在「活动」页自定义）、查询出口 IP（ip-api.com）、测速（speed.cloudflare.com）、DNS 泄漏检测（bash.ws），以及检查与下载更新（api.github.com、github.com、connaio-dl.ryanzhangtianran.top）。

## License

GPL-3.0 License. See [License here](./LICENSE) for details.

# PPPoE Hotspot

目标是在 Windows 11 电脑通过 PPPoE 拨号、Wi-Fi 或有线以太网 上网时，用内置无线网卡开加密热点，让手机和 iPad 无需安装客户端即可自动获取地址、网关和 DNS 并上网。

## Windows 原生窗口

在 Windows 11 x64 上双击 `PppoeHotspot.exe`。启动时可同意以管理员身份重开，也可继续只读预检。在热点页选择「宽带拨号 · PPPoE」「Wi-Fi」或「有线以太网」，运行预检。所选接口须承载 Windows 的首选互联网连接。预检通过后点击「启动热点」并确认，窗口会显示手机连接二维码和热点密码。用「停止热点」退出会话。

在「设置」选择自动、2.4 GHz 或 5 GHz，可指定 8–63 个可打印 ASCII 字符作为热点密码（首尾不能是空格）。留空时每次启动随机生成。点击「保存热点设置」后，下次启动热点时生效。自定义密码使用 Windows 当前用户的数据保护功能加密保存。

点击窗口右上角的 ×，可选择「缩小至托盘」或「退出软件」。勾选「以后不再询问」会保存当前选择，也可在「设置」中改回每次询问。托盘图标右键菜单提供「主界面」「关于」「退出」，双击图标可打开主界面。缩小至托盘后会话继续运行，退出软件会尝试停止会话。

热点页列出 Windows 报告的当前设备、主机名、IP 与 MAC 地址。设备地址仅供当前窗口查看。上传和下载速率按所选上游接口的字节计数计算，包含电脑自身与经该连接转发的流量。设备未提供的字段和暂时无法读取的速率会在界面中标明。

「诊断」可单独采集只读网络快照，查看 PPPoE、默认路由、无线网卡、WinRT 与 ICS 的摘要，或复制脱敏 JSON。操作记录仅保存在当前窗口内。「设置」还可保存启动时自动预检和状态更新频率。「关于」显示当前版本和运行技术栈。

窗口使用 C# WinForms 和 .NET Framework 4.8，热点控制复用 Go/WinRT 后端。将 `PppoeHotspot.exe`、`PppoeHotspot.exe.config` 和 `pppoe-hotspot-worker.exe` 放在同一个目录。

从项目根目录使用 Go 1.26+、Roslyn 和 .NET Framework 4.8 引用程序集构建。两份可执行文件应显示为 Windows x64 可执行程序，窗口入口为 GUI 子系统。

```sh
bash windows-lite/build.sh /path/to/dotnet /path/to/csc.dll /path/to/net48
```

构建产物位于 `out/pppoe-hotspot-windows-x64/`。

## 运行只读诊断

双击与系统架构一致的 `pppoe-wizard-windows-amd64.exe` 或 `pppoe-wizard-windows-arm64.exe`。程序只在本机回环地址监听并打开默认浏览器。

1. 在 **Wi-Fi upstream**、**PPPoE upstream** 和 **No upstream** 位置分别选择 **Capture now** 或 **Import JSON**。导入支持以前用 Windows PowerShell 重定向保存的 UTF-16LE 报告。
2. 手工记录主机 HTTPS 与移动热点是否正常。对比表和分级发现会随报告与记录更新。选择 **Try the demo** 可查看独立的离线示例。
3. 在 **Experiment plan** 预览风险、恢复和验收步骤，下载只读预检脚本，或导出文本计划。计划中的网络变更是后续目标机实验步骤。向导没有执行变更的入口。
4. 有需要时导出三份报告和计划，再点击 **Close wizard**。真实与导入的报告只保留在当前进程内存中。

命令行版本 `pppoe-diag` 仍可直接使用。它读取活动 PPPoE、IPv4/IPv6 默认路由、Wi-Fi 接口、WinRT 网络配置文件和经典 ICS 状态。程序使用系统自带的 Windows PowerShell，默认以普通用户运行，报告输出到终端。ARM64 将以下命令的 `amd64` 换成 `arm64`。

```powershell
.\pppoe-diag-windows-amd64.exe
.\pppoe-diag-windows-amd64.exe --json > pppoe-report.json
.\pppoe-diag-windows-amd64.exe --simulate --json
```

`--simulate` 直接输出带标记的示例，无需访问系统网络。实况诊断不拨号、不启动热点、不发起网络连通性测试，也不修改网络配置。程序输出接口代号、路由成本、系统及无线驱动版本和状态码。接口代号仅在单份报告内有效。报告不包含 IP、MAC、GUID、接口名称、SSID、拨号账号或热点密码。

- `pppoe` 来自已连接的 RAS PPPoE 会话。仅当 PPP 投影的 IPv4 地址能唯一对应本机接口时才生成接口代号。未匹配、重复匹配、重连和探测失败均保留为不确定。
- `default_routes` 列出活动存储中的两种地址族默认路由。成本为路由度量加接口度量。更具体的路由可覆盖这些选择。检查实际客户端出口仍需实机联网实验。
- `winrt_profiles` 分别记录已知配置文件和系统首选配置文件。同一接口可能出现两次。热点能力码反映当前 PowerShell 进程的权限和应用能力。空值表示调用未得到结果，能力码 7 通常表示缺少清单能力。需在带 `wiFiControl` 的测试应用中比较可用性。
- `classic_ics` 列出经典 ICS 读到的已启用条目及角色。普通用户下 COM 枚举可能不可用，此时探针记为 `unavailable`。探针为 `ok` 且数组为空时表示已确认无启用项。单个探测不可用时保留其他结果。

## 构建与本地验证

使用 Go 1.26 或更新版本。Wi-Fi 二维码使用 `github.com/skip2/go-qrcode`（MIT）。以下命令适用于 macOS 或 Linux shell。

```sh
go test ./...
go run ./cmd/pppoe-diag --simulate --json
go run ./cmd/pppoe-diag --wizard --no-open
mkdir -p out
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o out/pppoe-diag-windows-amd64.exe ./cmd/pppoe-diag
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o out/pppoe-diag-windows-arm64.exe ./cmd/pppoe-diag
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-H=windowsgui -X main.defaultMode=wizard" -o out/pppoe-wizard-windows-amd64.exe ./cmd/pppoe-diag
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-H=windowsgui -X main.defaultMode=wizard" -o out/pppoe-wizard-windows-arm64.exe ./cmd/pppoe-diag
```

## 协作约定

Mac 端可构建并跑离线验证。Windows 端按[实机实验与技术路线](docs/windows-validation.md)回报脱敏结果。影响联网的实验按前置状态和恢复判据单独验收。版本变更与打标签由用户触发。

## Windows 热点候选实验

`pppoe-experiment` 提供只读预检、离线模拟和交互式 WinRT 会话控制。预检通过后输入 `y` 确认，成功后显示名称、临时密码和二维码。停止前会复核实例归属。见 [运行、恢复与实机验收](docs/windows-experiment.md)。

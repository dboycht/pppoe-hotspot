# 技术路线与 Windows 实机实验

目标机为 Windows 11 25H2，使用 MediaTek MT7925 Wi-Fi 7。用户报告 Wi-Fi 上游时系统移动热点可用，纯 PPPoE 上游时本机可以联网，热点设置提示没有可用的连接。传统 Hosted Network 不受支持。VMware 和 Radmin VPN 作为对照中的既有网络环境保留。

## 候选路线

| 路线 | 官方接口与作用 | 待实机确认 |
| --- | --- | --- |
| WinRT 移动热点 | `CreateFromConnectionProfile` 可指定外网配置文件和内网适配器。需要 `wiFiControl`。Windows 11 24H2 起支持会话级热点配置。 [创建接口](https://learn.microsoft.com/en-us/uwp/api/windows.networking.networkoperators.networkoperatortetheringmanager.createfromconnectionprofile) · [会话配置](https://learn.microsoft.com/en-us/uwp/api/windows.networking.networkoperators.networkoperatortetheringmanager.starttetheringasync?view=winrt-26100) | 用同一个带能力的测试应用先验证 Wi-Fi，再验证 PPPoE 配置文件能否被选中、热点能否启动以及客户端是否经 PPPoE 出网。 |
| Wi-Fi Direct Legacy AP + ICS | Legacy AP 允许普通 Wi-Fi 客户端使用密码连接。微软样例的 AP 本身只提供本地互通，移动热点开启时优先于 Legacy AP。ICS 文档将符合条件的 PPPoE 列为可共享连接。 [微软样例](https://github.com/microsoft/Windows-classic-samples/blob/main/Samples/WiFiDirectLegacyAP/README.md) · [驱动文档](https://learn.microsoft.com/en-us/windows-hardware/drivers/partnerapps/wi-fi-direct) · [ICS 连接类型](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/ics/shared-connections) | 先验证 MT7925 能独立建立加密 AP，再验证新建的接口能否成为 ICS 私有端口、客户端能否自动获得网关和 DNS。 |
| WinNAT | 微软的 Hyper-V 指南说明 WinNAT 单内部前缀约束，客户端的地址配置需要单独提供。 [WinNAT 配置](https://learn.microsoft.com/en-us/virtualization/hyper-v-on-windows/user-guide/setup-nat-network) | 测试前核对现有 NAT 和虚拟网络。仍需证明 Wi-Fi 下游、PPPoE 出口、地址分配与 DNS 能共同工作。 |

首先验证 WinRT。若同应用的 Wi-Fi 对照通过，但 PPPoE 无可关联的配置文件、被拒绝或客户端仍不能出网，则将 Wi-Fi Direct 的建网能力与 ICS 的转发能力分开验证。启用新的 ICS 公用连接会自动关闭现有公用共享。后续实验必须在确认共享状态可读且空闲后才能变更，且只撤销本工具拥有的资源。 [ICS 启用语义](https://learn.microsoft.com/en-us/windows/win32/api/netcon/nf-netcon-inetsharingconfiguration-enablesharing)

诊断从 RAS 会话设备类型识别 PPPoE，通过已协商 IPv4 与本机 IP 接口的唯一匹配关联路由。RAS 的登录会话 LUID 和电话簿 GUID 标识的是不同对象。经典 ICS 的 RAS 可见性取决于 COM 安全初始化，初版脚本报告的是当前 PowerShell 进程能读到的观察结果。 [PPPoE 类型](https://learn.microsoft.com/en-us/windows/win32/rras/point-to-point-protocol-over-ethernet-connections) · [RAS 会话](https://learn.microsoft.com/en-us/windows/win32/api/ras/nf-ras-rasenumconnectionsw) · [PPP IPv4 投影](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/legacy/aa377634(v=vs.85)) · [ICS COM 初始化](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/ics/getting-started-using-the-ics-and-icf-api)

## 第一轮只读对照

在向导的三个情景位置采集和对比，或用命令行的 `--json` 保存每种状态后导入。分别记录 Windows 设置显示的上游类型和错误原文，保留既有 VPN、VMware 和其他虚拟网卡配置。报告标记、接口代号和相同的 Windows 构建号无法认证采样机器。实验前确认报告来自同一目标机。

| 状态 | 操作与记录 |
| --- | --- |
| Wi-Fi 上游 | PPPoE 断开，Wi-Fi 已连接且主机能正常打开 HTTPS 网站。确认诊断能读到首选配置文件和相应接口。热点的已知成功结果作为后续对照。 |
| 纯 PPPoE | Wi-Fi 无上游连接，保持 Wi-Fi 射频开启。确认主机能打开同一 HTTPS 网站。比较 PPPoE 会话、IPv4 默认路由与 WinRT/ICS 的接口关联。 |
| 无上游 | PPPoE 和上游 Wi-Fi 均断开。确认报告能区分系统确实未返回连接与查询失败。记录仍由既有网络提供的任何默认路由。 |

每次换上游后等系统联网状态稳定再采样。若正在重连或接口对应不唯一，记录该状态并采集稳定后的第二份快照。

## 只读 API 预检

从向导 **Experiment plan** 下载脚本，或从项目根目录在 Windows PowerShell 5.1 执行：

```powershell
powershell.exe -NoProfile -NonInteractive -File .\experiments\winrt-preflight.ps1
powershell.exe -NoProfile -NonInteractive -File .\experiments\sharing-preflight.ps1
```

WinRT 预检读取会话启动 API、显式内网适配器 API、配置文件的连通性、能力，以及当前进程有权限读取的热点状态。接口类型 23 表示通用 PPP，仍需诊断报告中的 RAS 证据来确认 PPPoE。共享预检读取 Wi-Fi Direct Legacy 控制接口是否存在，以及经典 ICS 当前进程可见的共享角色和 PPPoE 候选计数。API 存在和空计数均需和目标机实况对照。继续下一步前，先在计划中复核所有现有共享、地址、防火墙和网桥的恢复条件。

## 后续热点验收

1. 使用匹配 PPPoE 的配置文件试启临时热点，记录操作状态码。仅当热点和共享空闲且基线可读时进行会改配置的实验。
2. 手机或 iPad 关闭蜂窝与备用出口，验证无需客户端、凭密码加入、自动分配 IPv4、默认网关和 DNS。依次记录关联、寻址、域名解析和实际 HTTPS。
3. 在主机确认客户端测试请求经 PPPoE 出站。比较同一请求的 PPPoE 断开和重拨行为，验证断线时不会切换到未经选择的接口，重连后可恢复。
4. 验证应用停止、启动失败和进程退出后的清理，对照原始共享、路由、地址和防火墙配置，确认既有 VPN 与虚拟网络仍可用。

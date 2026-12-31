# Windows PPPoE 热点候选实验

此实验版从 Windows PowerShell 进程通过 WinRT 请求会话级热点。适用目标为 Windows 11 24H2 或更新版本。先用普通用户运行只读入口。以下使用 x64 文件名，ARM64 将 `amd64` 换成 `arm64`。

```powershell
.\pppoe-experiment-windows-amd64.exe
.\pppoe-experiment-windows-amd64.exe --simulate
.\pppoe-experiment-windows-amd64.exe --live
```

默认只读，`--simulate` 在内存中运行同一控制流程。`--live` 要求交互控制台，且仅在通过预检后接受输入 `y`（大小写均可）确认。即使已经确认，程序也会重查 RAS、路由、WinRT 上游和共享状态。预览过期或状态变化时，重新运行并检查当前情况。

## 预检与已知边界

- 仅接受一个稳定的 RAS PPPoE 链路、唯一 IPv4 接口匹配、一张物理 Wi-Fi 网卡，以及 PPPoE 接口承载唯一最低成本的 IPv4 默认路由；其他接口更高成本的默认路由保留并记录。本地还对两个分处 IPv4 地址空间两侧的目标执行无发包路由查找。具体客户端路径需另行实测。
- 仅接受可唯一映射且为系统首选的 WinRT PPPoE 配置文件，并要求热点为 Off。经典 ICS 探针须成功枚举到连接且未观察到启用项；空枚举、权限不足或读取失败均保留待确认状态（普通用户下经典 ICS COM 枚举为空，会以 `sharing_unconfirmed` 阻塞，需在管理员上下文读取并执行）。COM 调用的可见范围有限，实验前还应在 Windows 设置核对当前热点以及现有共享。保留现有 VPN、虚拟网卡和路由配置。
- 当前进程需要获得 `wiFiControl` 能力。若报告能力码 7，请保留结果并结束验证。此交付使用系统 Windows PowerShell 的调用上下文。带应用能力声明的打包宿主属于后续工作。 [微软能力要求](https://learn.microsoft.com/en-us/uwp/api/windows.networking.networkoperators.networkoperatortetheringmanager.createfromconnectionprofile)
- 启动只提交 WPA2 会话级 SSID 和随机密码。工具不调用持久热点配置、ICS 写入、路由写入、防火墙修改或驱动安装。WinRT 自身可能临时调整共享和地址。 [会话级启动 API](https://learn.microsoft.com/en-us/uwp/api/windows.networking.networkoperators.networkoperatortetheringmanager.starttetheringasync?view=winrt-26100)

## 恢复和实机验收

1. 若启动状态和当前配置都能确认同一个会话，控制台显示 SSID、临时密码与 Wi-Fi 连接二维码（手机相机扫码即可加入，也可手动输入）。用关掉蜂窝数据的手机加入，依次检查 DHCP 地址、网关、DNS、HTTPS，并在主机核对经 PPPoE 的出口。
2. 保持控制台打开。`status` 只读复核，`stop` 请求停止实验创建的会话，`quit` 和 Ctrl+C 尝试清理再退出。会话在十分钟到达后触发同一清理流程。
3. 只有同一适配器进程确认成功启动、当前热点为 On 且当前配置与本次随机 SSID 和密码匹配时，才调用停止。在当前配置读取器只暴露持久配置或结果超时时，保留未知状态。先用 `status` 复核。仍未决时，在 Windows 设置核对该实验 SSID 后仅结束确认属于本次实验的热点。 [当前配置读取接口](https://learn.microsoft.com/en-us/uwp/api/windows.networking.networkoperators.networkoperatortetheringmanager.getcurrentaccesspointconfiguration?view=winrt-26100)
4. 比较前后接口、地址、路由、共享，以及既有 VPN 和虚拟网络功能。观察完整链路之前，程序的 WinRT 开启状态只能视为热点启动证据。

## Wi-Fi Direct／ICS 后备实验

候选控制器没有接通 ICS 写入。仓库中的 [接口映射器](../experiments/ics-endpoints.ps1) 可只读检查显式选定的公用接口。脚本也接受同一实验上下文中捕获的启动前基线、已经启动的 GO 发布者及其接受的已连接 `WiFiDirectDevice`。它用连接本端地址、启动前后接口身份变化、IP Helper GUID 和经典 ICS 条目确认私用候选。缺少同行对象、接口歧义或 COM 无法看到对应行时，保留待验证状态。未来试写前仍需证明共享、防火墙、地址和网桥能完整恢复。 [Wi-Fi Direct 端点对](https://learn.microsoft.com/en-us/uwp/api/windows.devices.wifidirect.wifidirectdevice.getconnectionendpointpairs) · [ICS 配置接口](https://learn.microsoft.com/en-us/windows/win32/api/netcon/nn-netcon-inetsharingconfiguration)

## 从源码构建

```sh
go test -race ./...
go run ./cmd/pppoe-diag --experiment --simulate
mkdir -p out
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-X main.defaultMode=experiment" -o out/pppoe-experiment-windows-amd64.exe ./cmd/pppoe-diag
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-X main.defaultMode=experiment" -o out/pppoe-experiment-windows-arm64.exe ./cmd/pppoe-diag
```

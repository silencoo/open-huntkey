# 逆向结论摘要

本文只保留 OpenHuntkey 实现所依赖、并且有代码或抓包证据支持的结论。早期探索过程中的猜测不会作为协议事实记录。

## 目标

原厂 Huntkey AIO Program 可以向水冷头 LCD 切换图片或视频，但没有公开 SDK。当前分析对象在 `adb devices -l` 中报告 `model:bd10_hangjia`。逆向工作的目标不是复刻整个原厂程序，而是确认以下最小闭环：

1. PC 如何连接显示设备；
2. 媒体文件如何到达设备；
3. 如何选择设备上的媒体；
4. 为什么 PC 程序需要持续运行。

## 已验证的通信链路

```text
OpenHuntkey / 原厂 HangJia.exe
        │
        ├─ 调用 adb push 上传媒体到 /sdcard/
        │
        └─ 建立本地 TCP 连接
                 │
                 ▼
       adb forward tcp:<本地端口> tcp:22222
                 │
                 ▼
             USB / Android adbd
                 │
                 ▼
       设备 127.0.0.1:22222 显示服务
```

原厂程序通常使用本地端口 `3535`。OpenHuntkey 优先让 ADB 动态分配空闲端口，避免与原厂程序或其他服务冲突。设备侧服务端口仍为 `22222`。

原厂程序还把 `ANDROID_ADB_SERVER_PORT` 写为机器级 `5555`，用 `adb nodaemon server` 维持独立 server，并在设备连上后发送 `shell am broadcast -a mmi.turn.on.screen`。OpenHuntkey 实现等价初始化，但使用自己的 `15037`，避免与原厂残留 server 以及 MuMu 等模拟器争用同一个 ADB server。

## 原厂程序中各组件的实际角色

| 组件 | 结论 |
| --- | --- |
| `HangJia.exe` | .NET/WPF 主程序，负责 UI、ADB 调用和显示服务 TCP 通信 |
| `Assets/ADB/adb.exe` | 上传媒体、建立端口转发的实际传输工具 |
| `HangJia.sys` | WinRing0 系列硬件监控驱动，用于读取 PC 传感器，不是 LCD 媒体传输驱动 |
| `HidSharp.dll` | 在已分析的显示切换路径中没有发现调用，不是当前通信主链路 |
| 设备应用 | 包名为 `com.hr.cpuinfoshow`，内部服务监听设备本机 `22222` |

## 媒体切换闭环

一次切换由两个独立步骤组成：

1. 通过 `adb push` 把图片或视频放到设备 `/sdcard/`；
2. 在显示服务 TCP 连接中发送只包含设备端文件名的选择帧。

这意味着选择帧本身不传输图片或视频内容。原厂抓包中的图片与视频选择使用同一个命令 `0x1F`，媒体类型由文件扩展名和设备端解码逻辑决定。

设备确认选择后，PC 继续在同一 TCP 连接中约每秒发送一次心跳。设备分别返回：

- 媒体选择成功：`0x30`，即 ASCII `0`；
- 心跳成功：`0x32`，即 ASCII `2`。

OpenHuntkey 因此把 TCP 会话作为后台保活对象；断线后会重新建立 ADB 转发、TCP 连接，并重新选择上次的设备端文件名。

## 证据等级

### 已验证

- 媒体通过 ADB 上传到设备文件系统；
- 显示服务位于设备 TCP `22222`；
- 媒体选择帧为固定 39 字节；
- 文件名字段为 32 字节、UTF-8、右侧补零；
- 媒体选择命令为 `0x1F`；
- 帧尾使用 8 位加法和；
- 选择 ACK 为 ASCII `0`；
- 心跳 ACK 为 ASCII `2`；
- 原厂程序在同一连接上持续发送 46 字节心跳。

### 有证据但未完全解码

- 心跳帧中包含随时间变化的硬件数据；
- 心跳的命令/类型前缀为 `01 15`；
- 心跳帧尾同样符合 8 位加法和；
- 持续心跳与显示会话生命周期相关。

OpenHuntkey 重放一条完整抓取到的心跳帧，而不伪造未知字段。

### 尚未确认

- 心跳每个字段的确切传感器含义；
- 设备支持的全部图片、视频编码参数；
- 亮度、旋转、屏幕电源等其他命令；
- 不同 OEM 固件是否使用完全相同的端口和 ACK；
- 长时间重放固定传感器值是否会影响某些固件的附加功能。

## 被排除的早期假设

以下方向曾用于探索，但没有进入 OpenHuntkey 的实现：

- 直接通过 HID 发送媒体；
- 通过 `HangJia.sys` 控制 LCD；
- 向显示服务发送 JSON；
- 根据反编译常量猜测未抓包验证的亮度或屏幕命令；
- 把所有 `AA F5` 帧强行套入同一个长度公式。

最后一点尤其重要：媒体选择帧中的 `23 00` 与后续 35 字节一致，但心跳中的 `26 00` 与完整 46 字节帧不满足同一总长度关系。因此当前只对媒体选择帧声明精确结构，心跳保持为不透明字节序列。

## 代码对应关系

- 帧构造和抓包回归样例：[`internal/lcd/protocol.go`](../internal/lcd/protocol.go)、[`internal/lcd/protocol_test.go`](../internal/lcd/protocol_test.go)
- ADB 设备发现、上传和转发：[`internal/lcd/adb_windows.go`](../internal/lcd/adb_windows.go)
- TCP ACK 校验：[`internal/lcd/client.go`](../internal/lcd/client.go)
- 断线重连和保活：[`internal/lcd/manager_windows.go`](../internal/lcd/manager_windows.go)

原始 APK、反编译产物、完整抓包和试验脚本没有复制进本仓库。它们体积大、噪声多，也包含大量已被后续证据推翻的中间假设；本仓库通过固定抓包样例测试保留可复现的最小证据。

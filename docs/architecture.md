# 程序架构

OpenHuntkey 是一个仅面向 Windows x64 的 Go 桌面程序。目标是保持交付简单：最终用户只需要一个 EXE，同时 GUI、托盘、ADB 上传和显示保活相互独立。

## 组件

```text
cmd/openhuntkey
├─ Windows 主窗口与文件选择器
├─ 托盘图标、双击和右键菜单
└─ 单实例锁、日志初始化
        │
        ▼
internal/lcd.Manager
├─ 状态发布
├─ 每秒心跳
├─ 断线重连
├─ 异步媒体切换
└─ 驱动状态检测
        │
        ├───────────────┐
        ▼               ▼
internal/lcd.ADB   internal/lcd.displayClient
设备发现/上传/转发    TCP 帧与 ACK 校验
        │
        ▼
internal/driver
SetupAPI 设备驱动检测、UAC 提权安装

internal/assets
└─ 解包 EXE 内嵌的 ADB、DLL、驱动 INF 和图标

internal/settings
└─ 保存上次选择的本地路径和设备端文件名

internal/autostart
└─ 读写当前用户的 Windows 登录启动项
```

## GUI 与托盘

GUI 使用原生 Windows 控件库 Walk：

- 所有控件更新回到 Windows UI 线程；
- 关闭窗口会取消关闭并隐藏到托盘；
- 最小化窗口同样隐藏；
- 托盘双击恢复窗口；
- GUI 开关管理当前用户的 Windows 登录启动项；
- 由登录启动时使用 `--startup` 静默进入托盘，手动启动仍显示主窗口；
- 托盘菜单可直接选择图片、视频、重连或退出。

项目 vendor 中对 Walk 的通知图标消息处理做了一处很小的兼容修改：把 `WM_LBUTTONDBLCLK` 也发布为鼠标事件，使程序能够可靠识别托盘双击。对应修改位于：

```text
vendor/github.com/lxn/walk/notifyicon.go
```

重新执行 `go mod vendor` 会覆盖这处修改，更新依赖时需要重新应用或改用包含该修复的上游版本。

## ADB 驱动自动安装

当前 Windows 10/11 的系统 `winusb.inf` 包含 `ADB.NT`，会为 `USB\Class_FF&SubClass_42&Prot_01` 注册标准 ADB 接口 GUID。因此不能仅凭 INF 文件名把系统 WinUSB 误判成坏驱动。`internal/driver` 按实际 ADB 能力检测和修复：

- **检测（只读，无需管理员）**：用 SetupAPI 枚举 `USB\VID_0E8D&PID_201C` 在线节点，读取 problem code、服务、Compatible IDs 和 `DeviceInterfaceGUIDs`，判断设备是「USB 未枚举」「ADB 驱动正常」还是「ADB 接口异常」。系统 `winusb.inf` 只要具有标准 ADB GUID 或 `WINUSB + FF/42/01` 就是正常驱动。
- **提权修复**：仅在设备已经枚举且 ADB 接口确实异常时，主进程才用 `ShellExecute("runas")` 重新拉起自身。内嵌 INF 复用系统 `ADB.NT`、`ADB.NT.HW` 和 `ADB.NT.Services`，确保标准 ADB GUID 被注册；设备未枚举时绝不弹 UAC。
- **结果握手**：原进程轮询标记文件（`%LOCALAPPDATA%\OpenHuntkey\driver-install-result.json`，带随机 token 防串号），读取结果后更新 GUI 并触发重连。
- **结果验证**：只有安装后节点仍在线且具备 ADB 接口才报告成功；`pnputil` 失败、节点消失或只出现任意 `oem*.inf` 都不能冒充成功。
- **防 UAC 轰炸**：每次运行只自动弹一次 UAC；之后仅保持「修复 ADB 驱动」按钮可用，由用户手动触发。

GUI 的「设备与后台保活」区域显示驱动状态行和安装按钮。`internal/lcd.Manager` 通过 `driverAccessor` 接口访问驱动能力，测试可注入假实现。

驱动 INF 只匹配 `bd10_hangjia`（`USB\VID_0E8D&PID_201C`），不会影响其他设备。

## 后台并发模型

后台只有一个 Manager 负责状态：

- 保活循环每秒调用一次 TCP 心跳；
- 连接失败后等待 5 秒再重新探测；
- 媒体上传在独立 goroutine 中执行，避免阻塞 GUI；
- 上传期间不会持有 TCP 会话锁，因此已有内容仍然正常心跳；
- 真正发送选择帧时才短暂获取 TCP 操作锁；
- ADB 命令通过独立互斥锁串行执行，避免多个 `adb` 子进程同时修改转发或设备状态。
- 每个 ADB 子进程都强制使用 OpenHuntkey 私有 server 端口 `15037`，不继承 MuMu、手机助手或原厂程序写入的 `ANDROID_ADB_SERVER_PORT`。
- 建立转发后以 best-effort 方式发送原厂 `mmi.turn.on.screen` 广播；不支持该广播的兼容固件仍可继续建立 TCP 会话。

两个关键锁的职责：

| 锁 | 保护内容 |
| --- | --- |
| `adbMu` | 设备发现、端口转发、媒体上传 |
| `opMu` | TCP connect、select、heartbeat、close |

锁顺序避免在上传和自动重连之间形成循环等待。

## 状态机

```text
disconnected
     │
     ▼
connecting ──────────────┐
     │                   │ 失败
     ▼                   │
active ── 心跳失败 ──► error
  │                      │
  └──── 手动重连 ────────┘
```

主要状态字段包括：

- ADB 设备序列号和 model 标识；
- 本地转发端口；
- 当前媒体路径与类型；
- 设备端短文件名；
- 最近一次成功心跳；
- 是否正在上传；
- 最近错误。

Manager 只发布状态快照，不直接操作 GUI。UI 订阅快照后通过 Walk 的 `Synchronize` 回到主线程更新控件。

## 单文件资源

以下文件位于 `internal/assets/runtime/`，通过 `go:embed` 编入 EXE：

- `adb.exe`
- `AdbWinApi.dll`
- `AdbWinUsbApi.dll`
- `tray.ico`

ADB 需要从文件系统同目录加载两个 DLL，不能直接从内存运行。程序因此按全部资源内容计算版本哈希，并解包到：

```text
%LOCALAPPDATA%\OpenHuntkey\runtime\<hash>\
```

解包逻辑会逐字节校验已有文件，并修复缺失或被修改的私有运行组件。版本目录使升级后的新资源不会与旧版本混用。

Windows manifest、DPI 设置和 EXE 图标已经编译到：

```text
cmd/openhuntkey/rsrc_windows_amd64.syso
```

最终交付仍然只有 `OpenHuntkey.exe`；缓存目录由程序首次运行时自动生成。

## 配置与日志

```text
%APPDATA%\OpenHuntkey\config.json
%LOCALAPPDATA%\OpenHuntkey\logs\openhuntkey.log
```

配置只保存恢复上次选择所需的最少信息，不保存媒体内容。日志不上传网络。

开机启动状态不写入 `config.json`，而是直接以 Windows 当前用户注册表为准：

```text
HKCU\Software\Microsoft\Windows\CurrentVersion\Run\OpenHuntkey
```

启动命令包含当前 EXE 的绝对路径和 `--startup` 参数。GUI 每次重新显示时会刷新开关状态；如果 EXE 被移动，旧路径不会被误报为已启用，重新开启即可修复注册路径。

OpenHuntkey 自身不会访问互联网。运行时通信限定为：

- 本机启动的 ADB 子进程；
- ADB 与 USB 设备；
- `127.0.0.1` 上的 ADB TCP 转发。

## 测试边界

当前自动化测试覆盖：

- 内嵌资源完整解包与损坏修复；
- 开机启动命令的路径引用和比较；
- 配置保存与加载；
- 两条完整抓包选择帧；
- 心跳长度和校验和；
- 长中文路径到设备短文件名的映射；
- ADB devices/forward 输出解析；
- TCP 假设备上的选择 ACK 和心跳 ACK。

构建脚本会在完全离线、强制使用 `vendor/` 的条件下先运行测试，再生成 Windows GUI EXE：

```powershell
.\build.ps1
```

未由自动测试覆盖的部分：

- 不同固件版本的实机兼容性；
- 设备支持的具体 MP4 codec/profile；
- USB 热插拔时所有厂商 ADB 驱动组合；
- 长时间固定心跳帧的固件行为。

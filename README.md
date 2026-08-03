# OpenHuntkey

OpenHuntkey 是一个替代原厂 Huntkey AIO Program 的 Windows 托盘管理程序。它把已经抓包验证的媒体切换帧和保活心跳移植到了 Go，并提供原生 Windows GUI。

## 兼容性

当前开发和协议验证目标的 ADB 标识为：

```text
model:bd10_hangjia
```

| 设备/固件 | 状态 |
| --- | --- |
| `bd10_hangjia` | 当前开发目标；媒体选择协议和保活流量来自该设备 |
| 其他 Huntkey AIO LCD | 可能复用同一方案，但尚未逐型号实机验证 |

如果其他型号同样通过 ADB 转发到设备 `127.0.0.1:22222`，并对选择帧和心跳分别返回 ASCII `0`、`2`，OpenHuntkey 理论上可以兼容。提交兼容性报告时请附带 `adb devices -l` 中的 model、原厂软件版本和测试结果。

## 已实现

- 常驻 Windows 通知区域，关闭或最小化主窗口后继续后台运行
- 双击托盘图标重新打开 GUI
- GUI 可开启或关闭当前用户的 Windows 开机自动启动
- 托盘右键菜单可直接切换图片、切换视频、重连或退出
- 图片支持 JPG、JPEG、PNG、GIF、BMP
- 视频支持 MP4
- 媒体上传时保持已有 TCP 心跳，不中断当前显示
- USB/ADB 断线后每 5 秒自动检测并重连
- 使用独立的本机 ADB 服务端口，避免 MuMu、手机助手或 Android Studio 的 ADB 服务互相替换
- 连接后发送原厂固件的 `mmi.turn.on.screen` 唤屏广播
- 正确识别 Windows 自带的 `winusb.inf [ADB.NT]`；仅在设备已枚举但 ADB 接口确实异常时提供提权修复
- 重连后自动恢复上次选择的设备端媒体
- 中文或超长本地文件名自动映射为协议允许的 32 字节以内名称
- 防止重复启动多个管理器实例

## 单文件交付

最终用户只需要 `OpenHuntkey.exe`。本地构建后文件位于 `dist\OpenHuntkey.exe`；GitHub 仓库建议通过 Release 附件发布 EXE，而不是把构建产物提交进 Git 历史。

程序不会读取仓库里的 `horiemtech` 临时目录，也不会依赖系统 PATH、外部 Python、外部 ADB 或原厂程序。以下运行组件已经通过 `go:embed` 编入 EXE：

- `adb.exe`
- `AdbWinApi.dll`
- `AdbWinUsbApi.dll`
- 多尺寸 Windows 托盘图标
- `openhuntkey_adb.inf`（仅匹配 `bd10_hangjia`，复用 Windows 自带 `ADB.NT` 配置作为异常状态下的修复定义）

由于 `adb.exe` 必须从文件系统加载同目录 DLL，程序首次运行时会把内嵌组件校验后解包到：

```text
%LOCALAPPDATA%\OpenHuntkey\runtime\<资源版本哈希>\
```

这只是 EXE 的私有运行缓存，不需要用户手工安装或携带。

## 使用

1. 建议先退出原厂 `HangJia.exe`，避免两个程序同时切换显示内容。
2. 双击运行 `OpenHuntkey.exe`。
3. 保持水冷显示设备通过 USB 连接并完成 ADB 授权。
4. 点击“选择并切换图片…”或“选择并切换视频…”。
5. 如需登录 Windows 后自动运行，在 GUI 中勾选“登录 Windows 后自动在托盘运行”。
6. 关闭窗口后程序仍会在托盘中保活；双击托盘图标可再次打开。
7. 需要真正退出时，在托盘图标右键菜单中选择“退出 OpenHuntkey”。

状态和偏好分别保存在：

```text
%APPDATA%\OpenHuntkey\config.json
%LOCALAPPDATA%\OpenHuntkey\logs\openhuntkey.log
```

开机启动开关使用当前用户的标准注册表启动项：

```text
HKCU\Software\Microsoft\Windows\CurrentVersion\Run\OpenHuntkey
```

它不需要管理员权限。由 Windows 登录启动时，程序会直接进入托盘并保持显示连接，不主动弹出主窗口。

## 离线构建

项目已提交 `vendor/` 依赖和生成好的 Windows 资源对象，构建阶段不需要联网，也不需要重新安装图标工具。

要求：

- Windows 10/11 x64
- Go 1.25 或更新版本

在项目目录执行：

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

脚本会先离线运行全部测试，再生成：

```text
dist\OpenHuntkey.exe
```

## 协议依据与限制

切换命令来自逆向阶段 `mitm_events.log` 中确认的 PC → 设备帧：

```text
AA F5 23 00 01 1F <32 字节文件名> <sum8>
```

设备对切换帧响应 ASCII `0`，对抓取到的保活帧响应 ASCII `2`。程序严格验证响应，异常时会关闭旧连接并自动重连。

原始大体积抓包不提交到本仓库；两条完整媒体选择帧已经固化在 `internal/lcd/protocol_test.go` 中作为可复现证据。

MP4 是否能正常解码仍取决于设备固件支持的编码参数。当前程序不会引入 FFmpeg 转码，以保持单 EXE、快速启动和较小体积。

## 技术文档

- [逆向结论摘要](docs/reverse-engineering.md)：通信链路、证据等级、已排除的早期假设
- [显示服务协议](docs/protocol.md)：39 字节媒体选择帧、ACK、心跳和会话顺序
- [程序架构](docs/architecture.md)：GUI、后台并发、资源内嵌、状态机和测试边界
- [GitHub 仓库发布说明](docs/repository-notes.md)：建议提交内容、Release 策略和公开发布前检查

仓库只保留实现所需的已验证结论。原始 APK、厂商安装包、完整反编译产物、大体积抓包和被后续证据推翻的猜测不会复制到本项目。

## 项目结构

```text
cmd/openhuntkey/             Windows GUI、托盘和 EXE 资源
internal/assets/             内嵌 ADB/图标资源及安全解包
internal/autostart/          当前用户 Windows 开机启动项
internal/lcd/                ADB、协议、TCP 会话和后台保活
internal/settings/           用户偏好持久化
assets/branding/             生成的品牌图标 PNG/ICO
docs/                        精简的逆向、协议、架构和发布文档
vendor/                      可离线构建的 Go 依赖
build.ps1                    测试并构建单文件 EXE
```

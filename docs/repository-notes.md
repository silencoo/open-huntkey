# GitHub 仓库发布说明

本文记录首次初始化公开或私有 GitHub 仓库前需要明确的事项。

## 建议提交

- Go 源码与测试；
- `docs/` 文档；
- `assets/branding/` 图标源文件；
- `cmd/openhuntkey/rsrc_windows_amd64.syso`；
- `vendor/`，用于可复现的离线构建；
- `internal/assets/runtime/` 中由 EXE 内嵌的运行组件；
- `THIRD_PARTY_NOTICES.md`。

## 不建议提交

- `dist/` 构建产物；
- `.gocache/`、`.tools/`、`.venv/`；
- 原始 APK、反编译目录和厂商完整安装包；
- 大体积抓包、屏幕截图和临时测试视频；
- 包含本机绝对路径的调试日志。

当前 `.gitignore` 已排除构建缓存和 `dist/`。建议把编译后的 `OpenHuntkey.exe` 作为 GitHub Release 附件发布，而不是直接提交到 Git 历史。

## 公开发布前必须决定

### 项目许可证

当前仓库没有为 OpenHuntkey 自身选择 `LICENSE`。在公开仓库前应由仓库所有者明确选择许可证；不要只依赖第三方包自己的许可证。

### ADB 再分发

项目目前内嵌的是原厂软件包中附带的 Android Debug Bridge 二进制。`THIRD_PARTY_NOTICES.md` 已注明来源，但公开再分发前仍应由仓库所有者确认其适用许可。

如果不希望在源码仓库分发这些二进制，可以在将来改成以下策略之一：

1. Release 构建流程从已确认许可的 Android Platform Tools 来源准备 ADB；
2. 源码构建要求开发者自行放置 ADB，官方 Release 仍提供自包含 EXE；
3. 只在私有仓库保留内嵌运行组件。

这属于发布策略选择，不应在没有仓库所有者决定的情况下自动修改。

### Go module 名称

当前 module 为：

```text
open-huntkey
```

它对构建桌面 EXE没有影响。如果计划让其他 Go 项目导入本仓库包，可以在确定 GitHub 地址后改为：

```text
github.com/<owner>/open-huntkey
```

如果仓库只发布桌面程序，也可以保持当前名称。

## Release 建议

1. 在干净工作区运行 `build.ps1`；
2. 记录脚本输出的 SHA256；
3. 用版本号创建 Git tag；
4. 创建 GitHub Release；
5. 上传 `dist/OpenHuntkey.exe`；
6. 在 Release Notes 中写明支持的设备/固件和实机验证结果。

在接入 CI 前，不要把未经实机测试的设备兼容性描述成普遍保证。

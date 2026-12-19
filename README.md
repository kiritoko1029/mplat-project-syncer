# mplat Project Syncer

基于 [VivaUI](https://vivaui.dev/zh/) 的 Go 原生桌面应用。macOS 发布为可双击打开的 `.app`，Windows 发布为隐藏控制台的 GUI `.exe`。它连接公网工作台，提供登录、项目和仓库读取、工作区概要、本地目录选择、本地导入和持续同步。

同步器不会强制覆盖远端分支。发现历史分叉、工作区有未提交修改、保护分支拒绝推送或认证失败时会停止该轮同步并在界面显示原因。

## 使用

双击 macOS `.app` 或 Windows `.exe` 会直接打开连接窗口。也可以在终端运行：

```sh
mplat-sync import --origin https://workbench.example.com --directory "/path/to/projects"
```

窗口中输入公网工作台地址、账号和密码，点击“连接公网工作台”即可读取可见项目、项目仓库和工作区摘要。选择本地目录后，点击工作台“项目与代码 → 本地导入与同步”中的 Go 同步器入口。同步器窗口会显示本机连接码，导入完成后点击“开始自动同步”。密码只保存在当前进程内。

已有工作台仓库可直接运行：

```sh
mplat-sync watch \
  --origin https://workbench.example.com \
  --project workspace \
  --repository order-portal \
  --branches main,develop \
  --directory "/path/to/order-portal" \
  --username alice
```

## 构建

需要 Go 1.26 和 Git。

```sh
go test ./...
go build ./cmd/mplat-sync
```

GitHub Actions 会构建 Windows amd64、macOS arm64 和 macOS amd64 压缩包。推送 `v*` 标签时自动创建 GitHub Release。

# mplat Project Syncer

基于 [VivaUI](https://vivaui.dev/zh/) 的 Go 原生桌面应用。macOS 发布为可双击打开的 `.app`，Windows 发布为隐藏控制台的 GUI `.exe`。它连接公网工作台，提供登录、项目和仓库读取、工作区概要、本地目录选择、本地导入和持续同步。

同步器不会强制覆盖远端分支。发现历史分叉、工作区有未提交修改、保护分支拒绝推送或认证失败时会停止该轮同步并在界面显示原因。

## 使用

双击 macOS `.app` 或 Windows `.exe` 会直接打开连接窗口。也可以在终端运行：

```sh
mplat-sync import --origin https://workbench.example.com --directory "/path/to/projects"
```

窗口只需要填写公网工作台地址。完整工作台页面会直接嵌入应用窗口，登录、项目、仓库、工单、流水线、数据库、问答和控制面板都使用工作台自己的页面和权限。选择本地目录后，点击工作台“项目与代码 → 本地导入与同步”中的 Go 同步器入口。同步器通过内嵌页面的当前登录会话接收同步授权，不再重复填写账号和密码。

关闭主窗口只会隐藏窗口，后台同步继续运行。点击系统托盘图标可以重新打开工作台、打开同步面板、立即同步或退出程序。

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

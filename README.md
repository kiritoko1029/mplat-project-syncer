# mplat Project Syncer

基于 [VivaUI](https://vivaui.dev/zh/) 的 Go 原生桌面同步器。它复用工作台本地导入的回环协议，完成首次导入后继续监听本地 Git 分支，并在本地与工作台历史保持快进关系时自动同步。

同步器不会强制覆盖远端分支。发现历史分叉、工作区有未提交修改、保护分支拒绝推送或认证失败时会停止该轮同步并在界面显示原因。

## 使用

在工作台“项目与代码 → 本地导入与同步”中运行：

```sh
mplat-sync import --origin https://workbench.example.com --directory "/path/to/projects"
```

将程序输出的连接码粘贴回工作台。导入完成后，在同步器窗口输入工作台账号和密码并点击“开始自动同步”。密码只保存在当前进程内。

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

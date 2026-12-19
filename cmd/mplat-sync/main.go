package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/kiritoko1029/mplat-project-syncer/internal/syncer"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

var version = "dev"

type model struct {
	delivery        *app.Delivery
	web             app.WebHost
	webView         *app.WebView
	server          *syncer.ProtocolServer
	scanner         *syncer.Scanner
	root            string
	origin          string
	code            string
	target          syncer.Target
	configured      bool
	username        string
	password        string
	status          string
	lastSync        string
	engine          *syncer.Engine
	service         *syncer.ServiceClient
	insecure        bool
	connected       bool
	user            syncer.User
	projects        []syncer.Project
	repositories    []syncer.RepositoryInfo
	projectID       string
	repositoryName  string
	workspaceStatus string
	mu              sync.Mutex
}

func (m *model) page() {
	m.mu.Lock()
	status, last, configured := m.status, m.lastSync, m.configured
	connected, user, projects, repositories, workspaceStatus := m.connected, m.user, append([]syncer.Project(nil), m.projects...), append([]syncer.RepositoryInfo(nil), m.repositories...), m.workspaceStatus
	m.mu.Unlock()
	ui.Column().Fill().Pad(24).Gap(12).Children(func() {
		ui.Text("mplat Project Syncer").FontSize(24).Bold()
		ui.Text("VivaUI 原生同步器 · " + version).Muted()
		ui.TextField(&m.origin, "工作台公网地址", "https://workbench.example.com")
		ui.Text("工作台来源：" + m.origin)
		ui.Text("本地目录：" + m.root)
		if ui.Button("选择本地项目目录").Clicked() {
			m.selectDirectory()
		}
		ui.TextField(&m.username, "工作台用户名", "请输入工作台账号")
		ui.TextField(&m.password, "工作台密码", "密码只保存在当前进程内")
		ui.Row().Gap(8).Children(func() {
			if ui.Button("连接公网工作台").Clicked() {
				m.connect()
			}
			if ui.Button("刷新工作区").Clicked() {
				m.refreshWorkspace()
			}
		})
		if connected {
			ui.Text("已连接：" + user.DisplayName + "（" + user.Username + "）").Bold()
			if len(projects) > 0 {
				names := make([]string, 0, len(projects))
				for _, project := range projects {
					names = append(names, project.ID+" / "+project.Name)
				}
				ui.Text("可见项目：" + strings.Join(names, "、"))
			}
			ui.TextField(&m.projectID, "项目标识", "例如 workspace")
			if ui.Button("读取项目仓库").Clicked() {
				m.loadRepositories()
			}
			if len(repositories) > 0 {
				names := make([]string, 0, len(repositories))
				for _, repo := range repositories {
					names = append(names, repo.Name+" · "+repo.ID)
				}
				ui.Text("项目仓库：" + strings.Join(names, "、"))
			}
			ui.Text("工作区概要：" + workspaceStatus).Muted()
		}
		ui.Text("导入连接码：" + m.code).Bold()
		if configured {
			ui.Text("已收到工作台仓库：" + m.target.ProjectID + " / " + m.target.RepositoryName).Bold()
		}
		ui.Row().Gap(8).Children(func() {
			if ui.Button("开始自动同步").Clicked() {
				m.startSync()
			}
			if ui.Button("立即同步").Clicked() {
				m.syncOnce()
			}
		})
		ui.Text("状态：" + status)
		if last != "" {
			ui.Text("最近同步：" + last).Muted()
		}
		ui.Row().Gap(8).Children(func() {
			if ui.Button("打开工作台").Clicked() {
				if m.webView == nil {
					m.openWorkbench()
				} else {
					m.webView.Load(m.origin)
				}
			}
			if ui.Button("刷新工作台").Clicked() && m.webView != nil {
				m.webView.Reload()
			}
		})
		content := ui.Slot().Grow(1)
		if m.webView != nil {
			content.NativeView(m.webView.ID())
		}
	})
}

func (m *model) openWorkbench() {
	view, err := m.web.Open(app.WebViewConfig{
		URL:       m.origin,
		Partition: "mplat-workbench",
		OnLoad: func(load app.WebLoad) {
			if load.Phase == app.WebLoadFinished {
				m.status = "工作台页面已加载"
			}
		},
		OnProcessFailed: func(failure app.WebProcessFailure) {
			m.status = "工作台页面进程异常：" + fmt.Sprint(failure)
		},
	})
	if err != nil {
		m.status = "系统网页引擎不可用：" + err.Error()
		return
	}
	m.webView = view
}

func (m *model) connect() {
	origin, username, password, insecure := m.origin, m.username, m.password, m.insecure
	m.updateStatus("正在连接公网工作台")
	go func() {
		client := syncer.NewServiceClient(origin, insecure)
		user, err := client.Login(username, password)
		if err != nil {
			m.updateStatus(err.Error())
			return
		}
		bootstrap, err := client.Bootstrap()
		if err != nil {
			m.updateStatus(err.Error())
			return
		}
		if m.server != nil {
			m.server.SetOrigin(origin)
		}
		m.delivery.Post(func() {
			m.mu.Lock()
			m.service = client
			m.user = user
			m.projects = bootstrap.Projects
			m.connected = true
			m.status = "已连接公网工作台"
			m.mu.Unlock()
		})
	}()
}

func (m *model) selectDirectory() {
	directory, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: "选择本地项目目录", InitialDirectory: m.root})
	if err != nil {
		if err != app.ErrCanceled {
			m.updateStatus(err.Error())
		}
		return
	}
	scanner, err := syncer.NewScanner(directory)
	if err != nil {
		m.updateStatus(err.Error())
		return
	}
	m.mu.Lock()
	m.root = directory
	m.scanner = scanner
	m.engine = nil
	m.configured = false
	m.status = "本地目录已更新，请重新开始导入"
	m.mu.Unlock()
	if m.server != nil {
		m.server.Scanner = scanner
	}
	m.delivery.Post(func() {})
}

func (m *model) loadRepositories() {
	projectID := m.projectID
	if m.service == nil || projectID == "" {
		m.updateStatus("请先连接工作台并填写项目标识")
		return
	}
	m.updateStatus("正在读取项目仓库")
	go func() {
		repositories, err := m.service.Repositories(projectID)
		if err != nil {
			m.updateStatus(err.Error())
			return
		}
		m.delivery.Post(func() { m.mu.Lock(); m.repositories = repositories; m.status = "项目仓库已更新"; m.mu.Unlock() })
	}()
}

func (m *model) refreshWorkspace() {
	if m.service == nil || m.projectID == "" {
		m.updateStatus("请先连接工作台并填写项目标识")
		return
	}
	go func() {
		workspace, err := m.service.Workspace(m.projectID)
		if err != nil {
			m.updateStatus(err.Error())
			return
		}
		m.delivery.Post(func() {
			m.mu.Lock()
			m.workspaceStatus = fmt.Sprintf("运行 %d · 工单 %d · 补丁 %d", len(workspace.Runs), len(workspace.Issues), len(workspace.Fixes))
			m.mu.Unlock()
		})
	}()
}

func (m *model) startSync() {
	if m.engine == nil {
		m.updateStatus("请先在工作台完成导入，再启动自动同步")
		return
	}
	m.engine.SetCredentials(syncer.Credentials{Username: m.username, Password: m.password})
	if err := m.engine.Start(); err != nil {
		m.updateStatus(err.Error())
		return
	}
	m.updateStatus("自动同步已启动，检测到分支变化后会执行快进同步")
}

func (m *model) syncOnce() {
	if m.engine == nil {
		m.updateStatus("请先在工作台完成导入，再执行同步")
		return
	}
	m.engine.SetCredentials(syncer.Credentials{Username: m.username, Password: m.password})
	m.updateStatus("正在检查本地与工作台分支")
	go m.engine.SyncOnce()
}

func (m *model) updateStatus(value string) {
	m.mu.Lock()
	m.status = value
	m.mu.Unlock()
	m.delivery.Post(func() {})
}

func (m *model) onConfigured(target syncer.Target) {
	m.delivery.Post(func() {
		m.mu.Lock()
		m.target = target
		m.configured = true
		m.status = "已收到导入仓库配置，请输入工作台账号后启动自动同步"
		m.mu.Unlock()
	})
}

func (m *model) onSync(status syncer.Status) {
	m.delivery.Post(func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.status = status.Message
		m.lastSync = status.At.Format("2006-01-02 15:04:05")
	})
}

func runImport(root, origin string, username, password string, interval time.Duration, insecure bool) error {
	scanner, err := syncer.NewScanner(root)
	if err != nil {
		return err
	}
	server, err := syncer.NewProtocolServer(origin, scanner)
	if err != nil {
		return err
	}
	defer server.Close()
	var delivery app.Delivery
	m := &model{delivery: &delivery, server: server, scanner: scanner, root: root, origin: origin, code: server.Code(), status: "等待工作台导入", insecure: insecure}
	m.web.OnReady = m.openWorkbench
	server.OnConfigure = m.onConfigured
	go func() {
		if err := server.Serve(); err != nil && !strings.Contains(err.Error(), "Server closed") {
			log.Print(err)
		}
	}()
	server.OnConfigure = func(target syncer.Target) {
		m.onConfigured(target)
		repo, repoErr := scanner.Repo(target.LocalID)
		if repoErr == nil {
			m.engine = syncer.NewEngine(repo, target, interval, m.onSync)
			if username != "" && password != "" {
				m.username, m.password = username, password
				m.startSync()
			}
		}
	}
	return desktop.Run(app.Config{Title: "mplat Project Syncer", Width: 1280, Height: 860, Delivery: &delivery, Web: &m.web}, ui.PageConfig{View: m.page})
}

func runWatch(root, origin, projectID, repositoryName, branches, username, password string, interval time.Duration, insecure bool) error {
	scanner, err := syncer.NewScanner(root)
	if err != nil {
		return err
	}
	repos, _, err := scanner.Scan()
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		return fmt.Errorf("没有找到本地仓库")
	}
	repo, err := scanner.Repo(repos[0].ID)
	if err != nil {
		return err
	}
	branchList := []syncer.Branch{}
	for _, name := range strings.Split(branches, ",") {
		name = strings.TrimSpace(name)
		if name != "" {
			branchList = append(branchList, syncer.Branch{Name: name, SHA: repo.Branches[name]})
		}
	}
	if len(branchList) == 0 {
		return fmt.Errorf("请使用 --branches 指定分支")
	}
	target := syncer.Target{Origin: origin, ProjectID: projectID, RepositoryName: repositoryName, Branches: branchList}
	var delivery app.Delivery
	m := &model{delivery: &delivery, root: root, origin: origin, target: target, configured: true, status: "已配置", username: username, password: password, insecure: insecure}
	m.web.OnReady = m.openWorkbench
	m.engine = syncer.NewEngine(repo, target, interval, m.onSync)
	if err := m.engine.Start(); err != nil {
		return err
	}
	return desktop.Run(app.Config{Title: "mplat Project Syncer", Width: 1280, Height: 860, Delivery: &delivery, Web: &m.web}, ui.PageConfig{View: m.page})
}

func main() {
	subcommand := "import"
	if len(os.Args) >= 2 && !strings.HasPrefix(os.Args[1], "-") {
		subcommand = os.Args[1]
	}
	flags := flag.NewFlagSet(subcommand, flag.ExitOnError)
	directory := flags.String("directory", ".", "本地项目目录")
	origin := flags.String("origin", "https://43.138.190.79", "工作台公网地址")
	username := flags.String("username", "", "工作台账号，可在窗口中填写")
	password := flags.String("password", "", "工作台密码，仅当前进程使用")
	interval := flags.Duration("interval", 5*time.Second, "自动同步检查间隔")
	projectID := flags.String("project", "", "工作台项目标识")
	repository := flags.String("repository", "", "工作台仓库名")
	branches := flags.String("branches", "", "逗号分隔的分支名")
	insecure := flags.Bool("insecure", false, "跳过 HTTPS 证书校验，仅在明确使用自签名服务时开启")
	args := os.Args[1:]
	if subcommand != "import" || len(os.Args) >= 2 && os.Args[1] == subcommand {
		args = os.Args[2:]
	}
	_ = flags.Parse(args)
	var err error
	if subcommand == "import" {
		err = runImport(*directory, *origin, *username, *password, *interval, *insecure)
	} else if subcommand == "watch" {
		err = runWatch(*directory, *origin, *projectID, *repository, *branches, *username, *password, *interval, *insecure)
	} else {
		err = fmt.Errorf("未知子命令 %s", subcommand)
	}
	if err != nil {
		log.Fatal(err)
	}
}

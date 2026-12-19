package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/kiritoko1029/mplat-project-syncer/internal/syncer"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

var version = "dev"

func init() { runtime.LockOSThread() }

type model struct {
	delivery        *app.Delivery
	application     *app.Application
	window          *app.Window
	tray            *app.StatusItem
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
	sessionToken    string
	insecure        bool
	connected       bool
	user            syncer.User
	projects        []syncer.Project
	repositories    []syncer.RepositoryInfo
	projectID       string
	repositoryName  string
	workspaceStatus string
	showSyncPanel   bool
	mu              sync.Mutex
}

func (m *model) page() {
	m.mu.Lock()
	status, last, configured, showSyncPanel := m.status, m.lastSync, m.configured, m.showSyncPanel
	m.mu.Unlock()
	ui.Column().Fill().Children(func() {
		ui.Row().Height(52).PadX(16).Gap(10).Items(ui.Center).Children(func() {
			ui.Text("mplat").FontSize(18).Bold()
			ui.Text("工作台桌面客户端").Muted()
			if ui.Button("工作台").Clicked() {
				m.showSyncPanel = false
			}
			if ui.Button("同步").Clicked() {
				m.showSyncPanel = true
			}
			if ui.Button("刷新").Clicked() && m.webView != nil {
				m.webView.Reload()
			}
			ui.Text(status).Muted()
		})
		if showSyncPanel {
			m.syncPanel(configured, status, last)
		} else {
			content := ui.Slot().Grow(1)
			if m.webView != nil {
				content.NativeView(m.webView.ID())
			}
		}
	})
}

func (m *model) syncPanel(configured bool, status, last string) {
	ui.Column().Fill().Pad(24).Gap(12).Children(func() {
		ui.Text("本地同步").FontSize(22).Bold()
		ui.Text("工作台页面保持在“工作台”标签中，本面板只负责本地目录和 Git 一致性同步。").Muted()
		ui.TextField(&m.origin, "工作台公网地址", "https://workbench.example.com")
		ui.Row().Gap(8).Children(func() {
			if ui.Button("选择本地项目目录").Clicked() {
				m.selectDirectory()
			}
			ui.Text(m.root).Muted()
		})
		if configured {
			ui.Text("已配置：" + m.target.ProjectID + " / " + m.target.RepositoryName).Bold()
		}
		ui.Text("导入连接码：" + m.code).Muted()
		ui.Row().Gap(8).Children(func() {
			if ui.Button("开始自动同步").Clicked() {
				m.startSync()
			}
			if ui.Button("立即同步").Clicked() {
				m.syncOnce()
			}
		})
		if last != "" {
			ui.Text("最近同步：" + last).Muted()
		}
		ui.Text("关闭窗口只会隐藏应用，同步任务会继续在后台运行。可从系统托盘重新打开。").Muted()
	})
}

func (m *model) openWorkbench() {
	view, err := m.web.Open(app.WebViewConfig{
		URL:       m.origin,
		Partition: "mplat-workbench",
		OnMessage: func(message string) { m.onWebMessage(message) },
		OnLoad: func(load app.WebLoad) {
			if load.Phase == app.WebLoadFinished {
				m.status = "工作台页面已加载"
				if m.webView != nil {
					m.webView.Eval(`(function(){function syncerToken(){var t=localStorage.getItem('mplat.wb.token');if(t&&window.viva){window.viva.postMessage(JSON.stringify({type:'workbench-token',token:t}));}}syncerToken();setInterval(syncerToken,2000);})();`)
				}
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

func (m *model) onWebMessage(message string) {
	var event struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}
	if json.Unmarshal([]byte(message), &event) != nil || event.Type != "workbench-token" || event.Token == "" {
		return
	}
	if m.service == nil {
		m.service = syncer.NewServiceClient(m.origin, m.insecure)
	}
	m.service.SetToken(event.Token)
	m.sessionToken = event.Token
	if m.engine != nil {
		m.engine.SetToken(event.Token)
		if err := m.engine.Start(); err != nil {
			m.updateStatus(err.Error())
		} else {
			m.updateStatus("已连接工作台会话，自动同步已启动")
		}
	} else {
		m.updateStatus("已连接工作台会话")
	}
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
		m.status = "已收到导入仓库配置，工作台网页登录后会自动同步"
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
			if m.sessionToken != "" {
				m.engine.SetToken(m.sessionToken)
				_ = m.engine.Start()
			}
			if username != "" && password != "" {
				m.username, m.password = username, password
				m.startSync()
			}
		}
	}
	return runDesktop(m, &delivery, server)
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
	if username != "" && password != "" {
		m.engine.SetCredentials(syncer.Credentials{Username: username, Password: password})
		if err := m.engine.Start(); err != nil {
			return err
		}
	}
	return runDesktop(m, &delivery, nil)
}

func runDesktop(m *model, delivery *app.Delivery, server *syncer.ProtocolServer) error {
	return app.RunApplication(func(application *app.Application) error {
		m.application = application
		resident := false
		var window *app.Window
		config := app.Config{
			Title: "mplat Project Syncer", Width: 1280, Height: 860, Delivery: delivery, Web: &m.web,
			OnCloseRequest: func(allow func()) {
				if resident && window != nil {
					window.Hide()
					return
				}
				allow()
			},
			OnClosed: func() {
				if m.engine != nil {
					m.engine.Stop()
				}
				if server != nil {
					_ = server.Close()
				}
			},
		}
		opened, err := desktop.OpenWindow(application, config, ui.PageConfig{View: m.page})
		if err != nil {
			return err
		}
		window = opened
		m.window = opened
		item, itemErr := application.AddStatusItem(app.StatusItemConfig{
			Tooltip: "mplat 工作台同步器",
			Icon:    loadStatusIcon(),
			Menu: func() []app.MenuItem {
				return []app.MenuItem{
					{Title: "打开工作台", OnSelect: func() { m.showSyncPanel = false; window.Show() }},
					{Title: "打开同步面板", OnSelect: func() { m.showSyncPanel = true; window.Show() }},
					{Title: "立即同步", OnSelect: m.syncOnce},
					{Separator: true},
					{Title: "退出程序", OnSelect: application.Quit},
				}
			},
		})
		if itemErr != nil {
			m.status = "系统托盘不可用，关闭窗口会退出程序"
			return nil
		}
		m.tray = item
		resident = true
		return nil
	})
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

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
	delivery   *app.Delivery
	server     *syncer.ProtocolServer
	scanner    *syncer.Scanner
	root       string
	origin     string
	code       string
	target     syncer.Target
	configured bool
	username   string
	password   string
	status     string
	lastSync   string
	engine     *syncer.Engine
	mu         sync.Mutex
}

func (m *model) page() {
	m.mu.Lock()
	status, last, configured := m.status, m.lastSync, m.configured
	m.mu.Unlock()
	ui.Column().Fill().Pad(24).Gap(12).Children(func() {
		ui.Text("mplat Project Syncer").FontSize(24).Bold()
		ui.Text("VivaUI 原生同步器 · " + version).Muted()
		ui.Text("工作台来源：" + m.origin)
		ui.Text("本地目录：" + m.root)
		ui.Text("导入连接码：" + m.code).Bold()
		if configured {
			ui.Text("已收到工作台仓库：" + m.target.ProjectID + " / " + m.target.RepositoryName).Bold()
		}
		ui.TextField(&m.username, "工作台用户名", "请输入工作台账号")
		ui.TextField(&m.password, "工作台密码", "密码只保存在当前进程内")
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
	})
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

func runImport(root, origin string, username, password string, interval time.Duration) error {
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
	m := &model{delivery: &delivery, server: server, scanner: scanner, root: root, origin: origin, code: server.Code(), status: "等待工作台导入"}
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
	return desktop.Run(app.Config{Title: "mplat Project Syncer", Width: 720, Height: 620, Delivery: &delivery}, ui.PageConfig{View: m.page})
}

func runWatch(root, origin, projectID, repositoryName, branches, username, password string, interval time.Duration) error {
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
	m := &model{delivery: &delivery, root: root, origin: origin, target: target, configured: true, status: "已配置", username: username, password: password}
	m.engine = syncer.NewEngine(repo, target, interval, m.onSync)
	if err := m.engine.Start(); err != nil {
		return err
	}
	return desktop.Run(app.Config{Title: "mplat Project Syncer", Width: 720, Height: 520, Delivery: &delivery}, ui.PageConfig{View: m.page})
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("用法：mplat-sync import|watch [参数]")
	}
	subcommand := os.Args[1]
	flags := flag.NewFlagSet(subcommand, flag.ExitOnError)
	directory := flags.String("directory", ".", "本地项目目录")
	origin := flags.String("origin", "http://127.0.0.1:18751", "工作台来源")
	username := flags.String("username", "", "工作台账号，可在窗口中填写")
	password := flags.String("password", "", "工作台密码，仅当前进程使用")
	interval := flags.Duration("interval", 5*time.Second, "自动同步检查间隔")
	projectID := flags.String("project", "", "工作台项目标识")
	repository := flags.String("repository", "", "工作台仓库名")
	branches := flags.String("branches", "", "逗号分隔的分支名")
	_ = flags.Parse(os.Args[2:])
	var err error
	if subcommand == "import" {
		err = runImport(*directory, *origin, *username, *password, *interval)
	} else if subcommand == "watch" {
		err = runWatch(*directory, *origin, *projectID, *repository, *branches, *username, *password, *interval)
	} else {
		err = fmt.Errorf("未知子命令 %s", subcommand)
	}
	if err != nil {
		log.Fatal(err)
	}
}

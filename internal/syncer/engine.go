package syncer

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

type Credentials struct {
	Username string
	Password string
	Token    string
}

type Status struct {
	At        time.Time
	Branch    string
	Direction Direction
	Message   string
	Err       error
}

type Engine struct {
	repo     *GitRepo
	target   Target
	interval time.Duration
	mu       sync.Mutex
	creds    Credentials
	running  bool
	stop     chan struct{}
	onStatus func(Status)
}

func NewEngine(repo *GitRepo, target Target, interval time.Duration, onStatus func(Status)) *Engine {
	if interval < time.Second {
		interval = 5 * time.Second
	}
	return &Engine{repo: repo, target: target, interval: interval, onStatus: onStatus}
}

func (e *Engine) SetCredentials(creds Credentials) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.creds = creds
}

func (e *Engine) SetToken(token string) {
	e.mu.Lock()
	e.creds.Token = token
	e.mu.Unlock()
}

func (e *Engine) Start() error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return nil
	}
	if e.creds.Token == "" && (e.creds.Username == "" || e.creds.Password == "") {
		e.mu.Unlock()
		return errors.New("请输入工作台账号和密码")
	}
	e.running = true
	e.stop = make(chan struct{})
	stop := e.stop
	e.mu.Unlock()
	go func() {
		e.SyncOnce()
		ticker := time.NewTicker(e.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				e.SyncOnce()
			case <-stop:
				return
			}
		}
	}()
	return nil
}

func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		close(e.stop)
		e.running = false
	}
}

func (e *Engine) SyncOnce() {
	e.mu.Lock()
	creds := e.creds
	target := e.target
	e.mu.Unlock()
	if creds.Token == "" && (creds.Username == "" || creds.Password == "") {
		return
	}
	if err := e.repo.refreshRefs(); err != nil {
		e.report(Status{At: time.Now(), Message: "读取本地分支失败", Err: err})
		return
	}
	for _, branch := range target.Branches {
		direction, message, err := e.repo.syncBranch(target.RemoteURL(), branch.Name, creds.Username, creds.Password, creds.Token)
		e.report(Status{At: time.Now(), Branch: branch.Name, Direction: direction, Message: message, Err: err})
		if err != nil || direction == DirectionConflict || direction == DirectionBlocked {
			return
		}
	}
}

func (e *Engine) report(status Status) {
	if status.Err != nil {
		status.Message = fmt.Sprintf("%s：%v", status.Message, status.Err)
	}
	if e.onStatus != nil {
		e.onStatus(status)
	}
}

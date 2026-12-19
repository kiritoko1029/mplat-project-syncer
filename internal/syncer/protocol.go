package syncer

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
)

type ProtocolServer struct {
	httpServer  *http.Server
	listener    net.Listener
	Origin      string
	Pair        string
	Scanner     *Scanner
	OnConfigure func(Target)
	mu          sync.Mutex
}

func NewProtocolServer(origin string, scanner *Scanner) (*ProtocolServer, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	pair := make([]byte, 24)
	if _, err := rand.Read(pair); err != nil {
		listener.Close()
		return nil, err
	}
	server := &ProtocolServer{Origin: strings.TrimRight(origin, "/"), Pair: hex.EncodeToString(pair), Scanner: scanner, listener: listener}
	server.httpServer = &http.Server{Handler: server.handler()}
	return server, nil
}

func (s *ProtocolServer) Code() string {
	return fmt.Sprintf("%d.%s", s.listener.Addr().(*net.TCPAddr).Port, s.Pair)
}

func (s *ProtocolServer) Serve() error { return s.httpServer.Serve(s.listener) }
func (s *ProtocolServer) Close() error { return s.httpServer.Close() }

func (s *ProtocolServer) SetOrigin(origin string) {
	s.mu.Lock()
	s.Origin = strings.TrimRight(origin, "/")
	s.mu.Unlock()
}

func (s *ProtocolServer) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			if s.valid(r) {
				s.cors(w)
				w.WriteHeader(http.StatusNoContent)
			} else {
				w.WriteHeader(http.StatusForbidden)
			}
			return
		}
		if r.Method != http.MethodPost || !s.valid(r) || r.Header.Get("X-Workbench-Pair") != s.Pair {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "本机连接码或工作台来源不符"})
			return
		}
		if err := r.ParseForm(); err != nil {
			_ = err
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 65537))
		if err != nil || len(body) > 65536 {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "本机请求格式无效"})
			return
		}
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "本机请求 JSON 无效"})
			return
		}
		value, processErr := s.process(r.URL.Path, payload)
		if processErr != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": processErr.Error()})
			return
		}
		if raw, ok := value.([]byte); ok {
			s.cors(w)
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(raw)
			return
		}
		s.writeJSON(w, http.StatusOK, value)
	})
}

func (s *ProtocolServer) valid(r *http.Request) bool {
	s.mu.Lock()
	origin := s.Origin
	s.mu.Unlock()
	return strings.HasPrefix(r.Host, "127.0.0.1:") &&
		r.Header.Get("Origin") == origin &&
		map[string]bool{"/scan": true, "/inspect": true, "/pack": true, "/configure": true, "/finish": true}[r.URL.Path]
}

func (s *ProtocolServer) cors(w http.ResponseWriter) {
	s.mu.Lock()
	origin := s.Origin
	s.mu.Unlock()
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Workbench-Pair")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	w.Header().Set("Cache-Control", "no-store")
}

func (s *ProtocolServer) writeJSON(w http.ResponseWriter, status int, value any) {
	s.cors(w)
	raw, _ := json.Marshal(value)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func (s *ProtocolServer) process(path string, payload map[string]any) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch path {
	case "/scan":
		if len(payload) != 0 {
			return nil, errors.New("只能在本机目录扫描")
		}
		repos, skipped, err := s.Scanner.Scan()
		return map[string]any{"repositories": repos, "skipped": skipped, "supportsFinish": false}, err
	case "/inspect":
		id, err := stringField(payload, "id")
		if err != nil {
			return nil, err
		}
		branch, err := branchFromPayload(payload)
		if err != nil {
			return nil, err
		}
		return s.Scanner.Inspect(id, branch)
	case "/pack":
		id, err := stringField(payload, "id")
		if err != nil {
			return nil, err
		}
		repo, err := s.Scanner.Repo(id)
		if err != nil {
			return nil, err
		}
		rows, err := branchesFromPayload(payload)
		if err != nil {
			return nil, err
		}
		return pack(repo, rows)
	case "/configure":
		var target Target
		raw, _ := json.Marshal(payload)
		if err := json.Unmarshal(raw, &target); err != nil {
			return nil, err
		}
		if target.ProjectID == "" || target.LocalID == "" || target.RepositoryName == "" || len(target.Branches) == 0 {
			return nil, errors.New("同步目标不完整")
		}
		if s.OnConfigure != nil {
			s.OnConfigure(target)
		}
		return map[string]any{"configured": true, "watching": false}, nil
	case "/finish":
		return map[string]any{"finished": false, "watching": true}, nil
	default:
		return nil, errors.New("本机操作不存在")
	}
}

func stringField(payload map[string]any, key string) (string, error) {
	value, ok := payload[key].(string)
	if !ok || value == "" {
		return "", fmt.Errorf("字段 %s 无效", key)
	}
	return value, nil
}

func branchFromPayload(payload map[string]any) (Branch, error) {
	raw, ok := payload["sha"].(string)
	if !ok {
		return Branch{}, errors.New("分支提交无效")
	}
	name, ok := payload["branch"].(string)
	if !ok || name == "" {
		return Branch{}, errors.New("分支名称无效")
	}
	return Branch{Name: name, SHA: raw}, nil
}

func branchesFromPayload(payload map[string]any) ([]Branch, error) {
	items, ok := payload["changes"].([]any)
	if !ok || len(items) == 0 {
		return nil, errors.New("请选择至少一个分支")
	}
	branches := make([]Branch, 0, len(items))
	for _, item := range items {
		row, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("分支格式无效")
		}
		name, _ := row["branch"].(string)
		sha, _ := row["sha"].(string)
		previous, _ := row["previous"].(string)
		branches = append(branches, Branch{Name: name, SHA: sha, Previous: previous})
	}
	return branches, nil
}

func pack(repo *GitRepo, branches []Branch) ([]byte, error) {
	if err := repo.refreshRefs(); err != nil {
		return nil, err
	}
	args := []string{"pack-objects", "--stdout", "--revs", "--no-reuse-delta"}
	var revisions []string
	for _, row := range branches {
		if repo.Branches[row.Name] != row.SHA {
			return nil, errors.New("本地分支已变化，请重新扫描")
		}
		if row.Previous == row.SHA {
			continue
		}
		revisions = append(revisions, row.SHA)
		if row.Previous != "" {
			if !repo.isAncestor(row.Previous, row.SHA) {
				return nil, errors.New("目标提交与本地历史分叉")
			}
			revisions = append(revisions, "^"+row.Previous)
		}
	}
	if len(revisions) == 0 {
		return []byte{}, nil
	}
	input := strings.Join(revisions, "\n") + "\n"
	commandArgs := []string{"-C", repo.Folder}
	commandArgs = append(commandArgs, args...)
	cmd := exec.Command("git", commandArgs...)
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	if len(out) > 128*1024*1024 {
		return nil, errors.New("本次同步对象超过 128 MiB")
	}
	return out, nil
}

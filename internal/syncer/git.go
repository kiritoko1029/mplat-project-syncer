package syncer

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var shaPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

type GitRepo struct {
	Folder   string
	ID       string
	Name     string
	Root     string
	Branches map[string]string
	Current  string
}

func NewGitRepo(root, folder, id string) (*GitRepo, error) {
	metadata := filepath.Join(folder, ".git")
	info, err := os.Stat(metadata)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("不是独立 Git 工作副本：%s", folder)
	}
	if resolved, err := filepath.EvalSymlinks(metadata); err != nil || resolved != metadata {
		return nil, fmt.Errorf("不支持链接 Git 目录：%s", folder)
	}
	r := &GitRepo{Folder: folder, ID: id, Name: filepath.Base(folder), Root: root}
	if err := r.refreshRefs(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *GitRepo) refreshRefs() error {
	out, err := r.run("for-each-ref", "--format=%(refname:short)%00%(objectname)", "refs/heads")
	if err != nil {
		return err
	}
	r.Branches = map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Split(line, "\x00")
		if len(parts) != 2 || !shaPattern.MatchString(parts[1]) {
			continue
		}
		r.Branches[parts[0]] = parts[1]
	}
	out, err = r.run("symbolic-ref", "--short", "HEAD")
	if err == nil {
		r.Current = strings.TrimSpace(string(out))
	}
	if len(r.Branches) == 0 {
		return errors.New("本地仓库没有可用分支")
	}
	return nil
}

func (r *GitRepo) Summary() Repository {
	dirty := 0
	if out, err := r.run("status", "--porcelain=v1", "-z", "--ignore-submodules=all", "--untracked-files=normal"); err == nil {
		for _, entry := range bytes.Split(out, []byte{0}) {
			if len(entry) > 0 {
				dirty++
			}
		}
	}
	branches := make([]Branch, 0, len(r.Branches))
	for name, sha := range r.Branches {
		branches = append(branches, Branch{Name: name, SHA: sha})
	}
	// Stable ordering makes the UI and tests deterministic.
	for i := 1; i < len(branches); i++ {
		for j := i; j > 0 && branches[j].Name < branches[j-1].Name; j-- {
			branches[j], branches[j-1] = branches[j-1], branches[j]
		}
	}
	return Repository{ID: r.ID, Name: r.Name, Directory: relativeOrDot(r.Root, r.Folder), Current: r.Current, Dirty: &dirty, Branches: branches}
}

func (r *GitRepo) run(args ...string) ([]byte, error) {
	commandArgs := []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-C", r.Folder}
	commandArgs = append(commandArgs, args...)
	cmd := exec.Command("git", commandArgs...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_NO_REPLACE_OBJECTS=1",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return nil, errors.New(message)
	}
	return out, nil
}

func relativeOrDot(root, folder string) string {
	rel, err := filepath.Rel(root, folder)
	if err != nil || rel == "." {
		return "."
	}
	return filepath.ToSlash(rel)
}

func authHeader(username, password, token string) string {
	if token != "" {
		return "Bearer " + token
	}
	value := username + ":" + password
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(value))
}

func (r *GitRepo) authenticated(args []string, username, password, token string) ([]byte, error) {
	commandArgs := []string{"-c", "http.extraHeader=Authorization: " + authHeader(username, password, token)}
	commandArgs = append(commandArgs, "-C", r.Folder)
	commandArgs = append(commandArgs, args...)
	cmd := exec.Command("git", commandArgs...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return nil, errors.New(message)
	}
	return out, nil
}

func (r *GitRepo) syncBranch(remoteURL, branch, username, password, token string) (Direction, string, error) {
	ref := "refs/remotes/workbench/" + branch
	if _, err := r.authenticated([]string{"fetch", "--no-tags", remoteURL, "refs/heads/" + branch + ":" + ref}, username, password, token); err != nil {
		return DirectionBlocked, "工作台 Git 拉取失败", err
	}
	local, err := r.revParse("refs/heads/" + branch)
	if err != nil {
		return DirectionBlocked, "本地分支不存在", err
	}
	remote, err := r.revParse(ref)
	if err != nil {
		return DirectionBlocked, "工作台分支不存在", err
	}
	dirty := r.isDirty()
	remoteAncestor := r.isAncestor(remote, local)
	localAncestor := r.isAncestor(local, remote)
	direction, message := ResolveDirection(local, remote, remoteAncestor, localAncestor, dirty)
	switch direction {
	case DirectionEqual:
		return direction, message, nil
	case DirectionPush:
		if _, err := r.authenticated([]string{"push", "--no-verify", remoteURL, "refs/heads/" + branch + ":refs/heads/" + branch}, username, password, token); err != nil {
			return direction, "本地领先，但工作台拒绝了快进推送", err
		}
		return direction, "本地提交已快进同步到工作台", nil
	case DirectionFastForward:
		if branch == r.Current {
			if _, err := r.run("merge", "--ff-only", ref); err != nil {
				return direction, "工作区快进失败", err
			}
		} else if _, err := r.run("update-ref", "refs/heads/"+branch, remote); err != nil {
			return direction, "本地分支快进失败", err
		}
		return direction, "工作台提交已快进同步到本地", nil
	default:
		return direction, message, nil
	}
}

func (r *GitRepo) revParse(ref string) (string, error) {
	out, err := r.run("rev-parse", ref)
	return strings.TrimSpace(string(out)), err
}

func (r *GitRepo) isAncestor(ancestor, descendant string) bool {
	_, err := r.run("merge-base", "--is-ancestor", ancestor, descendant)
	return err == nil
}

func (r *GitRepo) isDirty() bool {
	out, err := r.run("status", "--porcelain=v1", "--ignore-submodules=all", "--untracked-files=normal")
	return err != nil || len(bytes.TrimSpace(out)) != 0
}

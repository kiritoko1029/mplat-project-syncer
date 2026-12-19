package syncer

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"strings"
)

var skipFolders = map[string]bool{
	"node_modules": true, "target": true, "dist": true, "build": true,
	"vendor": true, "__pycache__": true,
}

type Scanner struct {
	Root  string
	Repos map[string]*GitRepo
}

func NewScanner(root string) (*Scanner, error) {
	resolved, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		return nil, errors.New("同步目录不存在或不是目录")
	}
	return &Scanner{Root: resolved, Repos: map[string]*GitRepo{}}, nil
}

func (s *Scanner) Scan() ([]Repository, []string, error) {
	s.Repos = map[string]*GitRepo{}
	var found []Repository
	var skipped []string
	err := filepath.WalkDir(s.Root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if path != s.Root && skipFolders[entry.Name()] {
			return filepath.SkipDir
		}
		if path == s.Root || entry.Name() != ".git" {
			if _, statErr := os.Stat(filepath.Join(path, ".git")); statErr == nil {
				id := fmt.Sprintf("repo-%d", len(s.Repos)+1)
				repo, repoErr := NewGitRepo(s.Root, path, id)
				if repoErr != nil {
					if rel, relErr := filepath.Rel(s.Root, path); relErr == nil {
						skipped = append(skipped, filepath.ToSlash(rel))
					}
					return filepath.SkipDir
				}
				s.Repos[id] = repo
				found = append(found, repo.Summary())
				return filepath.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(found) == 0 {
		return nil, skipped, errors.New("没有发现包含 .git 的本地仓库")
	}
	return found, skipped, nil
}

func (s *Scanner) Repo(id string) (*GitRepo, error) {
	repo := s.Repos[id]
	if repo == nil {
		return nil, errors.New("本地仓库不存在，请重新扫描")
	}
	if err := repo.refreshRefs(); err != nil {
		return nil, err
	}
	return repo, nil
}

func (s *Scanner) Inspect(id string, branch Branch) (map[string]any, error) {
	repo, err := s.Repo(id)
	if err != nil {
		return nil, err
	}
	if repo.Branches[branch.Name] != branch.SHA {
		return nil, errors.New("本地分支已变化，请重新扫描")
	}
	out, err := repo.run("ls-tree", "-r", "-z", branch.SHA)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, record := range bytes.Split(out, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		parts := bytes.SplitN(record, []byte{9}, 2)
		if len(parts) != 2 {
			continue
		}
		meta := strings.Fields(string(parts[0]))
		if len(meta) == 3 && meta[1] == "blob" && strings.HasPrefix(meta[0], "100") {
			files[string(parts[1])] = meta[2]
		}
	}
	modules := []Module{}
	for path, object := range files {
		base := pathpkg.Base(path)
		if base != "package.json" && base != "pom.xml" {
			continue
		}
		if containsSkipped(path) {
			continue
		}
		raw, readErr := repo.run("cat-file", "blob", object)
		if readErr != nil {
			continue
		}
		module, parseErr := moduleFromManifest(path, raw)
		if parseErr == nil {
			modules = append(modules, module)
		}
	}
	docs := []string{}
	for path := range files {
		if strings.HasSuffix(strings.ToLower(path), ".md") && (strings.HasPrefix(strings.ToLower(filepath.Base(path)), "readme") || strings.Contains("/"+path, "/docs/")) {
			docs = append(docs, path)
		}
	}
	if len(modules) == 0 {
		modules = append(modules, Module{Path: ".", Kind: "other", Tool: "other", Runtime: "other", Target: "none"})
	}
	return map[string]any{"modules": modules, "docs": docs, "warnings": []string{}, "files": len(files)}, nil
}

func containsSkipped(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if skipFolders[part] {
			return true
		}
	}
	return false
}

func moduleFromManifest(path string, raw []byte) (Module, error) {
	folder := pathpkg.Dir(path)
	if folder == "." {
		folder = "."
	}
	if filepath.Base(path) == "package.json" {
		var data struct {
			Name            string            `json:"name"`
			Private         bool              `json:"private"`
			PackageManager  string            `json:"packageManager"`
			Dependencies    map[string]string `json:"dependencies"`
			DevDependencies map[string]string `json:"devDependencies"`
			Scripts         map[string]string `json:"scripts"`
		}
		if err := json.Unmarshal(raw, &data); err != nil {
			return Module{}, err
		}
		tool, version := packageTool(data.PackageManager)
		kind := "web"
		target := "download"
		if !data.Private && len(data.Name) > 0 {
			kind, target = "npm", "npm"
		}
		return Module{Path: folder, Descriptor: path, Kind: kind, Framework: "Node.js", Tool: tool, ToolVersion: version, Runtime: "node", Install: tool + " install", Test: script(data.Scripts, "test", tool), Build: script(data.Scripts, "build", tool), Output: "dist", Coordinate: data.Name, Target: target}, nil
	}
	var pom struct {
		Packaging  string `xml:"packaging"`
		GroupID    string `xml:"groupId"`
		ArtifactID string `xml:"artifactId"`
		Version    string `xml:"version"`
	}
	if err := xml.Unmarshal(raw, &pom); err != nil {
		return Module{}, err
	}
	kind := "maven"
	target := "maven"
	framework := "Maven"
	if bytes.Contains(raw, []byte("spring-boot")) {
		kind, target, framework = "server", "download", "Spring Boot"
	}
	if pom.Packaging == "pom" {
		kind, target = "aggregate", "none"
	}
	return Module{Path: folder, Descriptor: path, Kind: kind, Framework: framework, Tool: "maven", Runtime: "java", Install: "mvn -B dependency:go-offline", Test: "mvn -B test", Build: "mvn -B package -DskipTests", Output: "target/*.jar", Coordinate: strings.Trim(strings.Join([]string{pom.GroupID, pom.ArtifactID, pom.Version}, ":"), ":"), Target: target}, nil
}

func packageTool(value string) (string, string) {
	parts := strings.SplitN(value, "@", 2)
	if parts[0] == "pnpm" || parts[0] == "yarn" || parts[0] == "npm" {
		if len(parts) == 2 {
			return parts[0], parts[1]
		}
		return parts[0], ""
	}
	return "npm", ""
}

func script(scripts map[string]string, name, tool string) string {
	if _, ok := scripts[name]; !ok {
		return ""
	}
	return tool + " run " + name
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,120}$`)

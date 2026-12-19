package syncer

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type ServiceClient struct {
	origin string
	token  string
	http   *http.Client
}

type User struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Arch string `json:"arch"`
}

type RepositoryInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	CanPush bool   `json:"canPush"`
	Owner   string `json:"owner"`
}

type Bootstrap struct {
	User     User      `json:"user"`
	Projects []Project `json:"projects"`
}

type WorkspaceSummary struct {
	Runs   []map[string]any `json:"runs"`
	Issues []map[string]any `json:"issues"`
	Fixes  []map[string]any `json:"fixes"`
}

func NewServiceClient(origin string, insecure bool) *ServiceClient {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure} // explicit --insecure only
	return &ServiceClient{origin: strings.TrimRight(origin, "/"), http: &http.Client{Timeout: 20 * time.Second, Transport: transport}}
}

func (c *ServiceClient) Origin() string { return c.origin }

func (c *ServiceClient) SetToken(token string) { c.token = strings.TrimSpace(token) }

func (c *ServiceClient) Login(username, password string) (User, error) {
	var result struct {
		Token string `json:"token"`
		User  User   `json:"user"`
	}
	if err := c.post("/api/auth/login", map[string]string{"username": username, "password": password}, &result, false); err != nil {
		return User{}, err
	}
	if result.Token == "" {
		return User{}, errors.New("工作台登录没有返回会话令牌")
	}
	c.token = result.Token
	return result.User, nil
}

func (c *ServiceClient) Bootstrap() (Bootstrap, error) {
	var result Bootstrap
	err := c.request(http.MethodGet, "/api/bootstrap", nil, &result)
	return result, err
}

func (c *ServiceClient) Repositories(projectID string) ([]RepositoryInfo, error) {
	var result struct {
		Repositories []RepositoryInfo `json:"repositories"`
	}
	path := "/api/repositories?project=" + url.QueryEscape(projectID)
	if err := c.request(http.MethodGet, path, nil, &result); err != nil {
		return nil, err
	}
	return result.Repositories, nil
}

func (c *ServiceClient) Workspace(projectID string) (WorkspaceSummary, error) {
	var result WorkspaceSummary
	path := "/api/workspace?project=" + url.QueryEscape(projectID)
	err := c.request(http.MethodGet, path, nil, &result)
	return result, err
}

func (c *ServiceClient) request(method, path string, body io.Reader, target any) error {
	request, err := http.NewRequest(method, c.origin+path, body)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		var message struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &message)
		if message.Error == "" {
			message.Error = strings.TrimSpace(string(data))
		}
		return fmt.Errorf("工作台请求失败 HTTP %d：%s", response.StatusCode, message.Error)
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		return fmt.Errorf("工作台响应解析失败：%w", err)
	}
	return nil
}

func (c *ServiceClient) post(path string, value any, target any, authenticated bool) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	request, err := http.NewRequest(http.MethodPost, c.origin+path, strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if authenticated && c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("工作台登录失败 HTTP %d：%s", response.StatusCode, strings.TrimSpace(string(data)))
	}
	return json.NewDecoder(response.Body).Decode(target)
}

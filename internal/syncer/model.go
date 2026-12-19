package syncer

// Branch is the small, stable branch contract shared with the Workbench import UI.
type Branch struct {
	Name     string `json:"name"`
	SHA      string `json:"sha"`
	Previous string `json:"previous"`
	Checked  bool   `json:"checked"`
}

// Repository is the local repository summary returned by the import protocol.
type Repository struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Directory string   `json:"directory"`
	Current   string   `json:"current"`
	Dirty     *int     `json:"dirty"`
	Branches  []Branch `json:"branches"`
}

// Module matches the inert module configuration accepted by Workbench.
type Module struct {
	Path           string `json:"path"`
	Descriptor     string `json:"descriptor"`
	Kind           string `json:"kind"`
	Framework      string `json:"framework"`
	Tool           string `json:"tool"`
	ToolVersion    string `json:"toolVersion"`
	Runtime        string `json:"runtime"`
	RuntimeVersion string `json:"runtimeVersion"`
	Install        string `json:"install"`
	Test           string `json:"test"`
	Build          string `json:"build"`
	Output         string `json:"output"`
	Coordinate     string `json:"coordinate"`
	Target         string `json:"target"`
}

// Change is the module and branch manifest sent to Workbench.
type Change struct {
	Branch   string   `json:"branch"`
	SHA      string   `json:"sha"`
	Previous string   `json:"previous"`
	Revision string   `json:"revision"`
	Modules  []Module `json:"modules"`
	Docs     []string `json:"docs"`
}

// Target identifies the Workbench repository that receives the local history.
type Target struct {
	Origin         string   `json:"origin"`
	ProjectID      string   `json:"projectId"`
	LocalID        string   `json:"localId"`
	RepositoryID   string   `json:"repositoryId"`
	RepositoryName string   `json:"repositoryName"`
	Branches       []Branch `json:"branches"`
}

func (t Target) RemoteURL() string {
	return trimSlash(t.Origin) + "/git/" + t.ProjectID + "/" + t.RepositoryName + ".git"
}

func trimSlash(value string) string {
	for len(value) > 0 && value[len(value)-1] == '/' {
		value = value[:len(value)-1]
	}
	return value
}

// Direction is the safe action for one local and remote branch.
type Direction string

const (
	DirectionEqual       Direction = "equal"
	DirectionPush        Direction = "push"
	DirectionFastForward Direction = "fast-forward"
	DirectionConflict    Direction = "conflict"
	DirectionBlocked     Direction = "blocked"
)

// ResolveDirection deliberately takes ancestry as inputs so the policy is easy to test
// without a Git repository. No direction ever permits a force push or a reset over dirty files.
func ResolveDirection(local, remote string, remoteIsAncestor, localIsAncestor, dirty bool) (Direction, string) {
	if local == "" || remote == "" {
		return DirectionBlocked, "缺少本地或工作台分支提交"
	}
	if local == remote {
		return DirectionEqual, "本地与工作台已一致"
	}
	if remoteIsAncestor {
		return DirectionPush, "本地提交领先工作台，将执行快进推送"
	}
	if localIsAncestor {
		if dirty {
			return DirectionConflict, "工作区有未提交修改，不能自动快进到工作台版本"
		}
		return DirectionFastForward, "工作台提交领先本地，将执行快进更新"
	}
	return DirectionConflict, "本地与工作台历史分叉，已停止自动覆盖"
}

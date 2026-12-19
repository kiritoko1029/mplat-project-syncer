package syncer

import "testing"

func TestResolveDirection(t *testing.T) {
	tests := []struct {
		name                                 string
		local, remote                        string
		remoteAncestor, localAncestor, dirty bool
		want                                 Direction
	}{
		{name: "equal", local: "a", remote: "a", want: DirectionEqual},
		{name: "push", local: "b", remote: "a", remoteAncestor: true, want: DirectionPush},
		{name: "fast-forward", local: "a", remote: "b", localAncestor: true, want: DirectionFastForward},
		{name: "dirty fast-forward blocked", local: "a", remote: "b", localAncestor: true, dirty: true, want: DirectionConflict},
		{name: "diverged", local: "b", remote: "c", want: DirectionConflict},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want, _ := ResolveDirection(test.local, test.remote, test.remoteAncestor, test.localAncestor, test.dirty)
			if want != test.want {
				t.Fatalf("direction = %q, want %q", want, test.want)
			}
		})
	}
}

package valjean

import (
	"runtime/debug"
	"testing"
)

func TestDescribeBuild(t *testing.T) {
	set := func(pairs ...string) (list []debug.BuildSetting) {
		for i := 0; i < len(pairs); i += 2 {
			list = append(list, debug.BuildSetting{Key: pairs[i], Value: pairs[i+1]})
		}
		return list
	}
	// Midday, so that the date is the same in most time zones.
	commit := []string{"vcs.revision", "2370543aaaabbbb", "vcs.time", "2026-12-31T12:00:00Z"}
	for _, tt := range []struct {
		info debug.BuildInfo
		want string
	}{
		{debug.BuildInfo{Settings: set(append(commit, "vcs.modified", "false")...)}, "dev (2370543, 2026-12-31)"},
		{debug.BuildInfo{Settings: set(append(commit, "vcs.modified", "true")...)}, "dev (2370543, 2026-12-31, with changes since)"},
		{debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, "v1.2.3"},
		{debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "dev"},
	} {
		got := describeBuild(&tt.info)
		if got != tt.want {
			t.Errorf("describeBuild() = %q, want %q", got, tt.want)
		}
	}
}

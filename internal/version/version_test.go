package version

import (
	"encoding/json"
	"runtime"
	"runtime/debug"
	"testing"
)

func TestText(t *testing.T) {
	system := runtime.Version() + ", " + runtime.GOOS + "/" + runtime.GOARCH
	build := func(version string, settings ...debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}, Settings: settings}
	}
	commit := debug.BuildSetting{Key: "vcs.revision", Value: "9d1721373fc7aa0011223344556677889900aabb"}
	for name, c := range map[string]struct {
		build   *debug.BuildInfo
		release string
		want    string
	}{
		"installed with a version":   {build("v1.2.3"), "", "tool v1.2.3, " + system},
		"built from a tag":           {build("v1.2.3", commit), "", "tool v1.2.3, commit 9d17213, " + system},
		"built from a commit":        {build("v0.0.0-20261225000555-9d1721373fc7", commit), "", "tool v0.0.0-20261225000555-9d1721373fc7, commit 9d17213, " + system},
		"with a change":              {build("(devel)", commit, debug.BuildSetting{Key: "vcs.modified", Value: "true"}), "", "tool devel, commit 9d17213, " + system + ", modified"},
		"without a change":           {build("(devel)", commit, debug.BuildSetting{Key: "vcs.modified", Value: "false"}), "", "tool devel, commit 9d17213, " + system},
		"no version":                 {build(""), "", "tool devel, " + system},
		"no information":             {nil, "", "tool devel, " + system},
		"a release from a checkout":  {build("v0.0.0-20261225000555-9d1721373fc7", commit), "1.2.3", "tool v1.2.3, commit 9d17213, " + system},
		"a release after go install": {build("v0.0.0-20261225000555-9d1721373fc7"), "1.2.3", "tool v1.2.3, commit 9d17213, " + system},
		"a release, no information":  {nil, "1.2.3", "tool v1.2.3, " + system},
	} {
		if got := from("tool", c.release, c.build).Text(); got != c.want+"\n" {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestJSON(t *testing.T) {
	raw, err := json.Marshal(from("tool", "", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}, Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "9d17213"}, {Key: "vcs.time", Value: "2026-12-25T00:05:55Z"}}}))
	want := `{"version":"v1.2.3","commit":"9d17213","time":"2026-12-25T00:05:55Z","modified":false,"go":"` + runtime.Version() + `","os":"` + runtime.GOOS + `","arch":"` + runtime.GOARCH + `"}`
	if err != nil || string(raw) != want {
		t.Errorf("%s %v, want %s", raw, err, want)
	}
}

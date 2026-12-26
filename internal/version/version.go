// Package version says which build of a program runs.
package version

import (
	"fmt"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
)

// Info is the build of a program.
type Info struct {
	// Version is the release that the source belongs to, or the version of the module when the program names no
	// release, or "devel". A build between two releases has the last one, and the commit says which build it is.
	Version string `json:"version"`
	// Commit and Time are left out when the program was not built from a repository. "go install" of a
	// version is such a build.
	Commit   string `json:"commit,omitempty"`
	Time     string `json:"time,omitempty"`
	Modified bool   `json:"modified"`
	Go       string `json:"go"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`

	program string
}

// "go install" of a commit has no other place for it than the version that Go makes.
var commitVersion = regexp.MustCompile(`[-.]\d{14}-([0-9a-f]{12})$`)

// Read returns the build of the running program. release is its version without the v, or empty.
func Read(program, release string) *Info {
	b, _ := debug.ReadBuildInfo()
	return from(program, release, b)
}

func from(program, release string, b *debug.BuildInfo) *Info {
	i := &Info{Version: "devel", Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, program: program}
	if release != "" {
		i.Version = "v" + release
	}
	if b == nil {
		return i
	}
	if release != "" {
		if made := commitVersion.FindStringSubmatch(b.Main.Version); made != nil {
			i.Commit = made[1]
		}
	} else if v := b.Main.Version; v != "" && v != "(devel)" {
		i.Version = v
	}
	for _, s := range b.Settings {
		switch s.Key {
		case "vcs.revision":
			i.Commit = s.Value
		case "vcs.time":
			i.Time = s.Value
		case "vcs.modified":
			i.Modified = s.Value == "true"
		}
	}
	return i
}

// Text returns one line, such as "notes v0.0.1, commit 9d17213, go1.27, darwin/arm64".
func (i *Info) Text() string {
	parts := []string{i.program + " " + i.Version}
	if i.Commit != "" {
		parts = append(parts, fmt.Sprintf("commit %.7s", i.Commit))
	}
	parts = append(parts, i.Go, i.OS+"/"+i.Arch)
	if i.Modified {
		parts = append(parts, "modified")
	}
	return strings.Join(parts, ", ") + "\n"
}

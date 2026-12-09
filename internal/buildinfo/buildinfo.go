// Package buildinfo says which build of liar is running.
package buildinfo

import (
	"runtime/debug"
	"strings"
)

// version is set by the release build, with
// -ldflags "-X github.com/ph-s/liar/internal/buildinfo.version=v1.2.3". A release is built from
// a tree that holds files the build wrote (the third-party licences), and the Go toolchain
// would stamp such a tree with a pseudo-version, not the tag. Every other build leaves it
// empty and reads the embedded build info.
var version string

// Version returns the version of the build: the release's tag for a release binary, else
// what the Go toolchain embedded. `go install ...@v1.2.3` embeds the tag. A build in a git
// checkout embeds the tag at HEAD, or a pseudo-version that carries the revision, and the
// revision and whether the tree was modified are added where the version does not already
// say them.
//
// A build with no VCS stamp reports "(devel)" with no revision. This happens
// with go test by default, with -buildvcs=false, and in a tree that is not a
// git checkout. That is honest, not broken, because no revision was recorded.
func Version() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return describe(info)
}

// describe is Version for the given build info.
func describe(info *debug.BuildInfo) string {
	v := info.Main.Version
	if v == "" {
		v = "unknown"
	}

	var revision string
	modified := false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if revision == "" {
		return v
	}
	if len(revision) > 12 {
		revision = revision[:12]
	}
	// A pseudo-version (v0.0.0-20261209120000-abcdef123456, with +dirty for a modified tree)
	// already ends in the revision and says whether the tree was modified.
	if strings.Contains(v, "-"+revision) {
		return v
	}
	if modified {
		return v + " " + revision + " (modified)"
	}
	return v + " " + revision
}

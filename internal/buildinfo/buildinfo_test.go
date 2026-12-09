package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestVersionIsNeverEmpty(t *testing.T) {
	t.Parallel()
	// go test stamps no VCS revision unless it runs with -buildvcs=true. So the
	// exact string depends on the build. That Version always returns something
	// does not.
	if v := Version(); v == "" {
		t.Fatal("Version() returned an empty string")
	}
}

func TestDescribe(t *testing.T) {
	t.Parallel()
	const rev = "0123456789abcdef0123456789abcdef01234567"
	vcs := func(modified string) []debug.BuildSetting {
		return []debug.BuildSetting{
			{Key: "vcs", Value: "git"},
			{Key: "vcs.revision", Value: rev},
			{Key: "vcs.modified", Value: modified},
		}
	}
	tests := []struct {
		name     string
		version  string
		settings []debug.BuildSetting
		want     string
	}{
		{"go install of a tag", "v0.1.2", nil, "v0.1.2"},
		{"no vcs stamp", "(devel)", nil, "(devel)"},
		{"no version at all", "", nil, "unknown"},
		{"a checkout at a tag", "v0.1.2", vcs("false"), "v0.1.2 0123456789ab"},
		{"a modified checkout at a tag", "v0.1.2", vcs("true"), "v0.1.2 0123456789ab (modified)"},
		{"a devel build with a revision", "(devel)", vcs("false"), "(devel) 0123456789ab"},
		{"a pseudo-version", "v0.1.3-0.20261209120000-0123456789ab", vcs("false"), "v0.1.3-0.20261209120000-0123456789ab"},
		{"a modified pseudo-version", "v0.0.0-20261209120000-0123456789ab+dirty", vcs("true"), "v0.0.0-20261209120000-0123456789ab+dirty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			info := &debug.BuildInfo{Main: debug.Module{Path: "github.com/ph-s/liar", Version: tt.version}, Settings: tt.settings}
			if got := describe(info); got != tt.want {
				t.Errorf("describe() = %q, want %q", got, tt.want)
			}
		})
	}
}

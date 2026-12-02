package foundation

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// TestVersion_MatchesLatestGitTag ensures that the Version constant in version.go
// matches the latest Git tag (or its next patch bump prior to tagging).
func TestVersion_MatchesLatestGitTag(t *testing.T) {
	cmd := exec.Command("git", "describe", "--tags", "--abbrev=0")
	out, err := cmd.Output()
	if err != nil {
		t.Skip("Skipping git tag validation (not a git checkout or no tags present)")
		return
	}

	latestTag := strings.TrimSpace(string(out))
	if latestTag == "" {
		t.Skip("No git tags found to compare")
		return
	}

	nextPatch := nextPatchTag(latestTag)
	if Version != latestTag && (nextPatch == "" || Version != nextPatch) {
		t.Fatalf("Version mismatch: foundation.Version is %q, expected %q (or %q pre-tag). Update framework/foundation/version.go.", Version, latestTag, nextPatch)
	}
}

func nextPatchTag(tag string) string {
	trimmed := strings.TrimPrefix(tag, "v")
	parts := strings.Split(trimmed, ".")
	if len(parts) != 3 {
		return ""
	}
	patch, err := strconv.Atoi(parts[2])
	if err != nil {
		return ""
	}
	return fmt.Sprintf("v%s.%s.%d", parts[0], parts[1], patch+1)
}

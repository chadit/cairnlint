package main

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

// The Makefile pins the pinact release `make update-deps` runs, and this
// program moves that pin under the same rule as a go.mod requirement, across
// majors. Make reads the Makefile before the recipe starts, so a run uses the
// pin it found and the next run uses the one it wrote.
const (
	makefileName   = "Makefile"
	pinactVariable = "PINACT_VERSION"
	pinactModule   = "github.com/suzuki-shunsuke/pinact"
)

// pinactLine matches the pin's assignment, capturing the version.
var pinactLine = regexp.MustCompile(`(?m)^` + pinactVariable + ` := (v\S+)$`)

// updatePinact moves the Makefile's pinact pin to the newest release both
// gates allow, and leaves it where it is when there is none.
func (u *updater) updatePinact(ctx context.Context) error {
	info, err := os.Stat(makefileName)
	if err != nil {
		return fmt.Errorf("read the pinact pin: %w", err)
	}

	content, err := os.ReadFile(makefileName)
	if err != nil {
		return fmt.Errorf("read the pinact pin: %w", err)
	}

	found := pinactLine.FindSubmatchIndex(content)
	if found == nil {
		return fmt.Errorf("%w: %s in %s", errNoPin, pinactVariable, makefileName)
	}

	current := string(content[found[2]:found[3]])

	_, pick, err := u.choose(ctx, pinactModule, current)
	if err != nil || pick == "" {
		return err
	}

	updated := string(content[:found[2]]) + pick + string(content[found[3]:])
	// #nosec G703 -- the path is the constant makefileName; only the content comes from go list
	if err := os.WriteFile(makefileName, []byte(updated), info.Mode().Perm()); err != nil {
		return fmt.Errorf("write the pinact pin: %w", err)
	}

	u.log.Info("moved", "item", pinactVariable, "from", current, "to", pick)

	return nil
}

// listPinactReleases lists pinact's versions from the current pin's major up.
// From v2 on, Go puts the major in the module path, so each major is its own
// module; the proxy answers an empty list for a path nobody published, and the
// first empty one ends the search.
func listPinactReleases(ctx context.Context, current string) (map[string]release, error) {
	major, err := strconv.Atoi(strings.TrimPrefix(semver.Major(current), "v"))
	if err != nil {
		return nil, fmt.Errorf("read the major of %s %s: %w", pinactVariable, current, err)
	}

	releases := map[string]release{}

	for ; ; major++ {
		path := pinactPath(major)

		versions, err := listVersions(ctx, path)
		if err != nil {
			return nil, err
		}

		if len(versions) == 0 {
			return releases, nil
		}

		for _, version := range versions {
			releases[version] = release{query: path + "@" + version, getArg: path + "@" + version}
		}
	}
}

// pathMajorFrom is the first major Go puts in a module path.
const pathMajorFrom = 2

// pinactPath is the module path pinact publishes a major under.
func pinactPath(major int) string {
	if major < pathMajorFrom {
		return pinactModule
	}

	return pinactModule + "/v" + strconv.Itoa(major)
}

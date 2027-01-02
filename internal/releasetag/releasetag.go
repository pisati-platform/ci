// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package releasetag says which release tag points at a commit.
//
// release-please makes the tag of a release from a run on main, and that
// run's own commit need not be the one released: when two merges land
// close together, the run of the second can release the first. So a run
// asks here whether its own commit has the tag, and publishes only then.
package releasetag

import (
	"fmt"
	"regexp"
	"strings"
)

// release is a release tag's ref: vMAJOR.MINOR.PATCH with an optional
// -PRERELEASE part, and ^{} on the line that gives an annotated tag's
// commit rather than the tag object.
var release = regexp.MustCompile(`^refs/tags/(v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)(?:\^\{\})?$`)

// Find reads the output of `git ls-remote --tags <repository>` and returns
// the release tag whose commit is sha, or "" when none points at it. More
// than one is an error, since a commit is released once.
func Find(lsRemote []byte, sha string) (string, error) {
	found := ""
	for line := range strings.Lines(string(lsRemote)) {
		line = strings.TrimSpace(line)
		commit, ref, ok := strings.Cut(line, "\t")
		if !ok {
			return "", fmt.Errorf("git ls-remote printed %q, not a commit and a ref", line)
		}
		m := release.FindStringSubmatch(ref)
		if commit != sha || m == nil {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("two release tags point at %s: %s and %s", sha, found, m[1])
		}
		found = m[1]
	}
	return found, nil
}

// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package workflows_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// refuses fails the test unless check passes app-publish.yml as it is, and
// refuses it with each of the mutants' changes.
func refuses(t *testing.T, check func(workflow string) error, mutants func(publish string) map[string]string) {
	t.Helper()
	publish := readWorkflows(t)["app-publish.yml"]
	if err := check(publish); err != nil {
		t.Errorf("app-publish.yml: %v", err)
	}
	for name, mutant := range mutants(publish) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if mutant == publish {
				t.Fatal("the change changed nothing")
			}
			if check(mutant) == nil {
				t.Error("passes app-publish.yml with " + name)
			}
		})
	}
}

// TestPublishAcceptsAReleasePush checks that the publish job's gate, its
// first step, lets a push, the daily slot and a manual run through, from
// main alone.
func TestPublishAcceptsAReleasePush(t *testing.T) {
	t.Parallel()
	check := func(workflow string) error {
		st := publishSteps(workflow)
		if len(st) == 0 || !strings.Contains(gateName, value(st[0], "name")) {
			return errors.New("the gate is not the first step")
		}
		script, err := runScript(st[0])
		if err != nil {
			return err
		}
		for _, tt := range []struct {
			event, ref string
			ok         bool
		}{
			{event: "push", ref: "refs/heads/main", ok: true},
			{event: "schedule", ref: "refs/heads/main", ok: true},
			{event: "workflow_dispatch", ref: "refs/heads/main", ok: true},
			{event: "pull_request", ref: "refs/heads/main"},
			{event: "push", ref: "refs/tags/v1.2.3"},
			{event: "workflow_dispatch", ref: "refs/heads/other"},
		} {
			res := runStep(t, t.TempDir(), script, "EVENT="+tt.event, "REF="+tt.ref)
			if (res.Code == 0) != tt.ok {
				return fmt.Errorf("a %s run on %s: the gate exits %d", tt.event, tt.ref, res.Code)
			}
		}
		return nil
	}
	refuses(t, check, func(publish string) map[string]string {
		return map[string]string{
			"a push refused": strings.Replace(publish, "push | schedule | workflow_dispatch) ;;", "schedule | workflow_dispatch) ;;", 1),
			"any ref":        strings.Replace(publish, `if [ "${REF}" != refs/heads/main ]; then`, "if false; then", 1),
		}
	})
}

// TestPublishRefusesAPushWithoutItsTag checks that on a push the job asks
// pisati-release-tag whether the tag of the version it is about to publish
// points at this commit, and that it asks before it logs in to the
// registry and before it pushes anything.
func TestPublishRefusesAPushWithoutItsTag(t *testing.T) {
	t.Parallel()
	const asks = `.ci/bin/pisati-release-tag -repo "${GITHUB_REPOSITORY}" -sha "${GITHUB_SHA}" -want "v${VERSION}"`
	const on = "        if: " + gate + " && github.event_name == 'push'\n"
	check := func(workflow string) error {
		st := publishSteps(workflow)
		found := stepsWhere(st, contains(asks))
		if len(found) != 1 {
			return fmt.Errorf("%d steps ask whether the version's tag points at this commit, want one", len(found))
		}
		s := st[found[0]]
		if got := value(s, "if"); got != unquote(gate+" && github.event_name == 'push'") {
			return fmt.Errorf("line %d asks only on %q", s[0].n, got)
		}
		if !setsEnv(s, "VERSION", "${{ steps.version.outputs.version }}") {
			return fmt.Errorf("line %d asks about another version", s[0].n)
		}
		for _, later := range []struct {
			what string
			f    func(line) bool
		}{
			{"the registry login", isUses("docker/login-action")},
			{"a push", contains("skopeo copy")},
			{"the index", contains("imagetools create")},
		} {
			at := stepsWhere(st, later.f)
			if len(at) == 0 || at[0] < found[0] {
				return fmt.Errorf("line %d asks after %s", s[0].n, later.what)
			}
		}
		script, err := runScript(s)
		if err != nil {
			return err
		}
		for _, points := range []bool{true, false} {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, ".ci", "bin"), 0o700); err != nil {
				return err
			}
			exit := "exit 0"
			if !points {
				exit = "exit 1"
			}
			writeFile(t, dir, ".ci/bin/pisati-release-tag", "#!/usr/bin/env bash\n"+exit+"\n")
			res := runStep(t, dir, script, "VERSION=1.2.3", "GITHUB_REPOSITORY=o/r", "GITHUB_SHA=abc")
			if said := strings.Contains(string(res.Stderr), "no release tag v1.2.3 points at this commit, so nothing is published"); (res.Code == 0) != points || said == points {
				return fmt.Errorf("with the tag at this commit: %t, the step exits %d and says %q", points, res.Code, res.Stderr)
			}
		}
		return nil
	}
	refuses(t, check, func(publish string) map[string]string {
		return map[string]string{
			"no such step":             dropStep(publish, releasedName),
			"asked after the login":    moveStep(publish, loginStep, releasedName),
			"asked after a push":       moveStep(publish, pushName, releasedName),
			"asked on no push":         strings.Replace(publish, on, "        if: "+gate+" && github.event_name == 'schedule'\n", 1),
			"the answer let through":   replaceAfter(publish, releasedName, "            exit 1\n", ""),
			"any release tag accepted": strings.Replace(publish, ` -want "v${VERSION}"`, "", 1),
		}
	})
}

// TestPublishMovesThePublishedTag checks that the moving tag is the input
// published-tag everywhere: the steps that decide, promote and check take
// it from there, and none names latest as a tag of its own.
func TestPublishMovesThePublishedTag(t *testing.T) {
	t.Parallel()
	const env = "          PUBLISHED_TAG: ${{ inputs.published-tag }}\n"
	check := func(workflow string) error {
		if _, jobs, _ := strings.Cut(workflow, "\njobs:\n"); strings.Contains(jobs, ":latest") {
			return errors.New("the job names :latest, not the published tag")
		}
		for _, s := range publishSteps(workflow) {
			names := strings.TrimSpace(value(s, "name"))
			uses := false
			for _, l := range s {
				uses = uses || strings.Contains(l.text, "${PUBLISHED_TAG}")
			}
			if uses && !setsEnv(s, "PUBLISHED_TAG", "${{ inputs.published-tag }}") {
				return fmt.Errorf("the step %q does not take PUBLISHED_TAG from the input", names)
			}
		}
		return nil
	}
	refuses(t, check, func(publish string) map[string]string {
		return map[string]string{
			"latest decided against":      strings.Replace(publish, `pisati-published-revision "${IMAGE}:${PUBLISHED_TAG}"`, `pisati-published-revision "${IMAGE}:latest"`, 1),
			"latest promoted":             strings.Replace(publish, `-t "${IMAGE}:${PUBLISHED_TAG}"`, `-t "${IMAGE}:latest"`, 1),
			"a fixed tag in a step's env": replaceAfter(publish, promoteName, env, "          PUBLISHED_TAG: latest\n"),
		}
	})
}

// TestPublishRefusesLatestForAPreRelease checks that the version step
// refuses to publish a pre-release such as 1.0.0-rc.1 as latest, which
// people take for the newest stable version, and a version that is itself
// the published tag.
func TestPublishRefusesLatestForAPreRelease(t *testing.T) {
	t.Parallel()
	check := func(workflow string) error {
		st := publishSteps(workflow)
		found := stepsWhere(st, func(l line) bool { return strings.TrimSpace(l.text) == "id: version" })
		if len(found) != 1 {
			return fmt.Errorf("%d steps have id version, want one", len(found))
		}
		script, err := runScript(st[found[0]])
		if err != nil {
			return err
		}
		for _, tt := range []struct {
			version, tag string
			ok           bool
		}{
			{version: "1.0.0", tag: "latest", ok: true},
			{version: "1.0.0-rc.1", tag: "rc", ok: true},
			{version: "1.0.0-rc.1", tag: "latest"},
			{version: "rc", tag: "rc"},
		} {
			dir := t.TempDir()
			res := runStep(t, dir, script, "COMMAND_VERSION="+tt.version, "PUBLISHED_TAG="+tt.tag, "GITHUB_OUTPUT="+filepath.Join(dir, "output"))
			if (res.Code == 0) != tt.ok {
				return fmt.Errorf("version %s as %s: the step exits %d and says %q", tt.version, tt.tag, res.Code, res.Stderr)
			}
		}
		return nil
	}
	refuses(t, check, func(publish string) map[string]string {
		return map[string]string{
			"a candidate published as latest":  strings.Replace(publish, `if [[ "${v}" == *-* && "${PUBLISHED_TAG}" == latest ]]; then`, "if false; then", 1),
			"a version that is the moving tag": strings.Replace(publish, `if [ "${v}" = latest ] || [ "${v}" = "${PUBLISHED_TAG}" ]; then`, `if [ "${v}" = latest ]; then`, 1),
		}
	})
}

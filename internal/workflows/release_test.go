// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package workflows_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestReleaseQueueUsesTheAppToken checks that release-queue.yml queues the
// release pull request with the App's token. GitHub starts no merge_group
// run for what GITHUB_TOKEN queues, so the pull request would wait in the
// queue until it timed out, and nothing would be released.
func TestReleaseQueueUsesTheAppToken(t *testing.T) {
	t.Parallel()
	queue := readWorkflows(t)["release-queue.yml"]
	if err := queuesAsTheApp(queue); err != nil {
		t.Errorf("release-queue.yml: %v", err)
	}
	const minted = "GH_TOKEN: ${{ steps.token.outputs.token }}"
	for name, mutant := range map[string]string{
		"the job's own token": strings.Replace(queue, minted, "GH_TOKEN: ${{ github.token }}", 1),
		"no token":            strings.Replace(queue, "          "+minted+"\n", "", 1),
		"another step's":      strings.Replace(queue, "- id: token\n", "- id: other\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if mutant == queue {
				t.Fatal("the change changed nothing")
			}
			if queuesAsTheApp(mutant) == nil {
				t.Error("passes release-queue.yml with " + name)
			}
		})
	}
}

// queuesAsTheApp returns an error unless the one step that runs
// pisati-release-queue takes GH_TOKEN from the step that mints the App's.
func queuesAsTheApp(workflow string) error {
	st := steps(jobsOf(linesOf(workflow))["queue"])
	at := stepsWhere(st, contains(".ci/bin/pisati-release-queue"))
	if len(at) != 1 {
		return fmt.Errorf("%d steps run pisati-release-queue, want 1", len(at))
	}
	if !setsEnv(st[at[0]], "GH_TOKEN", "${{ steps.token.outputs.token }}") {
		return errors.New("the step that queues does not take GH_TOKEN from steps.token")
	}
	mint := stepsWhere(st, mintsAppToken)
	if len(mint) != 1 || value(st[mint[0]], "id") != "token" {
		return errors.New("steps.token is not the step that mints the App's token")
	}
	return nil
}

// TestReleasePleaseGivesTheTagOfThisCommit checks that release-please.yml
// gives its caller the tag that points at the run's own commit, and never
// the one the action says it made: after two merges close together the run
// of the second commit can release the first, and a caller that publishes
// what it is told would then build the wrong commit.
func TestReleasePleaseGivesTheTagOfThisCommit(t *testing.T) {
	t.Parallel()
	release := readWorkflows(t)["release-please.yml"]
	if err := givesItsOwnTag(release); err != nil {
		t.Errorf("release-please.yml: %v", err)
	}
	for name, mutant := range map[string]string{
		"the action's output": strings.Replace(release, "value: ${{ jobs.release-please.outputs.tag }}", "value: ${{ jobs.release-please.outputs.made }}", 1),
		"the action's tag":    strings.Replace(release, "tag: ${{ steps.tag.outputs.tag }}", "tag: ${{ steps.release.outputs.tag_name }}", 1),
		"another commit":      strings.Replace(release, `-sha "${GITHUB_SHA}"`, `-sha "${RELEASED}"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if mutant == release {
				t.Fatal("the change changed nothing")
			}
			if givesItsOwnTag(mutant) == nil {
				t.Error("passes release-please.yml with " + name)
			}
		})
	}
}

// givesItsOwnTag returns an error unless the workflow's output tag is the
// job's, the job's is the tag step's, and that step asks
// pisati-release-tag about GITHUB_SHA.
func givesItsOwnTag(workflow string) error {
	lines := linesOf(workflow)
	job := jobsOf(lines)["release-please"]
	for _, want := range []struct {
		in   []line
		text string
	}{
		{lines, "value: ${{ jobs.release-please.outputs.tag }}"},
		{job, "tag: ${{ steps.tag.outputs.tag }}"},
	} {
		if !slices.ContainsFunc(want.in, func(l line) bool { return strings.TrimSpace(l.text) == want.text }) {
			return fmt.Errorf("has no line %q", want.text)
		}
	}
	st := steps(job)
	at := stepsWhere(st, contains(`.ci/bin/pisati-release-tag -repo "${GITHUB_REPOSITORY}" -sha "${GITHUB_SHA}"`))
	if len(at) != 1 || value(st[at[0]], "id") != "tag" {
		return errors.New("the step tag does not ask pisati-release-tag about GITHUB_SHA")
	}
	return nil
}

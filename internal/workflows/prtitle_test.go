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

// titleTypes are the commit types a pull request's title may have, in the
// order pr-title.yml and CLAUDE.md list them.
var titleTypes = []string{"feat", "fix", "perf", "revert", "docs", "test", "refactor", "build", "ci", "chore"}

// TestPRTitleTypes checks that pr-title.yml's one step gives the action
// exactly titleTypes: release-please reads the same types on main, so a
// type only one of the two knows would be refused or lost. Against the
// file as it is, then with a type gone, one added and the list gone, which
// leaves the action its own longer default.
func TestPRTitleTypes(t *testing.T) {
	t.Parallel()
	title := readWorkflows(t)["pr-title.yml"]
	if err := checksTypes(title); err != nil {
		t.Errorf("pr-title.yml: %v", err)
	}
	for name, mutant := range map[string]string{
		"a type gone":   strings.Replace(title, "            revert\n", "", 1),
		"a type added":  strings.Replace(title, "            chore\n", "            chore\n            style\n", 1),
		"no types":      strings.Replace(title, "          types: |\n", "          ignoreLabels: |\n", 1),
		"another input": strings.Replace(title, "          types: |\n", "          requireScope: true\n          types: |\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if mutant == title {
				t.Fatal("the change changed nothing")
			}
			if checksTypes(mutant) == nil {
				t.Error("passes pr-title.yml with " + name)
			}
		})
	}
}

// checksTypes returns an error unless the title job is one step that gives
// amannn/action-semantic-pull-request titleTypes and no other input.
func checksTypes(workflow string) error {
	step, err := titleStep(workflow)
	if err != nil {
		return err
	}
	with, err := stepMapping(step, "with")
	if err != nil {
		return err
	}
	for i := range with {
		with[i] = strings.TrimSpace(with[i])
	}
	if want := append([]string{"types: |"}, titleTypes...); !slices.Equal(with, want) {
		return fmt.Errorf("gives the action %q, want %q", with, want)
	}
	return nil
}

// TestPRTitleSkipsTheMergeQueue checks that the title job ends green in
// the merge queue, where the event names no pull request and the action
// would fail: its step is skipped there, and the job is not. A job that is
// skipped would pass too, but a required check that never ran says less.
func TestPRTitleSkipsTheMergeQueue(t *testing.T) {
	t.Parallel()
	title := readWorkflows(t)["pr-title.yml"]
	if err := skipsTheQueue(title); err != nil {
		t.Errorf("pr-title.yml: %v", err)
	}
	const cond = "        if: github.event_name != 'merge_group'\n"
	for name, mutant := range map[string]string{
		"no condition": strings.Replace(title, cond, "", 1),
		"the condition on the job": strings.Replace(strings.Replace(title, cond, "", 1),
			"    name: title\n", "    name: title\n    if: github.event_name != 'merge_group'\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if mutant == title {
				t.Fatal("the change changed nothing")
			}
			if skipsTheQueue(mutant) == nil {
				t.Error("passes pr-title.yml with " + name)
			}
		})
	}
}

// skipsTheQueue returns an error unless the title job has no if: of its
// own and its step is skipped on merge_group alone.
func skipsTheQueue(workflow string) error {
	step, err := titleStep(workflow)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(step, func(l line) bool {
		return strings.TrimSpace(l.text) == "if: github.event_name != 'merge_group'"
	}) {
		return errors.New("the step is not skipped on merge_group")
	}
	if slices.ContainsFunc(jobsOf(linesOf(workflow))["title"], func(l line) bool {
		return indent(l.text) == 4 && strings.HasPrefix(l.text, "    if:")
	}) {
		return errors.New("the title job has an if: of its own")
	}
	return nil
}

// titleStep returns the title job's one step, which must be the title
// action's.
func titleStep(workflow string) ([]line, error) {
	st := steps(jobsOf(linesOf(workflow))["title"])
	if len(st) != 1 || len(stepsWhere(st, isUses("amannn/action-semantic-pull-request"))) != 1 {
		return nil, fmt.Errorf("the title job has %d steps, want the title action's alone", len(st))
	}
	return st[0], nil
}

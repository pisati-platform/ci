// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/pisati-platform/ci/internal/execx"
	"github.com/pisati-platform/ci/internal/releasequeue"
)

// The two answers the command reads, shaped as GitHub gives them: an App's
// login has no [bot] in GraphQL.
const (
	stateJSON = `{"data":{"repository":{"defaultBranchRef":{"target":{"oid":"def"}},"mergeQueue":{"entries":{"totalCount":0}},` +
		`"pullRequests":{"nodes":[{"number":9,"id":"PR_9","headRefOid":"abc","isInMergeQueue":false,` +
		`"author":{"__typename":"Bot","login":"pisati-platform-renovate"},` +
		`"commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"SUCCESS"}}}]}}]}}}}`
	runsJSON = "HTTP/2.0 200 OK\r\n\r\n" + `{"workflow_runs":[{"status":"completed","conclusion":"success"}]}`
)

var args = []string{"-repo", "pisati-platform/ci", "-workflow", "self-release.yml", "-author", "pisati-platform-renovate[bot]"}

// reads are the calls that read the state.
func reads() []execx.Call {
	return []execx.Call{
		{
			Argv:   []string{"gh", "api", "graphql", "-f", "query=" + releasequeue.StateQuery, "-f", "owner=pisati-platform", "-f", "name=ci"},
			Result: execx.Result{Stdout: []byte(stateJSON)},
		},
		{
			Argv:   []string{"gh", "api", "-i", "repos/pisati-platform/ci/actions/workflows/self-release.yml/runs?head_sha=def&per_page=1"},
			Result: execx.Result{Stdout: []byte(runsJSON)},
		},
	}
}

// TestEnqueueNamesTheHead sees the pull request queued by its ID and at
// the head whose checks were read, so that one pushed to meanwhile is
// refused by GitHub, and sees -dry-run queue nothing. A pull request
// overtaken on its way into the queue must leave it: GitHub would merge it
// with notes that miss what is merged before it.
func TestEnqueueNamesTheHead(t *testing.T) {
	t.Parallel()
	enqueue := func(place int) execx.Call {
		return execx.Call{
			Argv:   []string{"gh", "api", "graphql", "-f", "query=" + releasequeue.EnqueueMutation, "-f", "id=PR_9", "-f", "oid=abc"},
			Result: execx.Result{Stdout: fmt.Appendf(nil, `{"data":{"enqueuePullRequest":{"mergeQueueEntry":{"position":%d}}}}`, place)},
		}
	}
	dequeue := execx.Call{
		Argv:   []string{"gh", "api", "graphql", "-f", "query=" + releasequeue.DequeueMutation, "-f", "id=PR_9"},
		Result: execx.Result{Stdout: []byte(`{"data":{}}`)},
	}
	for name, tt := range map[string]struct {
		args  []string
		calls []execx.Call
		want  string
	}{
		"queues": {append(args, "-automerge=true"), append(reads(), enqueue(1)), "enqueue: #9 at abc\n"},
		"overtaken": {
			append(args, "-automerge=true"), append(reads(), enqueue(2), dequeue),
			"wait: another pull request got into the queue before #9, which was taken out again\n",
		},
		"dry run": {append(args, "-automerge=true", "-dry-run"), reads(), "enqueue: #9 at abc\n"},
		"paused":  {append(args, "-automerge=false"), reads(), "wait: automerge is paused\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), tt.args, execx.NewFake(t, tt.calls...), &stdout, &stderr)
			if code != 0 || stdout.String() != tt.want {
				t.Errorf("run() = %d, stdout %q, stderr %q; want 0 and %q", code, stdout.String(), stderr.String(), tt.want)
			}
		})
	}
}

// TestRefusals sees what the command does not do: queue what GitHub
// refuses, or run without being told whether automerge is on.
func TestRefusals(t *testing.T) {
	t.Parallel()
	refused := execx.Call{
		Argv:   []string{"gh", "api", "graphql", "-f", "query=" + releasequeue.EnqueueMutation, "-f", "id=PR_9", "-f", "oid=abc"},
		Result: execx.Result{Code: 1, Stderr: []byte("gh: the head moved")},
	}
	for name, tt := range map[string]struct {
		args  []string
		calls []execx.Call
		code  int
		want  string
	}{
		"GitHub refuses": {append(args, "-automerge=true"), append(reads(), refused), 1, "the head moved"},
		"no -automerge":  {args, nil, 2, "-automerge"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), tt.args, execx.NewFake(t, tt.calls...), &stdout, &stderr)
			if code != tt.code || !strings.Contains(stderr.String(), tt.want) {
				t.Errorf("run() = %d, stderr %q; want %d and %q", code, stderr.String(), tt.code, tt.want)
			}
		})
	}
}

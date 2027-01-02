// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package releasequeue_test

import (
	"strings"
	"testing"

	"github.com/pisati-platform/ci/internal/releasequeue"
)

// good is a state in which the release pull request may be queued.
func good() releasequeue.State {
	return releasequeue.State{
		Automerge: true,
		Author:    "pisati-platform-renovate[bot]",
		ReleasePRs: []releasequeue.PullRequest{{
			Number: 9, ID: "PR_9", HeadOID: "abc", Author: "pisati-platform-renovate[bot]", Checks: "SUCCESS",
		}},
		MainHead: "def",
		MainRun:  releasequeue.Run{Status: "completed", Conclusion: "success"},
	}
}

func TestDecide(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change  func(s *releasequeue.State)
		why     string
		wantErr string
		enqueue bool
	}{
		"automerge is paused":       {change: func(s *releasequeue.State) { s.Automerge = false }, why: "wait: automerge is paused"},
		"none open":                 {change: func(s *releasequeue.State) { s.ReleasePRs = nil }, why: "nothing: no release pull request is open"},
		"two open":                  {change: func(s *releasequeue.State) { s.ReleasePRs = append(s.ReleasePRs, s.ReleasePRs[0]) }, wantErr: "2 release pull requests are open"},
		"another author":            {change: func(s *releasequeue.State) { s.ReleasePRs[0].Author = "mallory" }, wantErr: "mallory"},
		"already queued":            {change: func(s *releasequeue.State) { s.ReleasePRs[0].InQueue = true }, why: "wait: #9 is already in the queue"},
		"release-please still runs": {change: func(s *releasequeue.State) { s.MainRun = releasequeue.Run{Status: "in_progress"} }, why: "wait: the release workflow has not finished for def"},
		"release-please failed":     {change: func(s *releasequeue.State) { s.MainRun.Conclusion = "failure" }, wantErr: "the release workflow ended failure for def"},
		"release-please never ran":  {change: func(s *releasequeue.State) { s.MainRun = releasequeue.Run{} }, why: "wait: the release workflow has not finished for def"},
		"checks not green":          {change: func(s *releasequeue.State) { s.ReleasePRs[0].Checks = "PENDING" }, why: "wait: the checks of #9 are PENDING"},
		"others are waiting":        {change: func(s *releasequeue.State) { s.Queued = 1 }, why: "wait: other pull requests are in the queue: 1"},
		"all good":                  {change: func(*releasequeue.State) {}, why: "enqueue: #9 at abc", enqueue: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := good()
			tt.change(&s)
			d, err := releasequeue.Decide(&s)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("Decide() = %+v, %v; want an error that says %q", d, err, tt.wantErr)
				}
				return
			}
			if err != nil || d.Why != tt.why || (d.Enqueue != nil) != tt.enqueue {
				t.Errorf("Decide() = %+v, %v; want %q, to enqueue: %v", d, err, tt.why, tt.enqueue)
			}
			if tt.enqueue && d.Enqueue != nil && *d.Enqueue != s.ReleasePRs[0] {
				t.Errorf("Decide() enqueues %+v, want the release pull request", *d.Enqueue)
			}
		})
	}
}

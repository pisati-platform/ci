// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package releasequeue decides whether the open release pull request joins
// the merge queue. release-please keeps that pull request open and up to
// date, and merging it makes the release. Once a day one is queued, when
// it is green and nothing else is on its way, so a repository is released
// at most once a day and with no person.
package releasequeue

import (
	"errors"
	"fmt"
)

// PullRequest is an open release pull request.
type PullRequest struct {
	Number int
	// ID is its GraphQL node ID.
	ID string
	// HeadOID is its newest commit.
	HeadOID string
	// Author is its author's login, such as
	// "pisati-platform-renovate[bot]".
	Author string
	// Checks is how the checks on HeadOID stand together, as GitHub's
	// statusCheckRollup puts it: SUCCESS, PENDING, FAILURE and so on, or ""
	// when there are none.
	Checks string
	// InQueue says it is in the merge queue now.
	InQueue bool
}

// Run is a run of the release workflow, as GitHub's REST API gives it. It
// is zero when there is none.
type Run struct{ Status, Conclusion string }

// State is what the decision depends on.
type State struct {
	// Automerge is the repository's kill switch.
	Automerge bool
	// Author is the only author a release pull request may have.
	Author string
	// ReleasePRs are the open pull requests into main that carry
	// release-please's label for a release not yet made.
	ReleasePRs []PullRequest
	// MainHead is main's newest commit.
	MainHead string
	// MainRun is the release workflow's newest run for MainHead. Once it
	// has succeeded, the release pull request holds everything on main.
	MainRun Run
	// Queued is how many pull requests main's merge queue holds.
	Queued int
}

// Decision is what to do.
type Decision struct {
	// Enqueue is the pull request to queue, or nil to do nothing.
	Enqueue *PullRequest
	// Why says so in one line.
	Why string
}

// Decide returns what to do in state s. It returns an error for a state
// that waiting does not repair, so that a person looks.
func Decide(s *State) (Decision, error) {
	if !s.Automerge {
		return wait("automerge is paused")
	}
	switch len(s.ReleasePRs) {
	case 0:
		return Decision{Why: "nothing: no release pull request is open"}, nil
	case 1:
	default:
		return Decision{}, fmt.Errorf("%d release pull requests are open, want at most one", len(s.ReleasePRs))
	}
	// The label alone proves nothing: anyone who may set labels can set it.
	pr := s.ReleasePRs[0]
	if s.Author == "" {
		return Decision{}, errors.New("no author is given for the release pull request")
	}
	if pr.Author != s.Author {
		return Decision{}, fmt.Errorf("the release pull request #%d is by %s, not by %s", pr.Number, pr.Author, s.Author)
	}
	if pr.InQueue {
		return wait("#%d is already in the queue", pr.Number)
	}
	if s.MainRun.Status != "completed" {
		return wait("the release workflow has not finished for %s", s.MainHead)
	}
	if s.MainRun.Conclusion != "success" {
		return Decision{}, fmt.Errorf("the release workflow ended %s for %s, so #%d may miss what is on main", s.MainRun.Conclusion, s.MainHead, pr.Number)
	}
	if pr.Checks != "SUCCESS" {
		return wait("the checks of #%d are %s", pr.Number, pr.Checks)
	}
	if s.Queued > 0 {
		return wait("other pull requests are in the queue: %d", s.Queued)
	}
	return Decision{Enqueue: &pr, Why: fmt.Sprintf("enqueue: #%d at %s", pr.Number, pr.HeadOID)}, nil
}

// wait is a decision to do nothing today.
func wait(format string, args ...any) (Decision, error) {
	return Decision{Why: "wait: " + fmt.Sprintf(format, args...)}, nil
}

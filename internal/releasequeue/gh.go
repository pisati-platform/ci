// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package releasequeue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pisati-platform/ci/internal/execx"
	"github.com/pisati-platform/ci/internal/ghapi"
)

// StateQuery asks GitHub's GraphQL API for main, its merge queue and the
// open release pull requests. Only GraphQL knows the merge queue.
const StateQuery = `query($owner:String!,$name:String!){repository(owner:$owner,name:$name){` +
	`defaultBranchRef{target{oid}} mergeQueue(branch:"main"){entries{totalCount}} ` +
	`pullRequests(states:OPEN,baseRefName:"main",labels:["autorelease: pending"],first:10){` +
	`nodes{number id headRefOid isInMergeQueue author{__typename login} ` +
	`commits(last:1){nodes{commit{statusCheckRollup{state}}}}}}}}`

// EnqueueMutation adds a pull request to the merge queue, and fails when
// its newest commit is not the one named.
const EnqueueMutation = `mutation($id:ID!,$oid:GitObjectID!){` +
	`enqueuePullRequest(input:{pullRequestId:$id,expectedHeadOid:$oid}){mergeQueueEntry{position}}}`

// DequeueMutation takes a pull request out of the merge queue.
const DequeueMutation = `mutation($id:ID!){dequeuePullRequest(input:{id:$id}){mergeQueueEntry{position}}}`

// GH reads a repository's state, and queues its release pull request,
// through the gh CLI and the token it finds in GH_TOKEN. That must be a
// GitHub App's: what GITHUB_TOKEN queues starts no merge_group run.
type GH struct {
	// Run runs gh.
	Run execx.Runner
	// Repo is the repository, as owner/name.
	Repo string
	// Workflow is the release workflow's file name.
	Workflow string
}

// Read returns the repository's state, without Automerge and Author, which
// are the caller's to give.
func (g GH) Read(ctx context.Context) (State, error) {
	owner, name, _ := strings.Cut(g.Repo, "/")
	out, err := g.graphql(ctx, StateQuery, "owner="+owner, "name="+name)
	if err != nil {
		return State{}, err
	}
	var answer struct {
		Data struct {
			Repository struct {
				DefaultBranchRef struct {
					Target struct {
						OID string `json:"oid"`
					} `json:"target"`
				} `json:"defaultBranchRef"`
				MergeQueue struct {
					Entries struct {
						TotalCount int `json:"totalCount"`
					} `json:"entries"`
				} `json:"mergeQueue"`
				PullRequests struct {
					Nodes []node `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err = json.Unmarshal(out, &answer); err != nil {
		return State{}, fmt.Errorf("decode the state of %s: %w", g.Repo, err)
	}
	repo := answer.Data.Repository
	s := State{MainHead: repo.DefaultBranchRef.Target.OID, Queued: repo.MergeQueue.Entries.TotalCount}
	if s.MainHead == "" {
		return State{}, fmt.Errorf("GitHub names no newest commit on main of %s", g.Repo)
	}
	for i := range repo.PullRequests.Nodes {
		s.ReleasePRs = append(s.ReleasePRs, repo.PullRequests.Nodes[i].pullRequest())
	}
	s.MainRun, err = g.newestRun(ctx, s.MainHead)
	return s, err
}

// node is a pull request as [StateQuery] asks for it.
type node struct {
	Number     int    `json:"number"`
	ID         string `json:"id"`
	HeadRefOID string `json:"headRefOid"`
	InQueue    bool   `json:"isInMergeQueue"`
	Author     struct {
		Typename string `json:"__typename"`
		Login    string `json:"login"`
	} `json:"author"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup struct {
					State string `json:"state"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

// pullRequest returns n as [Decide] reads it. GraphQL gives an App's login
// without the [bot] every other API ends it with, so a person could have
// the same one: only a Bot's gets it back.
func (n *node) pullRequest() PullRequest {
	pr := PullRequest{Number: n.Number, ID: n.ID, HeadOID: n.HeadRefOID, Author: n.Author.Login, InQueue: n.InQueue}
	if n.Author.Typename == "Bot" {
		pr.Author += "[bot]"
	}
	if len(n.Commits.Nodes) > 0 {
		pr.Checks = n.Commits.Nodes[0].Commit.StatusCheckRollup.State
	}
	return pr
}

// newestRun returns the release workflow's newest run for the commit sha.
func (g GH) newestRun(ctx context.Context, sha string) (Run, error) {
	path := fmt.Sprintf("repos/%s/actions/workflows/%s/runs?head_sha=%s&per_page=1", g.Repo, g.Workflow, sha)
	var answer struct {
		Runs []struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"workflow_runs"`
	}
	resp, err := ghapi.Client{Run: g.Run}.Get(ctx, path, &answer)
	if err != nil {
		return Run{}, err
	}
	if resp.Status != 200 {
		return Run{}, fmt.Errorf("%s: HTTP %d: %s", path, resp.Status, resp.Message)
	}
	if len(answer.Runs) == 0 {
		return Run{}, nil
	}
	return Run(answer.Runs[0]), nil
}

// Enqueue adds pr to the merge queue, at the head [GH.Read] read, and says
// whether it stayed there. Another pull request can enter the queue after
// Read and before this. It would be merged first, and since GitHub accepts
// no push to a queued pull request, pr would be merged after it with a
// version and notes that know nothing of it. So unless pr is first, it is
// taken out again. Nothing overtakes the first one.
func (g GH) Enqueue(ctx context.Context, pr *PullRequest) (bool, error) {
	out, err := g.graphql(ctx, EnqueueMutation, "id="+pr.ID, "oid="+pr.HeadOID)
	if err != nil {
		return false, err
	}
	var answer struct {
		Data struct {
			EnqueuePullRequest struct {
				MergeQueueEntry struct {
					Position int `json:"position"`
				} `json:"mergeQueueEntry"`
			} `json:"enqueuePullRequest"`
		} `json:"data"`
	}
	if err = json.Unmarshal(out, &answer); err != nil {
		return false, fmt.Errorf("decode its place in the queue: %w", err)
	}
	if answer.Data.EnqueuePullRequest.MergeQueueEntry.Position == 1 {
		return true, nil
	}
	if _, err = g.graphql(ctx, DequeueMutation, "id="+pr.ID); err != nil {
		return false, fmt.Errorf("it is not first, and could not be taken out again: %w", err)
	}
	return false, nil
}

// graphql sends query with its variables, each as name=value.
func (g GH) graphql(ctx context.Context, query string, variables ...string) ([]byte, error) {
	args := make([]string, 0, 4+2*len(variables))
	args = append(args, "api", "graphql", "-f", "query="+query)
	for _, v := range variables {
		args = append(args, "-f", v)
	}
	res, err := g.Run.Run(ctx, "gh", args...)
	if err != nil {
		return nil, err
	}
	// gh fails when the answer holds errors, and says them on stderr.
	if res.Code != 0 {
		return nil, fmt.Errorf("gh api graphql: exit status %d: %s", res.Code, bytes.TrimSpace(res.Stderr))
	}
	return res.Stdout, nil
}

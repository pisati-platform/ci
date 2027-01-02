// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Command pisati-release-queue puts a repository's release pull request in
// the merge queue when it is ready, and otherwise says why not.
//
// Usage:
//
//	pisati-release-queue -repo OWNER/NAME -workflow FILE -author LOGIN
//	    -automerge=BOOL [-dry-run]
//
// The release pull request is the one release-please labels `autorelease:
// pending`. It is queued when automerge is on, LOGIN made it, the workflow
// FILE that runs release-please has succeeded for main's newest commit,
// its checks are green, and the merge queue is empty. It is queued at the
// commit those checks ran on, and taken out again if another pull request
// got in before it. -dry-run only says what would be done.
//
// It reads and writes through gh, with GH_TOKEN. That must be a GitHub
// App's token that may write contents and pull requests: GitHub starts no
// merge queue check for what GITHUB_TOKEN queues.
//
// Exit codes:
//
//	0  one line on stdout says what was done: `enqueue: …`, `wait: …` or
//	   `nothing: …`
//	1  a person must look: more than one release pull request, one by
//	   another author, or a release workflow that failed; or GitHub did
//	   not answer, or refused; stderr says which
//	2  the command line is wrong
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"

	"github.com/pisati-platform/ci/internal/execx"
	"github.com/pisati-platform/ci/internal/releasequeue"
)

const name = "pisati-release-queue"

var (
	repository = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	workflow   = regexp.MustCompile(`^[\w.-]+\.ya?ml$`)
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], execx.OS{}, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, r execx.Runner, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("repo", "", "the `repository`, as owner/name")
	file := flags.String("workflow", "", "the `file` of the workflow that runs release-please")
	author := flags.String("author", "", "the `login` of the App that makes the release pull request")
	automerge := flags.String("automerge", "", "true while the repository's automerge is on, else false")
	dryRun := flags.Bool("dry-run", false, "say what would be done, and do nothing")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	on, err := strconv.ParseBool(*automerge)
	switch {
	case flags.NArg() > 0:
		return misuse(stderr, "unexpected argument %q", flags.Arg(0))
	case !repository.MatchString(*repo):
		return misuse(stderr, "-repo %q is not owner/name", *repo)
	case !workflow.MatchString(*file):
		return misuse(stderr, "-workflow %q is not a workflow's file name", *file)
	case *author == "":
		return misuse(stderr, "-author is required")
	case err != nil:
		// Left out, it must not read as either answer
		return misuse(stderr, "-automerge %q is not true or false", *automerge)
	}

	gh := releasequeue.GH{Run: r, Repo: *repo, Workflow: *file}
	state, err := gh.Read(ctx)
	if err != nil {
		complain(stderr, "%v", err)
		return 1
	}
	state.Automerge, state.Author = on, *author
	decision, err := releasequeue.Decide(&state)
	if err != nil {
		complain(stderr, "%v", err)
		return 1
	}
	if decision.Enqueue != nil && !*dryRun {
		var stayed bool
		if stayed, err = gh.Enqueue(ctx, decision.Enqueue); err != nil {
			complain(stderr, "queue #%d: %v", decision.Enqueue.Number, err)
			return 1
		}
		if !stayed {
			decision.Why = fmt.Sprintf("wait: another pull request got into the queue before #%d, which was taken out again", decision.Enqueue.Number)
		}
	}
	if _, err = fmt.Fprintln(stdout, decision.Why); err != nil {
		complain(stderr, "write the decision: %v", err)
		return 1
	}
	return 0
}

// misuse says what is wrong with the command line, and returns its code.
func misuse(stderr io.Writer, format string, args ...any) int {
	complain(stderr, format, args...)
	return 2
}

// complain writes one line to stderr, after the command's name.
func complain(stderr io.Writer, format string, args ...any) {
	// A failed write to stderr leaves nowhere better to report it.
	_, _ = fmt.Fprintln(stderr, name+":", fmt.Sprintf(format, args...))
}

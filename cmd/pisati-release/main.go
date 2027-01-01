// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Command pisati-release publishes a commit on main as the repository's
// next release: the next vX.Y.Z tag at that commit, and a GitHub release
// of it whose notes come from the commits since the last one. It releases
// nothing when nothing a caller uses changed since the last release.
//
// Usage:
//
//	pisati-release -sha SHA [-dry-run]
//
// It runs in a clone of the repository, and reads origin's main and
// release tags from origin itself, fetching origin's main when it has moved
// past what the clone holds. The clone must have every release tag origin
// has, since the version is counted from them.
//
// The version is the latest vX.Y.Z tag SHA descends from with its minor
// number raised, or its major number raised when any commit since, merges
// included, marks a breaking change: with a Breaking-change trailer, even
// an empty one, or with any line of its message that starts, after
// optional blanks and an optional "*" or "-" bullet followed by blanks,
// with Breaking-change, in any case, then optional blanks and a colon, as
// a squash merge lists its commits' messages. A repository with no release
// yet starts at v1.0.0. The notes list what each breaking change says,
// once, then the subject of every commit since that tag but merges.
//
// Whether a caller uses anything that changed is read from git diff
// between the last release's tag and SHA, renames counted as both their
// paths, so it is judged over every commit since that release together.
// When every path it names is one of ci's own files, which no caller uses
// (its own workflows and docs, its justfile, the configuration of its own
// Renovate, the licence texts, and its tests, test data and test fixtures),
// and no
// commit since marks a breaking change, it prints
//
//	nothing a caller uses changed since VERSION: no release
//
// and releases nothing, on a dry run too: the next release holds those
// commits. A first release, and commits that change no file, are always
// released.
//
// With -dry-run it prints the version, a blank line and the notes, and
// changes nothing but fetching. A dry run of a commit that is not on
// origin's main says on stderr that a real run would refuse it, and still
// shows what its release would be.
//
// Otherwise it runs
//
//	gh release create VERSION --target SHA --title VERSION --notes-file -
//
// with the notes on stdin, so gh needs a token that can write the
// repository's contents, and its workflows, in GH_TOKEN, and the
// repository, in GH_REPO or as the clone's origin. GitHub asks for the
// second when SHA's workflows differ from main's, as they may once main has
// moved past SHA. It then reads the new tag back from origin, and
// fails unless it points at SHA. It does nothing when a release tag
// already points at SHA, or a later release holds it. A SHA that main has
// moved past is released all the same, and the next release counts from
// it: releases are made once a day, so no other run is coming for it. It
// refuses a SHA main does not hold at all, when it has something to
// release. Only origin's release tags count, never one the
// clone alone has. It never moves or deletes a tag.
//
// Exit codes:
//
//	0  released; or a release tag already points at SHA; or nothing a
//	   caller uses changed since the last release; or a later release holds
//	   SHA; or the dry run printed the release
//	1  refused or failed: SHA is not a commit here, or not on origin's main
//	   though it has something to release; origin has a release tag the
//	   clone has not fetched; the next version's tag is taken by another
//	   commit; the release was made but its tag does not point at SHA; or
//	   git or gh failed; stderr says which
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
	"syscall"

	"github.com/pisati-platform/ci/internal/execx"
	"github.com/pisati-platform/ci/internal/release"
)

const name = "pisati-release"

// fullSHA is the only form -sha takes: gh's --target and every comparison
// with origin's main need the whole commit SHA.
var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], execx.OS{}, execx.OS{}, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, git execx.Runner, gh execx.StdinRunner, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	sha := flags.String("sha", "", "the full `SHA` of the commit on main to release")
	dryRun := flags.Bool("dry-run", false, "print the version and notes, and release nothing")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	switch {
	case flags.NArg() > 0:
		complain(stderr, "unexpected argument %q", flags.Arg(0))
		flags.Usage()
		return 2
	case *sha == "":
		complain(stderr, "-sha is required")
		flags.Usage()
		return 2
	case !fullSHA.MatchString(*sha):
		complain(stderr, "-sha must be a full 40-character commit SHA, not %q", *sha)
		return 2
	}

	plan, err := release.Prepare(ctx, git, *sha)
	if err != nil {
		complain(stderr, "%v", err)
		return 1
	}
	switch {
	case plan.Released != "":
		return say(stdout, stderr, "%s is already released as %s: nothing to do\n", plan.SHA, plan.Released)
	case plan.ReleasedIn != "":
		return say(stdout, stderr, "%s is no longer main's tip (%s), and %s, a later release, holds it: nothing to do\n",
			plan.SHA, plan.Tip, plan.ReleasedIn)
	// Before the dry run's branch, so that a dry run says what a real one
	// does.
	case !plan.CallerVisible:
		return say(stdout, stderr, "nothing a caller uses changed since %s: no release\n", plan.Previous)
	}

	if *dryRun {
		if plan.Tip != plan.SHA && !plan.Superseded {
			complain(stderr, "%s is not on origin's main (%q), so a real run would refuse it", plan.SHA, plan.Tip)
		}
		return say(stdout, stderr, "%s\n\n%s", plan.Version, release.Notes(plan.Commits))
	}

	out, err := release.Create(ctx, git, gh, &plan)
	if err != nil {
		complain(stderr, "%v", err)
		return 1
	}
	return say(stdout, stderr, "%sreleased %s at %s\n", out, plan.Version, plan.SHA)
}

// say writes to stdout, and returns the exit code: 0, or 1 when the write
// failed.
func say(stdout, stderr io.Writer, format string, args ...any) int {
	if _, err := fmt.Fprintf(stdout, format, args...); err != nil {
		complain(stderr, "write the result: %v", err)
		return 1
	}
	return 0
}

// complain writes one line to stderr, after the command's name.
func complain(stderr io.Writer, format string, args ...any) {
	// A failed write to stderr leaves nowhere better to report it.
	_, _ = fmt.Fprintln(stderr, name+":", fmt.Sprintf(format, args...))
}

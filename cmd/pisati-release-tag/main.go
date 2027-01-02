// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Command pisati-release-tag prints the release tag that points at a
// commit, such as v1.4.0 or v1.0.0-rc.1, or nothing when none does.
//
// Usage:
//
//	pisati-release-tag -repo OWNER/NAME -sha SHA [-want TAG]
//
// It reads the tags of the public repository on github.com with git, and
// needs no clone and no token. With -want it fails unless TAG is the one
// that points at the commit.
//
// Exit codes:
//
//	0  the tag is on stdout, or stdout is empty because the commit is no
//	   release
//	1  -want's tag does not point at the commit, two release tags do, or
//	   git could not read the tags; stderr says which
//	2  the command line is wrong
package main

import (
	"bytes"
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
	"github.com/pisati-platform/ci/internal/releasetag"
)

const name = "pisati-release-tag"

var (
	repository = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	fullSHA    = regexp.MustCompile(`^[0-9a-f]{40}$`)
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
	sha := flags.String("sha", "", "the `commit`, in full")
	wanted := false
	want := ""
	flags.Func("want", "fail unless this `tag` points at the commit", func(v string) error {
		// Left empty by a step that found no version, it would pass on any
		// commit that is no release.
		if v == "" {
			return errors.New("want a tag")
		}
		wanted, want = true, v
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	switch {
	case flags.NArg() > 0:
		return misuse(stderr, "unexpected argument %q", flags.Arg(0))
	case !repository.MatchString(*repo):
		return misuse(stderr, "-repo %q is not owner/name", *repo)
	case !fullSHA.MatchString(*sha):
		return misuse(stderr, "-sha %q is not a full commit SHA", *sha)
	}

	tag, err := find(ctx, r, *repo, *sha)
	if err != nil {
		complain(stderr, "%v", err)
		return 1
	}
	if wanted && tag != want {
		complain(stderr, "%s does not point at %s, whose release tag is %q", want, *sha, tag)
		return 1
	}
	if tag == "" {
		return 0
	}
	if _, err = fmt.Fprintln(stdout, tag); err != nil {
		complain(stderr, "write the tag: %v", err)
		return 1
	}
	return 0
}

// find reads repo's tags and returns the release tag at sha.
func find(ctx context.Context, r execx.Runner, repo, sha string) (string, error) {
	res, err := r.Run(ctx, "git", "ls-remote", "--tags", "https://github.com/"+repo)
	if err != nil {
		return "", err
	}
	if res.Code != 0 {
		return "", fmt.Errorf("git ls-remote %s: exit status %d: %s", repo, res.Code, bytes.TrimSpace(res.Stderr))
	}
	return releasetag.Find(res.Stdout, sha)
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

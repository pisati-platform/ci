// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package verify

import (
	"context"
	_ "embed" // for the key Docker signs its images with
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/pisati-platform/ci/internal/execx"
)

// Rule is how one publisher's images are verified.
type Rule struct {
	// Prefix is the registry, or the part of one, whose every repository
	// the rule verifies, ending in a slash.
	Prefix string
	// Check verifies r, writing what the tool reports to log.
	Check func(ctx context.Context, t Tools, r Ref, log io.Writer) error
}

// Tools is what a [Rule] verifies with.
type Tools struct {
	// Cosign runs cosign.
	Cosign execx.Runner
	// DHIKey is the path to a file holding [DHIPublicKey], which cosign
	// verifies a dhi.io image against.
	DHIKey string
}

// matches reports whether name is a repository the rule verifies, without
// regard to case.
func (rule Rule) matches(name string) bool {
	name, prefix := strings.ToLower(name), strings.ToLower(rule.Prefix)
	return strings.HasPrefix(name, prefix) && len(name) > len(prefix)
}

// Table is every image a Containerfile may build from that is verified,
// and how: Docker Hardened Images, by cosign against Docker's public key.
// Any other image passes once it is pinned, but for pisati-platform's own:
// nothing here is built from one, so none is trusted.
var Table = []Rule{
	{Prefix: DHI, Check: dhiSigned},
}

const (
	// DHI is the registry of Docker Hardened Images.
	DHI = "dhi.io/"
	// organisation is where pisati-platform publishes its own images.
	organisation = "ghcr.io/pisati-platform/"
)

// DHIPublicKey is Docker's public key for Docker Hardened Images,
// dhi-2.pub as github.com/docker-hardened-images/keyring publishes it. It
// is committed, and verified against, rather than fetched: a key fetched
// at verify time is whatever the network serves.
//
//go:embed dhi-2.pub
var DHIPublicKey []byte

// DHIPublicKeySHA256 is the SHA-256 of [DHIPublicKey], in hex.
const DHIPublicKeySHA256 = "1d02bbccf149283ae6288d96264dcad3fb23ee1911d90324a48eab28e4cb8a5f"

var (
	// ErrUnlisted means an image of pisati-platform's own, which [Table]
	// names no way to verify.
	ErrUnlisted = errors.New("no image of pisati-platform's own may be built from")
	// ErrNotVerified means the tool did not verify the image as its
	// publisher's, or could not tell.
	ErrNotVerified = errors.New("not verified")
)

// Listed reports whether [Table] verifies r.
func Listed(r Ref) bool {
	_, ok := ruleFor(r.Name)
	return ok
}

// ruleFor returns the Rule that verifies the repository name.
func ruleFor(name string) (Rule, bool) {
	for _, rule := range Table {
		if rule.matches(name) {
			return rule, true
		}
	}
	return Rule{}, false
}

// NeedsDHI reports whether any of refs is a dhi.io image, which only a
// login to dhi.io can verify.
func NeedsDHI(refs []Ref) bool { return slices.ContainsFunc(refs, IsDHI) }

// IsDHI reports whether r is a dhi.io image, a Docker Hardened Image,
// without regard to case.
func IsDHI(r Ref) bool { return dhiRule.matches(r.Name) }

// dhiRule is the rule for dhi.io's images.
var dhiRule = Rule{Prefix: DHI}

// Verify verifies every one of refs that [Table] names, once each, and
// returns nil only when each passes. It refuses an image of
// pisati-platform's own. t.Cosign runs cosign; what it reports, on its
// stderr and then its stdout, goes to log.
//
// The error wraps [ErrUnlisted] or [ErrNotVerified] where one applies.
func Verify(ctx context.Context, t Tools, refs []Ref, log io.Writer) error {
	for _, r := range refs {
		if !Listed(r) && strings.HasPrefix(strings.ToLower(r.Name), organisation) {
			return fmt.Errorf("%w: line %d has %s", ErrUnlisted, r.Line, r)
		}
	}
	var done []string
	for _, r := range refs {
		rule, ok := ruleFor(r.Name)
		if !ok || slices.Contains(done, r.String()) {
			continue
		}
		if err := rule.Check(ctx, t, r, log); err != nil {
			return fmt.Errorf("%s: %w", r, err)
		}
		done = append(done, r.String())
	}
	return nil
}

// dhiSigned asks cosign whether Docker signed r with dhi-2.pub. It refuses
// when t.DHIKey names no file; cosign exits 10 for an image with no
// signature.
func dhiSigned(ctx context.Context, t Tools, r Ref, log io.Writer) error {
	if t.DHIKey == "" {
		return errors.New("no path to dhi-2.pub, the key that verifies a dhi.io image")
	}
	return cosignVerify(ctx, t, r, log, "cosign did not verify that Docker signed it with dhi-2.pub",
		"--key", t.DHIKey, "--experimental-oci11", r.String())
}

const (
	// tries is how many times cosign is run while it does not verify an
	// image.
	tries = 3
	// pause is the wait between two tries.
	pause = 5 * time.Second
)

// cosignVerify runs cosign verify with args for r, up to [tries] times,
// since a registry now and then fails for a moment, and logs each try that
// fails. Any status but 0 is tried again, whatever cosign says, and the
// last try's refusal is returned. A cosign that could not run, or whose
// context is done, is not tried again.
func cosignVerify(ctx context.Context, t Tools, r Ref, log io.Writer, refusal string, args ...string) error {
	args = append([]string{"verify"}, args...)
	for try := 1; ; try++ {
		err := report(ctx, t.Cosign, log, refusal, "cosign", args...)
		if !errors.Is(err, ErrNotVerified) {
			return err
		}
		if _, werr := fmt.Fprintf(log, "cosign verify try %d of %d failed: %s: %v\n", try, tries, r, err); werr != nil {
			return fmt.Errorf("write to the log: %w", werr)
		}
		if try == tries {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
}

// report runs a verification through runner, writes what it reported to
// log, and returns an error wrapping [ErrNotVerified], saying refusal,
// unless it exited 0.
func report(ctx context.Context, runner execx.Runner, log io.Writer, refusal, name string, args ...string) error {
	res, err := runner.Run(ctx, name, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %w", name, args[0], err)
	}
	if _, err = log.Write(res.Stderr); err == nil {
		_, err = log.Write(res.Stdout)
	}
	if err != nil {
		return fmt.Errorf("write %s's report: %w", name, err)
	}
	if res.Code != 0 {
		return fmt.Errorf("%w: %s: %s %s exited %d", ErrNotVerified, refusal, name, args[0], res.Code)
	}
	return nil
}

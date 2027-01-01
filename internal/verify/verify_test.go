// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package verify_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/pisati-platform/ci/internal/execx"
	"github.com/pisati-platform/ci/internal/verify"
)

var (
	distroless = verify.Ref{Name: "gcr.io/distroless/cc-debian13", Tag: "nonroot", Digest: other, Line: 7}
	golang     = verify.Ref{Name: "golang", Tag: "1.27.4-trixie", Digest: other, Line: 1}
	dhi        = verify.Ref{Name: "dhi.io/aspnetcore", Tag: "10.0.15-debian13", Digest: digest, Line: 2}
)

// dhiKey is the path Tools.DHIKey names in these tests.
const dhiKey = "/keys/dhi-2.pub"

// dhiArgv is the one cosign command that verifies dhi, in full.
var dhiArgv = []string{
	"cosign", "verify", "--key", dhiKey, "--experimental-oci11",
	"dhi.io/aspnetcore:10.0.15-debian13@" + digest,
}

// tried is the line logged after try n of 3 at verifying r, when cosign
// exited with code.
func tried(n int, r verify.Ref, code int) string {
	return fmt.Sprintf("cosign verify try %d of 3 failed: %s: not verified: cosign did not verify that Docker signed it with dhi-2.pub: cosign verify exited %d\n", n, r, code)
}

// dhiCosign is cosign verify --key answering with code and stderr.
func dhiCosign(code int, stderr string) execx.Call {
	return execx.Call{Argv: dhiArgv, Result: execx.Result{Code: code, Stderr: []byte(stderr)}}
}

func TestVerify(t *testing.T) {
	t.Parallel()

	const (
		docker   = "Docker signed it with dhi-2.pub"
		mismatch = "Error: no matching signatures: none of the expected identities matched what was in the certificate\n"
	)
	tests := []struct {
		name    string
		refs    []verify.Ref
		calls   []execx.Call
		wantErr error
		// wantMsg lists what the error message must contain.
		wantMsg []string
		wantLog string
		// noKey leaves Tools.DHIKey empty.
		noKey bool
	}{
		{
			// No image of pisati-platform's own is one to build from
			name:    "a-pisati-platform-image",
			refs:    []verify.Ref{{Name: "ghcr.io/pisati-platform/anything", Tag: "1", Digest: digest, Line: 3}},
			wantErr: verify.ErrUnlisted,
			wantMsg: []string{"ghcr.io/pisati-platform/anything", "line 3"},
		},
		{
			name:    "a-pisati-platform-image-in-capitals",
			refs:    []verify.Ref{{Name: "ghcr.io/Pisati-Platform/anything", Tag: "1", Digest: digest, Line: 3}},
			wantErr: verify.ErrUnlisted,
		},
		{
			// Another organisation, whose name only starts as ours does: an
			// outside image like any other
			name: "a-look-alike",
			refs: []verify.Ref{{Name: "ghcr.io/pisati-platformx/a", Tag: "1", Digest: digest, Line: 3}},
		},
		{
			// Pinned and outside the table: nothing to run
			name: "outside-images-only",
			refs: []verify.Ref{golang, distroless},
		},
		{
			name:  "dhi-beside-an-outside-image",
			refs:  []verify.Ref{golang, dhi},
			calls: []execx.Call{dhiCosign(0, "")},
		},
		{
			name:    "cosign-could-not-run",
			refs:    []verify.Ref{dhi},
			calls:   []execx.Call{{Argv: dhiArgv, Err: exec.ErrNotFound}},
			wantErr: exec.ErrNotFound,
		},
		{
			name:  "dhi-signed",
			refs:  []verify.Ref{dhi},
			calls: []execx.Call{dhiCosign(0, "")},
		},
		{
			// dhi.io now and then refuses a login it has just accepted
			name:    "dhi-signed-on-the-second-try",
			refs:    []verify.Ref{dhi},
			calls:   []execx.Call{dhiCosign(1, "401 Unauthorized\n"), dhiCosign(0, "")},
			wantLog: "401 Unauthorized\n" + tried(1, dhi, 1),
		},
		{
			// An image with no signature is exit 10. The last try's error is
			// the one returned
			name:    "dhi-not-signed",
			refs:    []verify.Ref{dhi},
			calls:   []execx.Call{dhiCosign(1, ""), dhiCosign(1, ""), dhiCosign(10, mismatch)},
			wantErr: verify.ErrNotVerified,
			wantMsg: []string{"exited 10", "dhi-2.pub", "dhi.io/aspnetcore"},
			wantLog: tried(1, dhi, 1) + tried(2, dhi, 1) + mismatch + tried(3, dhi, 10),
		},
		{
			name:    "dhi-without-a-key",
			refs:    []verify.Ref{dhi},
			noKey:   true,
			wantMsg: []string{"dhi-2.pub", "dhi.io/aspnetcore"},
		},
		{
			// One verification for a digest named twice
			name:  "dhi-twice",
			refs:  []verify.Ref{dhi, {Name: dhi.Name, Tag: dhi.Tag, Digest: dhi.Digest, Line: 5}},
			calls: []execx.Call{dhiCosign(0, "")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var log strings.Builder
			fake := execx.NewFake(t, tt.calls...)
			tools := verify.Tools{Cosign: fake, DHIKey: dhiKey}
			if tt.noKey {
				tools.DHIKey = ""
			}
			var err error
			// On synctest's clock, the wait between tries takes no time
			synctest.Test(t, func(t *testing.T) {
				err = verify.Verify(t.Context(), tools, tt.refs, &log)
			})
			if tt.wantErr == nil && tt.wantMsg == nil {
				if err != nil {
					t.Fatalf("Verify() error = %v, want nil", err)
				}
			} else {
				if err == nil {
					t.Fatal("Verify() error = nil, want an error")
				}
				if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
					t.Errorf("Verify() error = %v, want %v", err, tt.wantErr)
				}
				for _, s := range tt.wantMsg {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("Verify() error = %q, want it to contain %q", err, s)
					}
				}
			}
			if got := log.String(); got != tt.wantLog {
				t.Errorf("Verify() logged %q, want %q", got, tt.wantLog)
			}
		})
	}
}

func TestListed(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		r    verify.Ref
		want bool
	}{
		{distroless, false},
		{verify.Ref{Name: "ghcr.io/pisati-platform/anything"}, false},
		{golang, false},
		{dhi, true},
		{verify.Ref{Name: "dhi.io/dotnet", Tag: "10", Digest: digest}, true},
		{verify.Ref{Name: "dhi.io/"}, false},
		{verify.Ref{Name: "DHI.io/dotnet"}, true},
		{verify.Ref{Name: "dhi.io.example/x"}, false},
	} {
		if got := verify.Listed(tt.r); got != tt.want {
			t.Errorf("Listed(%s) = %t, want %t", tt.r.Name, got, tt.want)
		}
	}
}

// failingWriter fails every write.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("log gone") }

func TestVerifyUnwritableLog(t *testing.T) {
	t.Parallel()

	fake := execx.NewFake(t, dhiCosign(0, ""))
	err := verify.Verify(t.Context(), verify.Tools{Cosign: fake, DHIKey: dhiKey}, []verify.Ref{dhi}, failingWriter{})
	if err == nil || !strings.Contains(err.Error(), "log gone") {
		t.Fatalf("Verify() error = %v, want the failed write", err)
	}
}

func TestNeedsDHI(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		refs []verify.Ref
		want bool
	}{
		{"none", nil, false},
		{"others", []verify.Ref{distroless, golang}, false},
		{"one", []verify.Ref{golang, dhi}, true},
		{"upper-case", []verify.Ref{{Name: "DHI.io/dotnet", Tag: "10", Digest: digest}}, true},
	} {
		if got := verify.NeedsDHI(tt.refs); got != tt.want {
			t.Errorf("%s: NeedsDHI() = %t, want %t", tt.name, got, tt.want)
		}
	}
}

// TestIsDHI checks the one ref at a time that NeedsDHI asks about, which
// pisati-scan asks too, to know whose VEX documents to fetch: a dhi.io
// image in any case, and nothing that only starts or ends like one.
func TestIsDHI(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		ref  verify.Ref
		want bool
	}{
		{"dhi", dhi, true},
		{"upper-case", verify.Ref{Name: "DHI.io/dotnet", Tag: "10", Digest: digest}, true},
		{"distroless", distroless, false},
		{"docker-hub", golang, false},
		{"registry-alone", verify.Ref{Name: "dhi.io/", Tag: "10", Digest: digest}, false},
		{"another-host", verify.Ref{Name: "notdhi.io/aspnetcore", Tag: "10", Digest: digest}, false},
		{"a-path-under-another-host", verify.Ref{Name: "ghcr.io/dhi.io/aspnetcore", Tag: "10", Digest: digest}, false},
	} {
		if got := verify.IsDHI(tt.ref); got != tt.want {
			t.Errorf("%s: IsDHI(%s) = %t, want %t", tt.name, tt.ref, got, tt.want)
		}
	}
}

func TestDHIPublicKey(t *testing.T) {
	t.Parallel()

	sum := sha256.Sum256(verify.DHIPublicKey)
	if got := hex.EncodeToString(sum[:]); got != verify.DHIPublicKeySHA256 {
		t.Errorf("sha256 of DHIPublicKey = %s, want %s", got, verify.DHIPublicKeySHA256)
	}
}

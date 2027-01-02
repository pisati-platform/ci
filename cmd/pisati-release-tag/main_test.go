// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pisati-platform/ci/internal/execx"
)

const sha = "1111111111111111111111111111111111111111"

func TestRun(t *testing.T) {
	t.Parallel()
	read := func(res execx.Result) []execx.Call {
		return []execx.Call{{Argv: []string{"git", "ls-remote", "--tags", "https://github.com/pisati-platform/ci"}, Result: res}}
	}
	tagged := read(execx.Result{Stdout: []byte(sha + "\trefs/tags/v1.4.0\n")})
	at := []string{"-repo", "pisati-platform/ci", "-sha", sha}
	for name, tt := range map[string]struct {
		args       []string
		calls      []execx.Call
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		"tagged":            {args: at, calls: tagged, wantStdout: "v1.4.0\n"},
		"not tagged":        {args: at, calls: read(execx.Result{})},
		"the wanted tag":    {args: append(at, "-want", "v1.4.0"), calls: tagged, wantStdout: "v1.4.0\n"},
		"another tag":       {args: append(at, "-want", "v1.5.0"), calls: tagged, wantCode: 1, wantStderr: "v1.5.0"},
		"want and no tag":   {args: append(at, "-want", "v1.4.0"), calls: read(execx.Result{}), wantCode: 1, wantStderr: "v1.4.0"},
		"git failed":        {args: at, calls: read(execx.Result{Code: 128, Stderr: []byte("fatal: no")}), wantCode: 1, wantStderr: "fatal: no"},
		"an empty want":     {args: append(at, "-want", ""), wantCode: 2, wantStderr: "-want"},
		"a short commit":    {args: []string{"-repo", "pisati-platform/ci", "-sha", "1111"}, wantCode: 2, wantStderr: "-sha"},
		"not an owner/name": {args: []string{"-repo", "ci", "-sha", sha}, wantCode: 2, wantStderr: "-repo"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), tt.args, execx.NewFake(t, tt.calls...), &stdout, &stderr)
			if code != tt.wantCode || stdout.String() != tt.wantStdout || !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("run() = %d, stdout %q, stderr %q; want %d, %q, and stderr to say %q",
					code, stdout.String(), stderr.String(), tt.wantCode, tt.wantStdout, tt.wantStderr)
			}
		})
	}
}

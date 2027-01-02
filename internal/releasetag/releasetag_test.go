// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package releasetag_test

import (
	"testing"

	"github.com/pisati-platform/ci/internal/releasetag"
)

func TestFind(t *testing.T) {
	t.Parallel()
	const (
		a = "1111111111111111111111111111111111111111"
		b = "2222222222222222222222222222222222222222"
	)
	for name, tt := range map[string]struct {
		out, sha, want string
		wantErr        bool
	}{
		"no tag at all":                    {"", a, "", false},
		"the tag points at this commit":    {a + "\trefs/tags/v1.4.0\n", a, "v1.4.0", false},
		"the tag points at another commit": {b + "\trefs/tags/v1.4.0\n", a, "", false},
		"a candidate":                      {a + "\trefs/tags/v1.0.0-rc.1\n", a, "v1.0.0-rc.1", false},
		"a tag that is not a release":      {a + "\trefs/tags/nightly\n", a, "", false},
		"an annotated tag's commit line":   {b + "\trefs/tags/v2.0.0\n" + a + "\trefs/tags/v2.0.0^{}\n", a, "v2.0.0", false},
		"two release tags at one commit":   {a + "\trefs/tags/v1.0.0\n" + a + "\trefs/tags/v1.0.1\n", a, "", true},
		"not what git prints":              {"fatal: no such repository\n", a, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := releasetag.Find([]byte(tt.out), tt.sha)
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("Find() = %q, %v; want %q, an error: %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

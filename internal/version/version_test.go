package version

import "testing"

func TestChoose(t *testing.T) {
	for _, c := range []struct{ release, module, want string }{
		{"v0.1.1", "(devel)", "v0.1.1"}, // a release binary
		{"", "v0.1.1", "v0.1.1"},        // go install ...@v0.1.1
		{"", "(devel)", "dev"},          // go build
		{"", "", "dev"},
	} {
		if got := choose(c.release, c.module); got != c.want {
			t.Errorf("choose(%q, %q) = %q, want %q", c.release, c.module, got, c.want)
		}
	}
}

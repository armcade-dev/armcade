package cli

import (
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
)

func TestSystemsUse(t *testing.T) {
	dirs := testDirs(t)
	steps := []struct {
		args []string
		code errs.Code // "" when it succeeds
	}{
		{[]string{"systems", "use", "switch", "eden-nightly-gcc"}, ""},
		{[]string{"systems", "use", "ps9", "eden"}, errs.CodeNotFound},
		{[]string{"systems", "use", "switch", "cemu"}, errs.CodeNotFound},
		{[]string{"systems", "use", "switch"}, errs.CodeUsage},
		{[]string{"systems", "use", "switch", "--default"}, ""},
	}
	for _, s := range steps {
		r := runIn(t, dirs, append([]string{"--json"}, s.args...)...)
		if d := decode(t, r.stdout); (s.code == "" && !d.OK) || (s.code != "" && (d.Error == nil || d.Error.Code != s.code)) {
			t.Errorf("%v: got %+v, want code %q", s.args, d, s.code)
		}
	}
	if r := runIn(t, dirs, "systems", "list"); r.code != ExitOK || !containsAll(r.stdout, "SYSTEM", "switch", "default") {
		t.Errorf("after --default: %q", r.stdout)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

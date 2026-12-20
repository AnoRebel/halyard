package main

import (
	"strings"
	"testing"
)

// The drop round trip runs against the real server in
// server/internal/hub (TestEngineDrops); here, the command's own checks.
func TestDropCommandChecks(t *testing.T) {
	st := t.TempDir()
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"drop", "send"}, 2, "give files"},
		{[]string{"drop", "send", "--text", "x"}, 1, "drops need a server"},
		{[]string{"drop", "list"}, 1, "drops need a server"},
		{[]string{"drop", "get", "abc"}, 1, "drops need a server"},
		{[]string{"drop", "get", "https://example.com/d/ID"}, 1, "key (after #)"},
		{[]string{"drop", "get", "x", "--on-conflict", "merge"}, 2, "--on-conflict"},
	} {
		_, errOut, code := runCLI(t, st, tc.args...)
		msg := strings.ToLower(strings.Join(strings.Fields(errOut), " ")) // fang capitalizes and wraps
		if code != tc.code || !strings.Contains(msg, tc.want) {
			t.Errorf("%v: exit %d, want %d; %s", tc.args, code, tc.code, errOut)
		}
	}
}

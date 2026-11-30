package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestHelpExitCode(t *testing.T) {
	tests := []struct {
		args []string
		want int
	}{
		{[]string{"-h"}, 0},
		{[]string{"query", "-h"}, 0},
		{[]string{"query", "PETR4", "--help"}, 0},
		{[]string{"screen", "--help"}, 0},
		{[]string{"events", "replace", "-h"}, 0},
		{[]string{"events", "pending", "-h"}, 0},
		{[]string{"events", "coverage", "-h"}, 0},
		{[]string{"portfolio", "list", "-h"}, 0},
		{[]string{"rates", "coverage", "-h"}, 0},
		{[]string{"version", "-h"}, 0},
		{[]string{"query", "--does-not-exist"}, 2},
		{[]string{"events", "replace"}, 2},
		{[]string{"unknown"}, 2},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			args := append([]string{"--data", t.TempDir()}, tt.args...)
			var stdout, stderr bytes.Buffer
			if code := Main(args, &stdout, &stderr); code != tt.want {
				t.Errorf("exit = %d, want %d; stdout: %q; stderr: %q", code, tt.want, &stdout, &stderr)
			}
			if tt.want == 0 && !strings.Contains(strings.ToLower(stderr.String()+stdout.String()), "usage") {
				t.Errorf("no usage text; stdout: %q; stderr: %q", &stdout, &stderr)
			}
		})
	}
}

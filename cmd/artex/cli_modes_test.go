package main

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The remaining CLI modes (-rotate-secrets and -export-egress-guard-scope) are
// mutually exclusive; asking for both must fail before the server starts.
func TestCLIModeRejectsConflictingModes(t *testing.T) {
	if os.Getenv("ARTEX_TEST_CLI_CONFLICT") == "1" {
		flag.CommandLine = flag.NewFlagSet("artex", flag.ContinueOnError)
		os.Args = []string{"artex", "-rotate-secrets", "-export-egress-guard-scope"}
		os.Exit(run())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCLIModeRejectsConflictingModes$")
	cmd.Env = append(os.Environ(), "ARTEX_TEST_CLI_CONFLICT=1")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil || err == nil {
		t.Fatalf("expected mutually exclusive mode error, got %v: %s", err, output)
	}
	if want := "mutually exclusive modes"; !strings.Contains(string(output), want) {
		t.Fatalf("output %q does not contain %q", output, want)
	}
}

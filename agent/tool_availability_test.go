package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func resetToolAvailability() {
	toolAvailabilityCache.Lock()
	defer toolAvailabilityCache.Unlock()
	toolAvailabilityCache.localOK = false
	toolAvailabilityCache.local = ""
}

func fakeToolPATH(t *testing.T, names ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		// Windows treats a file as executable by its extension, so exec.LookPath
		// finds "nmap" only as "nmap.exe" (via PATHEXT); unix needs the exact
		// name with the executable bit set.
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

func TestRenderToolAvailability(t *testing.T) {
	t.Parallel()
	if got := renderToolAvailability(map[string]bool{}); got != "" {
		t.Fatalf("empty environment = %q, want empty", got)
	}
	if got := renderToolAvailability(map[string]bool{"not-a-tool": true}); got != "" {
		t.Fatalf("unknown tool = %q, want empty", got)
	}
	present := map[string]bool{"nmap": true, "httpx": true, "ffuf": true, "sqlmap": false}
	got := renderToolAvailability(present)
	for _, want := range []string{
		toolAvailabilityHeader,
		"Installed here: nmap, httpx, ffuf.",
		"gobuster (use ffuf)",
		"masscan (use nmap)",
		"nikto (use httpx)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "wpscan (use") {
		t.Errorf("suggested an absent substitute in:\n%s", got)
	}
	for _, unwanted := range []string{"nmap (use", "ffuf (use", "httpx (use", "subfinder (use", "hydra (use"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected reverse substitute %q in:\n%s", unwanted, got)
		}
	}
	if again := renderToolAvailability(present); again != got {
		t.Errorf("render is not deterministic:\n%q\nvs\n%q", got, again)
	}
}

func TestToolAvailabilityLocalMode(t *testing.T) {
	t.Cleanup(resetToolAvailability)
	resetToolAvailability()
	fakeToolPATH(t, "nmap")
	first := toolAvailabilityBlock(context.Background())
	if !strings.Contains(first, "Installed here: nmap.") || !strings.Contains(first, "masscan (use nmap)") {
		t.Fatalf("local block = %q, want nmap with its substitute", first)
	}
	fakeToolPATH(t, "ffuf")
	if cached := toolAvailabilityBlock(context.Background()); cached != first {
		t.Fatalf("local probe was not cached: %q vs %q", cached, first)
	}
	resetToolAvailability()
	second := toolAvailabilityBlock(context.Background())
	if !strings.Contains(second, "Installed here: ffuf.") {
		t.Fatalf("fresh local probe = %q, want ffuf installed", second)
	}
}

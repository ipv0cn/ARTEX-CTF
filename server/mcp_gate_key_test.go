package server

import "testing"

func TestMCPGateKeyCaseInsensitive(t *testing.T) {
	t.Parallel()
	if mcpGateKey("AliasSource") != mcpGateKey("aliassource") {
		t.Fatalf("expected case-insensitive mcpGateKey match, got %q vs %q", mcpGateKey("AliasSource"), mcpGateKey("aliassource"))
	}
	if mcpGateKey("  AliasSource \t ") != "aliassource" {
		t.Fatalf("unexpected trimmed mcpGateKey: %q", mcpGateKey("  AliasSource \t "))
	}
}

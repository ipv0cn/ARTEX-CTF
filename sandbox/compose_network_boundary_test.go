package sandbox

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// composeServiceNetworks reads the networks of one service from the text of a
// compose file (two-space indentation, as the repository's files use).
func composeServiceNetworks(t *testing.T, file, service string) []string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	inService, inNetworks := false, false
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		switch indent := len(line) - len(strings.TrimLeft(line, " ")); {
		case indent <= 2:
			inService, inNetworks = indent == 2 && trimmed == service+":", false
		case inService && indent == 4:
			inNetworks = trimmed == "networks:"
		case inService && inNetworks && strings.HasPrefix(trimmed, "- "):
			out = append(out, strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
		}
	}
	return out
}

// composeNetworkInternal reports whether the top-level network name of a
// compose file is declared with internal: true.
func composeNetworkInternal(t *testing.T, file, name string) bool {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	inNetworks, inNet := false, false
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		switch indent := len(line) - len(strings.TrimLeft(line, " ")); {
		case indent == 0:
			inNetworks, inNet = trimmed == "networks:", false
		case inNetworks && indent == 2:
			inNet = trimmed == name+":"
		case inNet && trimmed == "internal: true":
			return true
		}
	}
	return false
}

// composeNetworkDeclared reports whether the top-level network name is
// declared in a compose file.
func composeNetworkDeclared(t *testing.T, file, name string) bool {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	inNetworks := false
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		switch indent := len(line) - len(strings.TrimLeft(line, " ")); {
		case indent == 0:
			inNetworks = trimmed == "networks:"
		case inNetworks && indent == 2:
			if trimmed == name+":" {
				return true
			}
		}
	}
	return false
}

// The panel is on no task egress, capture or runner network: in the
// single-container topology those networks do not exist at all. artex joins
// only the default network and the internal ghidra-internal network, so no
// task proxy or operator-attached container can reach the panel (:8787) or the
// recording proxy (:8788) over a dedicated shared network.
func TestComposePanelNetworkBoundary(t *testing.T) {
	for _, file := range []string{"../docker-compose.yml"} {
		nets := composeServiceNetworks(t, file, "artex")
		if len(nets) == 0 {
			t.Fatalf("%s: no networks read for the artex service", file)
		}
		for _, gone := range []string{"runner-net", "egress-net", "capture-net"} {
			if slices.Contains(nets, gone) {
				t.Errorf("%s: the panel joins %s: %v", file, gone, nets)
			}
			if composeNetworkDeclared(t, file, gone) {
				t.Errorf("%s: network %s is still declared", file, gone)
			}
		}
		if !slices.Contains(nets, "default") {
			t.Errorf("%s: the panel does not join default: %v", file, nets)
		}
		if !slices.Contains(nets, "ghidra-internal") {
			t.Errorf("%s: the panel does not join ghidra-internal: %v", file, nets)
		}
		if !composeNetworkInternal(t, file, "ghidra-internal") {
			t.Errorf("%s: ghidra-internal is not declared internal: true", file)
		}
	}
}

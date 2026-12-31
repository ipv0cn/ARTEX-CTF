package agent

import (
	"context"
	"os/exec"
	"strings"
	"sync"
)

// toolAvailabilityHeader starts the code-owned runtime-tools block. The block is
// advisory, carries no target data, and is omitted when no recognized tool
// resolves so prompts without tools stay byte-for-byte unchanged.
const toolAvailabilityHeader = "[Runtime tools: checked in this environment, not a target fact.]"

// recognizedTools are the external security tools a worker may reach for. The
// order is the order the block lists them in, so output stays deterministic.
var recognizedTools = []string{
	"nmap", "nuclei", "httpx", "subfinder", "katana", "bbot",
	"ffuf", "dalfox", "sqlmap",
	"hydra", "ncrack", "john", "hashcat", "sshpass", "ssh-audit",
	"whois", "dig", "arp-scan", "netdiscover", "fping",
	"nikto", "gobuster", "feroxbuster", "dirb", "wfuzz",
	"wpscan", "masscan", "amass", "medusa", "dnsrecon",
	"nbtscan", "msfconsole", "searchsploit",
}

// toolSubstitutes maps a missing tool to installed tools that cover the same
// ground, in preference order. Only an installed substitute is suggested.
var toolSubstitutes = map[string][]string{
	"nikto":       {"nuclei", "httpx"},
	"gobuster":    {"ffuf"},
	"feroxbuster": {"ffuf"},
	"dirb":        {"ffuf"},
	"wfuzz":       {"ffuf"},
	"wpscan":      {"nuclei"},
	"masscan":     {"nmap"},
	"amass":       {"subfinder"},
	"medusa":      {"hydra", "ncrack"},
	"dnsrecon":    {"dig", "bbot"},
}

// toolAvailabilityCache holds the local probe result for the life of the
// process.
var toolAvailabilityCache = struct {
	sync.Mutex
	localOK bool
	local   string
}{}

// toolAvailabilityBlock returns the worker-prompt block for the tools present
// on the local PATH.
func toolAvailabilityBlock(_ context.Context) string {
	return localToolAvailability()
}

func localToolAvailability() string {
	toolAvailabilityCache.Lock()
	defer toolAvailabilityCache.Unlock()
	if !toolAvailabilityCache.localOK {
		toolAvailabilityCache.local = renderToolAvailability(probeTools(exec.LookPath))
		toolAvailabilityCache.localOK = true
	}
	return toolAvailabilityCache.local
}

// probeTools reports which recognized tools exist for a lookup function.
func probeTools(lookPath func(string) (string, error)) map[string]bool {
	present := make(map[string]bool, len(recognizedTools))
	for _, name := range recognizedTools {
		if _, err := lookPath(name); err == nil {
			present[name] = true
		}
	}
	return present
}

// renderToolAvailability renders the block from a presence map. It is pure so
// tests cover every environment without probing a host or runner.
func renderToolAvailability(present map[string]bool) string {
	var have, missing []string
	for _, name := range recognizedTools {
		if present[name] {
			have = append(have, name)
			continue
		}
		entry := name
		for _, alt := range toolSubstitutes[name] {
			if present[alt] {
				entry += " (use " + alt + ")"
				break
			}
		}
		missing = append(missing, entry)
	}
	if len(have) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n")
	b.WriteString(toolAvailabilityHeader)
	b.WriteString("\nInstalled here: ")
	b.WriteString(strings.Join(have, ", "))
	b.WriteString(".\n")
	if len(missing) > 0 {
		b.WriteString("Not installed: ")
		b.WriteString(strings.Join(missing, ", "))
		b.WriteString(". Do not run these; use the installed equivalent or report the missing dependency.\n")
	}
	b.WriteString("Custom shell commands stay available for anything else.")
	return b.String()
}

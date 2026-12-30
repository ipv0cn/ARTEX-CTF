//go:build linux

// Behavioral reconstruction of ARTEX 0.4.8 licensing/integrity_linux.go.
package licensing

import (
	"os"
	"strings"
)

// runningProcessNames lists /proc/<pid>/comm entries.
func runningProcessNames() []string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || e.Name()[0] < '0' || e.Name()[0] > '9' {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/comm")
		if err != nil {
			continue
		}
		if name := strings.ToLower(strings.TrimSpace(string(data))); name != "" {
			names = append(names, name)
		}
	}
	return names
}

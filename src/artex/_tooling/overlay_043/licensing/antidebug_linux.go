//go:build linux

// Behavioral reconstruction of ARTEX 0.4.8 licensing/antidebug_linux.go.
package licensing

import (
	"os"
	"strconv"
	"strings"
)

// debuggerPresentPlatform inspects TracerPid in /proc/self/status.
func debuggerPresentPlatform() bool {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "TracerPid:") {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "TracerPid:")))
		return err == nil && pid != 0
	}
	return false
}

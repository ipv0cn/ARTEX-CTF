//go:build !linux

// Non-linux fallback: no ptrace check.
package licensing

func debuggerPresentPlatform() bool { return false }

//go:build !linux

// Non-linux fallback: process probing is only implemented on linux.
package licensing

func runningProcessNames() []string { return nil }

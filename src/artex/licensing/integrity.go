// Behavioral reconstruction of ARTEX 0.4.8 licensing/integrity.go.
package licensing

import (
	"reflect"
	"time"
	"unsafe"
)

// integrityProbes are the functions whose entry bytes are checked for a
// debugger / trampoline patch.
var integrityProbes = []any{
	DebuggerPresent,
	debuggerPresentPlatform,
	Verify,
	NormalizeIDs,
}

// IntegrityViolated reports whether any critical function starts with a shape
// that looks like a patched trampoline.
func IntegrityViolated() bool {
	for _, probe := range integrityProbes {
		pc := reflect.ValueOf(probe).Pointer()
		if pc == 0 {
			continue
		}
		if looksLikeTrampoline(uintptr(pc)) {
			return true
		}
	}
	return false
}

// looksLikeTrampoline inspects the first bytes of a function. It flags:
// ret / jmp / short-jmp, `mov eax, imm32; ret`, and `xor eax,eax`-style stubs.
func looksLikeTrampoline(pc uintptr) bool {
	b := *(*byte)(unsafe.Pointer(pc))
	switch b {
	case 0xC3, 0xE9, 0xEB:
		return true
	case 0xB8:
		return *(*byte)(unsafe.Pointer(pc + 5)) == 0xC3
	case 0x31:
		b2 := *(*byte)(unsafe.Pointer(pc + 1))
		return b2 == 0xC0 || b2 == 0xD2
	}
	return false
}

// HostileToolPresent is the exported wrapper used by the server package.
func HostileToolPresent() bool { return hostileToolScan() }

// hostileToolScan reports whether any known RE/debugging tool is running.
func hostileToolScan() bool {
	procs := runningProcessNames()
	for _, name := range procs {
		for _, tool := range hostileTools {
			// The release build accepts both "ida" and "ida.exe".
			if name == tool || name == tool+".exe" {
				return true
			}
		}
	}
	return false
}

// hostileTools is the process-name list baked into the binary.
var hostileTools = []string{
	"x64dbg", "x32dbg", "ollydbg", "windbg", "cdb", "immunity", "ida", "ida64",
	"idaq", "idaq64", "ghidra", "radare2", "rizin", "r2", "cutter", "dnspy",
	"dnspy-x86", "ilspy", "scylla", "scyllahide", "frida", "frida-server",
	"objection", "cheatengine", "cheatengine-x86_64", "apimonitor", "apispy",
	"processhacker", "systeminformer", "pesieve", "hollows_hunter",
}

// Anomaly bookkeeping. The release binary keeps a count plus the first-hit
// timestamp; eight signals (or twenty minutes after the first) trip the alarm.
var (
	anomalyCount   int
	anomalyFirstAt int64 // unix nanoseconds of the first recorded anomaly
)

// NoteAnomaly records a suspicious-environment signal (debugger / patched code
// / hostile tooling).
func NoteAnomaly() {
	now := time.Now().UnixNano()
	if anomalyCount == 0 {
		anomalyFirstAt = now
	}
	if anomalyCount < 1<<20 {
		anomalyCount++
	}
}

// ResetAnomaly clears the counters after a successful re-check.
func ResetAnomaly() {
	anomalyCount = 0
	anomalyFirstAt = 0
}

// AnomalyTripped reports whether too many anomaly signals accumulated, or the
// first one is older than the 20 minute grace window.
func AnomalyTripped() bool {
	if anomalyCount >= 8 {
		return true
	}
	if anomalyCount <= 0 || anomalyFirstAt == 0 {
		return false
	}
	return time.Now().UnixNano()-anomalyFirstAt > int64(20*60)*1_000_000_000
}

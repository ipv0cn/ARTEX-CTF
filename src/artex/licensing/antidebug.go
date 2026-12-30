// Behavioral reconstruction of ARTEX 0.4.8 licensing/antidebug.go.
package licensing

// DebuggerPresent reports a live debugger. The platform variant is empty on
// non-linux builds, so this degrades to false there.
func DebuggerPresent() bool {
	return debuggerPresentPlatform()
}

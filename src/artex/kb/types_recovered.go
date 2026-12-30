// RECOVERED 0.4.8 DELTA (0.4.3 authoritative source + binary-derived structure).
// Package/file/function layout from Go pclntab; bodies not ported yet are stubs.
// Evidence: _reverse/decomp/ and _reverse/asm/.
package kb

type row struct {
	id      int64
	title   string
	cve     string
	comp    string
	vers    string
	tags    string
	desc    string
	content string
}

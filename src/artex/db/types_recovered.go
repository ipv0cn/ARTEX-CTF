// RECOVERED 0.4.8 DELTA (0.4.3 authoritative source + binary-derived structure).
// Package/file/function layout from Go pclntab; bodies not ported yet are stubs.
// Evidence: _reverse/decomp/ and _reverse/asm/.
package db

type VulnClassStat struct {
	VulnClass string  `json:"vuln_class"`
	Total     int     `json:"total"`
	Confirmed int     `json:"confirmed"`
	Rate      float64 `json:"rate"`
}

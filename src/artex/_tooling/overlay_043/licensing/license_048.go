// Behavioral reconstruction of the 0.4.8 licensing/license.go additions.
// Evidence: _re/asm/licensing/*.S and the 0.4.8 pclntab.
package licensing

import "strings"

// ExpiresText renders the expiry date (perpetual licences keep the zero time).
func (c *Claims) ExpiresText() string {
	if c.Expires.IsZero() {
		return "永久"
	}
	return c.Expires.Format("2006-01-02")
}

// MatchesDevice reports whether this machine id is bound by the licence.
// An empty machine field accepts every device.
func (c *Claims) MatchesDevice(deviceID string) bool {
	return matchesBound(c.Machine, deviceID)
}

// MatchesMAC reports whether mac is bound by the licence.
func (c *Claims) MatchesMAC(mac string) bool {
	return matchesBound(c.MAC, mac)
}

// matchesBound compares one bound value (comma-separated) against a live value.
// Empty bound accepts anything; empty live value never matches.
func matchesBound(bound, value string) bool {
	bound = strings.TrimSpace(bound)
	if bound == "" {
		return true
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, part := range strings.Split(bound, ",") {
		if strings.EqualFold(strings.TrimSpace(part), value) {
			return true
		}
	}
	return false
}

// NormalizeIDs uppercases, trims and de-duplicates an identifier list split on
// the same separators the vendor tool uses.
func NormalizeIDs(raw string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, 4)
	for _, field := range strings.FieldsFunc(raw, isIDSeparator) {
		field = strings.ToUpper(strings.TrimSpace(field))
		if field == "" {
			continue
		}
		if _, dup := seen[field]; dup {
			continue
		}
		seen[field] = struct{}{}
		out = append(out, field)
	}
	return out
}

// isIDSeparator mirrors licensing.NormalizeIDs.func1: tab, LF, CR, space,
// comma, semicolon, the CJK enumeration comma (U+3001) and full-width comma
// (U+FF0C). Notably ':' is NOT a separator in 0.4.8.
func isIDSeparator(r rune) bool {
	switch r {
	case '\t', '\n', '\r', ' ', ',', ';', '、', '，':
		return true
	}
	return false
}

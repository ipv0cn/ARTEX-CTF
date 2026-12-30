// 0.4.8 pclntab flattened name of MatchRule.matches.
package honeydetect

// MatchRulematches is the flattened pclntab name of MatchRule.matches.
func MatchRulematches(r MatchRule, v ServiceView) bool { return r.matches(v) }

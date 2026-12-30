package db

// 0.4.8 符号清单里有若干条目是 pclntab 里“接收者+方法名”被拼在一起的产物
// （如 (*ActivitySessionFilter).cond 被记成 ActivitySessionFiltercond）。它们
// 的真实实现已在 0.4.3 源码中以方法形式存在；这里保留同名薄包装，既让清单
// 中的符号有真实实现（不落成 panic 桩），也避免改变原有调用路径。
//
// 编译器生成的两个闭包包装（DB.GetFindingTraffic1 / DB.SetFindingReportVersionByNodeID1）
// 不属于源码函数，未在此重复定义。

import "time"

func AssetInterceptRuleReason(r AssetInterceptRule) string { return r.Reason() }

func AssetInterceptHitDescribe(h AssetInterceptHit) string { return h.Describe() }

func ActivitySessionFiltercond(f ActivitySessionFilter, argStart int) (string, []any) {
	return f.cond(argStart)
}

func FindingFilterwhere(f FindingFilter) (string, []any) { return f.where() }

func NotificationDeliveryFilterwhere(f NotificationDeliveryFilter) (string, []any) {
	return f.where()
}

func TrafficEvidenceSnapshotNormalize(s TrafficEvidenceSnapshot) TrafficEvidenceSnapshot {
	return s.Normalize()
}

func RetryRuleInterval(r RetryRule) time.Duration { return r.Interval() }

func RetryRuleOr(r RetryRule, fallback RetryRule) RetryRule { return r.Or(fallback) }

func RetryRuleClamped(r RetryRule) RetryRule { return r.Clamped() }

func RetryOverrideClamped(o RetryOverride) RetryOverride { return o.Clamped() }

func LLMRetryPolicyClamped(p LLMRetryPolicy) LLMRetryPolicy { return p.Clamped() }

func scopeBasesbelongs(sb scopeBases, domain, ip string) bool { return sb.belongs(domain, ip) }

package db

// 0.4.8 db/severity_floor.go: 按漏洞类别设置漏洞等级下限。
// 证据: db.FloorSeverity (0xcfd440)、db.map.init.3 常量表、db.init 的
// severityRank 映射 (info=0 low=1 medium=2 high=3 critical=4)。

import "strings"

// severityFloorByVulnClass 是归一化 vulnclass → 最低 severity 的表。
// 键与 0.4.8 二进制 map.init.3 完全一致。
var severityFloorByVulnClass = map[string]string{
	"cmdi":        "critical",
	"deser":       "critical",
	"ssti":        "critical",
	"upload":      "high",
	"lfi":         "high",
	"sqli":        "high",
	"xxe":         "high",
	"auth-bypass": "high",
	"privesc":     "high",
	"ssrf":        "medium",
	"info-leak":   "low",
}

// FloorSeverity 把某类漏洞的等级抬到该类别的下限：
//   - vulnClass 经 NormalizeVulnClass 归一后查表；未知类别不抬升。
//   - severity 统一小写并去空白；空值视为 medium。
//   - 仅当下限高于给定等级时返回下限。
func FloorSeverity(vulnClass, sev string) string {
	sev = strings.ToLower(strings.TrimSpace(sev))
	if sev == "" {
		sev = "medium"
	}
	floor, ok := severityFloorByVulnClass[NormalizeVulnClass(vulnClass)]
	if !ok {
		return sev
	}
	if severityRank(floor) > severityRank(sev) {
		return floor
	}
	return sev
}

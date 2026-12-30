package db

// 0.4.8 findings 聚合新增：VulnClassStats。
// 证据: db.(*DB).VulnClassStats (0xce1500)，SQL 常量 0x13b4041，
// 返回 map[string]*VulnClassStat（mapassign_faststr, maptype 0x2ca0778）。

// VulnClassStats 按 vulnclass 聚合漏洞统计。与 0.4.8 一致：
//   - 空 vulnclass 的行跳过；
//   - Total 为 confirmed + false_positive（已判定总数）；
//   - Rate 为 confirmed / Total（Total>0 时）。
func (d *DB) VulnClassStats() (map[string]*VulnClassStat, error) {
	rows, err := d.Query(`
SELECT
		COALESCE(vulnclass, ''),
		COUNT(*),
		COUNT(*) FILTER (WHERE status = 'confirmed'),
		COUNT(*) FILTER (WHERE status = 'false_positive')
		FROM findings
		GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*VulnClassStat{}
	for rows.Next() {
		var vulnClass string
		var total, confirmed, falsePositive int
		if err := rows.Scan(&vulnClass, &total, &confirmed, &falsePositive); err != nil {
			return nil, err
		}
		if vulnClass == "" {
			continue
		}
		decided := confirmed + falsePositive
		s := &VulnClassStat{
			VulnClass: vulnClass,
			Total:     decided,
			Confirmed: confirmed,
		}
		if decided > 0 {
			s.Rate = float64(confirmed) / float64(decided)
		}
		out[vulnClass] = s
	}
	return out, rows.Err()
}

package db

// 0.4.8 资产查询新增：QueryLiveByType。
// 证据: db.(*AssetStore).QueryLiveByType (0xc82ea0)，SQL 常量取自
// 0x13e6371 (len 0x44a)，与 QueryByType 相同但过滤掉“所属任务已全部删除”的资产。

// QueryLiveByType 返回某类型下仍有效的资产：task_ids 为空，或至少一个所属
// 任务未软删除。排序/分页与 QueryByType 一致。
func (s *AssetStore) QueryLiveByType(typ string, limit, offset int) ([]*Asset, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.Query(`
SELECT id, type, company_id, array_to_json(task_ids)::text,
       COALESCE(domain,''), COALESCE(root_domain,''), COALESCE(ip,''),
       COALESCE(c_segment::text,''), port,
       COALESCE(icp,''), array_to_json(bound_domains)::text, array_to_json(open_ports)::text, COALESCE(record_type,''),
       array_to_json(record_value)::text, COALESCE(bundle_id,''), COALESCE(app_name,''),
       COALESCE(category,''), COALESCE(app_description,''), COALESCE(app_icp,''),
       COALESCE(url,''), COALESCE(service_type,''), COALESCE(service_name,''),
       COALESCE(favicon_mmh3,''), status_code, content_length,
       COALESCE(page_title,''), array_to_json(technologies)::text, array_to_json(auth)::text,
       COALESCE(method,''), array_to_json(params)::text, extra, last_seen::text,
       honeypot_score, COALESCE(honeypot_evidence,'')
FROM assets a
WHERE type = $1
  AND NOT (
    COALESCE(array_length(a.task_ids, 1), 0) > 0
    AND NOT EXISTS (
      SELECT 1 FROM tasks t
      WHERE t.id = ANY(a.task_ids) AND t.deleted_at IS NULL
    )
  )
ORDER BY last_seen DESC, id DESC
LIMIT $2 OFFSET $3`, typ, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

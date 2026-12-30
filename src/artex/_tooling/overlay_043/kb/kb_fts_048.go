// Behavioral reconstruction of the 0.4.8 kb FTS maintenance and Windows path
// sanitising additions. Evidence: _re/asm/kb/*.S and kb decompilation.
package kb

import (
	"context"
	"fmt"
	"strings"
)

type rebuildRow struct {
	id               int64
	title, cve       string
	comp, vers, tags string
	desc, content    string
}

// RebuildFTS recreates every poc_fts row and returns the number indexed.
func (c *Client) RebuildFTS() (int, error) {
	if c == nil || c.db == nil {
		return 0, fmt.Errorf("知识库未启用")
	}
	ctx := context.Background()
	rows, err := c.db.QueryContext(ctx, "SELECT id, COALESCE(title,''), COALESCE(cve,''),\n"+
		"\t\tCOALESCE(component,''), COALESCE(versions,''), COALESCE(tags,''),\n"+
		"\t\tCOALESCE(description,''), COALESCE(content,'') FROM poc")
	if err != nil {
		return 0, fmt.Errorf("读取知识库失败: %w", err)
	}
	var items []rebuildRow
	for rows.Next() {
		var r rebuildRow
		if err := rows.Scan(&r.id, &r.title, &r.cve, &r.comp, &r.vers, &r.tags, &r.desc, &r.content); err != nil {
			rows.Close()
			return 0, fmt.Errorf("遍历知识库失败: %w", err)
		}
		items = append(items, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM poc_fts"); err != nil {
		return 0, fmt.Errorf("清空索引失败: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO poc_fts(poc_id, title, cve, component, versions, tags, description, content) VALUES (?,?,?,?,?,?,?,?)")
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	for _, r := range items {
		if _, err := stmt.ExecContext(ctx, ftsPocID(r.id), r.title, r.cve, r.comp, r.vers, r.tags, r.desc, r.content); err != nil {
			return 0, fmt.Errorf("写入索引失败（id=%d）: %w", r.id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(items), nil
}

// CleanupFTS removes orphan index rows and returns the number removed.
func (c *Client) CleanupFTS() (int, error) {
	if c == nil || c.db == nil {
		return 0, fmt.Errorf("知识库未启用")
	}
	ctx := context.Background()
	var before int
	if err := c.db.QueryRowContext(ctx, "SELECT count(*) FROM poc_fts").Scan(&before); err != nil {
		return 0, err
	}
	res, err := c.db.ExecContext(ctx, "DELETE FROM poc_fts WHERE NOT EXISTS (\n"+
		"\t\tSELECT 1 FROM poc WHERE CAST(poc.id AS TEXT) = poc_fts.poc_id\n"+
		"\t)")
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return 0, nil
	}
	var after int
	_ = c.db.QueryRowContext(ctx, "SELECT count(*) FROM poc_fts").Scan(&after)
	return before - after, nil
}

// ClearAll deletes every entry plus the FTS index and vacuums the database.
func (c *Client) ClearAll() (int, error) {
	if c == nil || c.db == nil {
		return 0, fmt.Errorf("知识库未启用")
	}
	ctx := context.Background()
	var n int
	if err := c.db.QueryRowContext(ctx, "SELECT count(*) FROM poc").Scan(&n); err != nil {
		return 0, err
	}
	if _, err := c.db.ExecContext(ctx, "DELETE FROM poc"); err != nil {
		return 0, fmt.Errorf("清空条目失败: %w", err)
	}
	if _, err := c.db.ExecContext(ctx, "DELETE FROM poc_fts"); err != nil {
		return n, fmt.Errorf("清空全文索引失败: %w", err)
	}
	_, _ = c.db.ExecContext(ctx, "VACUUM")
	return n, nil
}

var winReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// sanitizeWinName makes one path component safe on Windows.
func sanitizeWinName(s string) string {
	s = strings.TrimRight(s, ". ")
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	base := strings.ToUpper(strings.Split(out, ".")[0])
	if winReserved[base] {
		out = "_" + out
	}
	if out == "" {
		out = "_"
	}
	return out
}

// SanitizeRelPathWindows sanitises every component of a relative path.
func SanitizeRelPathWindows(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = sanitizeWinName(part)
	}
	return strings.Join(parts, "/")
}

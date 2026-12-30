// Reconstructed knowledge-base backup utilities for ARTEX 0.4.8.
package server

import (
	"archive/zip"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Autumn-27/artex/kb"
)

// writeFileFromReader copies r into path.
func writeFileFromReader(path string, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// unzipTo extracts a zip safely under dst.
func unzipTo(zipPath, dst string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	if len(zr.File) > 20000 {
		return fmt.Errorf("压缩包内文件过多（超过 %d）", 20000)
	}
	dstClean := filepath.Clean(dst)
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		name = filepath.Clean(name)
		if name == "." || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			continue
		}
		target := filepath.Join(dstClean, name)
		if !strings.HasPrefix(target, dstClean+string(os.PathSeparator)) && target != dstClean {
			continue
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

// readBundleFromDB reads a knowledge.db snapshot into an export bundle.
func readBundleFromDB(dbPath string) (*kb.ExportBundle, error) {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		return nil, fmt.Errorf("打开备份库失败: %w", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT COUNT(1) FROM sqlite_master WHERE type='table' AND name='poc'").Scan(&n); err != nil {
		return nil, fmt.Errorf("读表结构失败: %w", err)
	}
	if n == 0 {
		return nil, fmt.Errorf("这个 db 里没有 poc 表，不是知识库备份")
	}
	rows, err := db.Query("SELECT code, title,\n" +
		"\t\tCOALESCE(kind,''), COALESCE(category,''), COALESCE(cve,''),\n" +
		"\t\tCOALESCE(component,''), COALESCE(versions,''), COALESCE(severity,''),\n" +
		"\t\tCOALESCE(language,''), COALESCE(source,''), COALESCE(source_url,''),\n" +
		"\t\tCOALESCE(description,''), COALESCE(usage,''), COALESCE(content,''),\n" +
		"\t\tCOALESCE(tags,''),\n" +
		"\t\tCOALESCE(verified,0), COALESCE(verified_note,''),\n" +
		"\t\tCOALESCE(created_at,''), COALESCE(updated_at,'')\n" +
		"\t\tFROM poc ORDER BY code")
	if err != nil {
		return nil, fmt.Errorf("读取备份库失败: %w", err)
	}
	defer rows.Close()
	bundle := &kb.ExportBundle{
		Schema:     "artex-kb-export",
		Version:    1,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
	}
	pocsDir := filepath.Join(filepath.Dir(dbPath), "pocs")
	for rows.Next() {
		var (
			e        kb.ExportEntry
			content  string
			verified string
		)
		if err := rows.Scan(&e.Code, &e.Title, &e.Kind, &e.Category, &e.CVE,
			&e.Component, &e.Versions, &e.Severity, &e.Language, &e.Source, &e.SourceURL,
			&e.Description, &e.Usage, &content, &e.Tags, &verified, &e.VerifiedNote,
			&e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, fmt.Errorf("读取备份库失败: %w", err)
		}
		e.Verified = verified == "1" || strings.EqualFold(verified, "true")
		if strings.TrimSpace(content) == "" {
			content, e.Filename = readPocBodyFrom(pocsDir, e.Code)
		}
		e.Content = content
		bundle.Entries = append(bundle.Entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取备份库失败: %w", err)
	}
	bundle.Count = len(bundle.Entries)
	bundle.Source = "backup"
	return bundle, nil
}

// readPocBodyFrom finds the first readable PoC body under pocs/<code>.
func readPocBodyFrom(pocsDir, code string) (string, string) {
	code = strings.TrimSpace(code)
	if code == "" {
		return "", ""
	}
	dir := filepath.Join(pocsDir, code)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		switch ext {
		case ".js", ".md", ".py", ".sh", ".txt", ".yml", ".java", ".yaml", ".http", ".json":
		default:
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		return string(data), e.Name()
	}
	return "", ""
}

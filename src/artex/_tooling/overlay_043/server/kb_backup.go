// Reconstructed knowledge-base backup/restore handlers for ARTEX 0.4.8.
package server

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Autumn-27/artex/kb"
)

func (r *Server) kbBackupDir() (string, error) {
	client := r.kb
	if client == nil {
		return "", fmt.Errorf("找不到知识库目录")
	}
	dir := client.Dir()
	if strings.TrimSpace(dir) == "" {
		return "", fmt.Errorf("找不到知识库目录")
	}
	out := filepath.Join(dir, "kb-backups")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", fmt.Errorf("创建备份目录失败: %w", err)
	}
	return out, nil
}

// kbBackupList handles GET /api/kb/backups.
func (r *Server) kbBackupList(w http.ResponseWriter, _ *http.Request) {
	if r.kb == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "知识库未启用"})
		return
	}
	dir, err := r.kbBackupDir()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	infos := make([]kbBackupInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		infos = append(infos, kbBackupInfo{
			Name:      name,
			Size:      info.Size(),
			CreatedAt: info.ModTime().Format(time.RFC3339),
		})
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].CreatedAt > infos[j].CreatedAt })
	writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "backups": infos})
}

// kbBackupCreate handles POST /api/kb/backups.
func (r *Server) kbBackupCreate(w http.ResponseWriter, req *http.Request) {
	if r.kb == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "知识库未启用"})
		return
	}
	dir, err := r.kbBackupDir()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	name := "kb-backup-" + time.Now().Format("20060102-150405") + ".zip"
	zipPath := filepath.Join(dir, name)
	if _, err := os.Stat(zipPath); err == nil {
		name = "kb-backup-" + time.Now().Format("20060102-150405.000") + ".zip"
		zipPath = filepath.Join(dir, name)
	}
	tmp, err := os.MkdirTemp("", "kb-backup-*")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "创建临时目录失败: " + err.Error()})
		return
	}
	defer os.RemoveAll(tmp)
	srcDB := filepath.Join(r.kb.Dir(), "knowledge.db")
	snap := filepath.Join(tmp, "knowledge.db")
	db, err := sql.Open("sqlite", "file:"+srcDB+"?mode=ro")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "打开知识库失败: " + err.Error()})
		return
	}
	_, execErr := db.ExecContext(context.Background(), "VACUUM INTO ?", snap)
	db.Close()
	if execErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "生成快照失败: " + execErr.Error()})
		return
	}
	pocs := filepath.Join(r.kb.Dir(), "pocs")
	if err := zipBackup(zipPath, snap, "knowledge.db", pocs); err != nil {
		_ = os.Remove(zipPath)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "打包失败: " + err.Error()})
		return
	}
	info, err := os.Stat(zipPath)
	if err != nil {
		_ = os.Remove(zipPath)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "备份文件不可读: " + err.Error()})
		return
	}
	removed := r.pruneKBBBackups(dir)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "name": name, "size": info.Size(), "dir": dir, "removed": removed,
	})
}

// zipBackup writes dbPath plus every file under pocsDir into dst.
func zipBackup(dst, dbPath, entryName, pocsDir string) error {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	if err := addFileToZip(zw, entryName, dbPath); err != nil {
		_ = zw.Close()
		return err
	}
	if info, err := os.Stat(pocsDir); err == nil && info.IsDir() {
		base := filepath.Dir(pocsDir)
		err := filepath.Walk(pocsDir, func(path string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if fi.IsDir() {
				return nil
			}
			rel, rerr := filepath.Rel(base, path)
			if rerr != nil {
				return rerr
			}
			return addFileToZip(zw, filepath.ToSlash(rel), path)
		})
		if err != nil {
			_ = zw.Close()
			return err
		}
	}
	return zw.Close()
}

// addFileToZip appends one file with the given archive name.
func addFileToZip(zw *zip.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = name
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

// pruneKBBBackups keeps the newest 20 archives.
func (r *Server) pruneKBBBackups(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			names = append(names, e.Name())
		}
	}
	if len(names) <= 20 {
		return 0
	}
	sort.Strings(names)
	removed := 0
	for i := 0; i < len(names)-20; i++ {
		if err := os.Remove(filepath.Join(dir, names[i])); err == nil {
			removed++
		}
	}
	return removed
}

// kbBackupDownload handles GET /api/kb/backups/{name}.
func (r *Server) kbBackupDownload(w http.ResponseWriter, req *http.Request) {
	if r.kb == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "知识库未启用"})
		return
	}
	dir, err := r.kbBackupDir()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	name := strings.TrimSpace(req.PathValue("name"))
	if name == "" {
		name = strings.TrimSpace(req.URL.Query().Get("name"))
	}
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "非法的备份文件名"})
		return
	}
	path := filepath.Join(dir, name)
	if !strings.HasPrefix(filepath.Clean(path), filepath.Clean(dir)+string(os.PathSeparator)) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "非法的备份文件名"})
		return
	}
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "备份不存在: " + name})
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(info.Size()))
	_, _ = io.Copy(w, f)
}

// kbBackupDelete handles DELETE /api/kb/backups/{name}.
func (r *Server) kbBackupDelete(w http.ResponseWriter, req *http.Request) {
	if r.kb == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "知识库未启用"})
		return
	}
	dir, err := r.kbBackupDir()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	name := strings.TrimSpace(req.PathValue("name"))
	if name == "" {
		name = strings.TrimSpace(req.URL.Query().Get("name"))
	}
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "非法的备份文件名"})
		return
	}
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "删除失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// kbRestore handles POST /api/kb/restore (multipart upload .zip/.db).
func (r *Server) kbRestore(w http.ResponseWriter, req *http.Request) {
	client := r.kb
	if client == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "知识库未启用"})
		return
	}
	if err := req.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取上传内容失败（上限 32 MB）: " + err.Error()})
		return
	}
	file, header, err := req.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取上传内容失败: " + err.Error()})
		return
	}
	defer file.Close()
	tmp, err := os.MkdirTemp("", "kb-restore-*")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "创建临时目录失败: " + err.Error()})
		return
	}
	defer os.RemoveAll(tmp)
	uploadPath := filepath.Join(tmp, "upload"+filepath.Ext(header.Filename))
	if err := writeFileFromReader(uploadPath, file); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存上传文件失败: " + err.Error()})
		return
	}
	extractDir := filepath.Join(tmp, "extract")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "创建临时目录失败: " + err.Error()})
		return
	}
	var dbPath string
	switch strings.ToLower(filepath.Ext(header.Filename)) {
	case ".zip":
		if err := unzipTo(uploadPath, extractDir); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "解压失败: " + err.Error()})
			return
		}
		dbPath = findKnowledgeDB(extractDir)
	case ".db":
		dbPath = uploadPath
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "只接受 .zip 或 .db 备份文件"})
		return
	}
	if dbPath == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "备份包里找不到 knowledge.db"})
		return
	}
	bundle, err := readBundleFromDB(dbPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取备份库失败: " + err.Error()})
		return
	}
	imported, err := client.Import(bundle, kb.ImportOptions{Overwrite: true})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "合并失败: " + err.Error()})
		return
	}
	srcPocs := filepath.Join(filepath.Dir(dbPath), "pocs")
	dstPocs := filepath.Join(client.Dir(), "pocs")
	copied, skipped := copyMissingPocs(srcPocs, dstPocs)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"total":         imported.Total,
		"created":       imported.Created,
		"updated":       imported.Updated,
		"skipped":       imported.Skipped,
		"failed":        imported.Failed,
		"errors":        imported.Errors,
		"files_copied":  copied,
		"files_skipped": skipped,
	})
}

// findKnowledgeDB walks root and returns the first knowledge.db.
func findKnowledgeDB(root string) string {
	found := ""
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if !info.IsDir() && strings.EqualFold(info.Name(), "knowledge.db") {
			found = path
			return fmt.Errorf("found")
		}
		return nil
	})
	return found
}

// copyMissingPocs recursively copies src into dst without overwriting.
func copyMissingPocs(src, dst string) (copied, skipped int) {
	_ = filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return nil
		}
		target := filepath.Join(dst, rel)
		if _, err := os.Stat(target); err == nil {
			skipped++
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return nil
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			in.Close()
			return nil
		}
		_, copyErr := io.Copy(out, in)
		in.Close()
		out.Close()
		if copyErr == nil {
			copied++
		}
		return nil
	})
	return copied, skipped
}

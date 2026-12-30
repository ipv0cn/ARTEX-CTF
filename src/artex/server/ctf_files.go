package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
)

const (
	// maxCTFChallengeFileBytes bounds one attachment.
	maxCTFChallengeFileBytes = 64 << 20 // 64 MiB
	// maxCTFChallengeUploadBytes bounds one multipart upload request.
	maxCTFChallengeUploadBytes = 128 << 20 // 128 MiB
)

var errCTFFileTooLarge = errors.New("附件超过大小上限")

// ctfChallengeDir is the per-challenge storage root:
// <dataDir>/ctf/challenges/<id>.
func (s *Server) ctfChallengeDir(id int64) string {
	base := s.dataDir
	if base == "" && s.m != nil {
		base = s.m.dir
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "ctf", "challenges", strconv.FormatInt(id, 10))
}

// ctfChallengeFilesDir is <dataDir>/ctf/challenges/<id>/files.
func (s *Server) ctfChallengeFilesDir(id int64) string {
	dir := s.ctfChallengeDir(id)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "files")
}

// removeCTFDir removes a directory only when it lives under the CTF storage
// root — a defensive check against a corrupted path reaching os.RemoveAll.
func removeCTFDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	clean := filepath.Clean(dir)
	if filepath.Base(clean) == "challenges" || !strings.Contains(filepath.ToSlash(clean), "/ctf/challenges/") {
		return nil
	}
	return os.RemoveAll(clean)
}

// sanitizeCTFFilename strips directory components and rejects names that could
// escape the files dir or confuse the filesystem. The stored name is the final
// path element only.
func sanitizeCTFFilename(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("%w: 非法文件名", db.ErrCTFChallengeFileInvalid)
	}
	if strings.ContainsAny(name, "/\\") || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("%w: 文件名包含路径分隔符", db.ErrCTFChallengeFileInvalid)
	}
	if utf8.RuneCountInString(name) > 200 {
		return "", fmt.Errorf("%w: 文件名超过 200 字符", db.ErrCTFChallengeFileInvalid)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: 文件名包含控制字符", db.ErrCTFChallengeFileInvalid)
		}
	}
	return name, nil
}

// saveCTFChallengeFile streams one attachment to disk (computing its SHA-256),
// records the metadata row, and finally publishes the file atomically. The DB
// row is inserted before the final link so a conflicting upload never clobbers
// another attachment's bytes.
func (s *Server) saveCTFChallengeFile(ctx context.Context, challengeID int64, rawName string, src io.Reader) (*db.CTFChallengeFile, error) {
	name, err := sanitizeCTFFilename(rawName)
	if err != nil {
		return nil, err
	}
	dir := s.ctfChallengeFilesDir(challengeID)
	if dir == "" {
		return nil, fmt.Errorf("%w: 数据目录未配置", db.ErrCTFChallengeFileInvalid)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	finalPath := filepath.Join(dir, name)
	if _, err := os.Lstat(finalPath); err == nil {
		return nil, db.ErrCTFChallengeFileConflict
	}

	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(src, maxCTFChallengeFileBytes+1))
	closeErr := tmp.Close()
	if copyErr != nil {
		return nil, copyErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if n > maxCTFChallengeFileBytes {
		return nil, errCTFFileTooLarge
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return nil, err
	}

	fileType := mime.TypeByExtension(filepath.Ext(name))
	if fileType == "" {
		if f, err := os.Open(tmpName); err == nil {
			buf := make([]byte, 512)
			read, _ := io.ReadFull(f, buf)
			_ = f.Close()
			if read > 0 {
				fileType = http.DetectContentType(buf[:read])
			}
		}
	}
	rel, err := filepath.Rel(s.ctfChallengeRoot(), finalPath)
	if err != nil {
		return nil, err
	}
	row, err := s.m.pg.AddCTFChallengeFile(ctx, &db.CTFChallengeFile{
		ChallengeID: challengeID,
		Filename:    name,
		Size:        n,
		SHA256:      hex.EncodeToString(h.Sum(nil)),
		StoragePath: filepath.ToSlash(rel),
		Mime:        fileType,
	})
	if err != nil {
		return nil, err
	}
	// Publish without overwriting: os.Link fails when the destination exists.
	if err := os.Link(tmpName, finalPath); err != nil {
		_, _ = s.m.pg.ExecContext(ctx, `DELETE FROM ctf_challenge_files WHERE id=$1`, row.ID)
		if _, statErr := os.Lstat(finalPath); statErr == nil {
			return nil, db.ErrCTFChallengeFileConflict
		}
		return nil, err
	}
	return row, nil
}

func (s *Server) ctfChallengeRoot() string {
	base := s.dataDir
	if base == "" && s.m != nil {
		base = s.m.dir
	}
	return filepath.Join(base, "ctf", "challenges")
}

// ctfFileHeaders accepts the multipart field names the UI/import use.
func ctfFileHeaders(form *multipart.Form) []*multipart.FileHeader {
	if form == nil {
		return nil
	}
	out := []*multipart.FileHeader{}
	for _, key := range []string{"files", "files[]", "file", "file[]", "attachments"} {
		out = append(out, form.File[key]...)
	}
	return out
}

// ctfUploadChallengeFile handles POST /api/ctf/challenges/{id}/files.
func (s *Server) ctfUploadChallengeFile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	ch, err := s.m.pg.GetCTFChallenge(ctx, id)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if ch == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCTFChallengeUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传失败或超出大小限制: "+err.Error())
		return
	}
	headers := ctfFileHeaders(r.MultipartForm)
	if len(headers) == 0 {
		writeErr(w, http.StatusBadRequest, "缺少上传文件(表单字段 files)")
		return
	}
	out := make([]ctfChallengeFileDTO, 0, len(headers))
	for _, hdr := range headers {
		if hdr.Size > maxCTFChallengeFileBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, errCTFFileTooLarge.Error())
			return
		}
		f, err := hdr.Open()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "打开上传文件失败: "+err.Error())
			return
		}
		row, err := s.saveCTFChallengeFile(ctx, id, hdr.Filename, f)
		_ = f.Close()
		if err != nil {
			switch {
			case errors.Is(err, db.ErrCTFChallengeFileConflict):
				writeErr(w, http.StatusConflict, err.Error())
			case errors.Is(err, errCTFFileTooLarge):
				writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
			case errors.Is(err, db.ErrCTFChallengeFileInvalid):
				writeErr(w, http.StatusBadRequest, err.Error())
			default:
				writeErr(w, http.StatusInternalServerError, err.Error())
			}
			return
		}
		out = append(out, ctfFileDTO(row))
	}
	refreshed, err := s.m.pg.GetCTFChallenge(ctx, id)
	if err != nil || refreshed == nil {
		if err == nil {
			err = db.ErrCTFChallengeNotFound
		}
		writeCTFError(w, err)
		return
	}
	dto, err := s.ctfChallengeDTO(ctx, refreshed, false)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"files": out, "challenge": dto})
}

func (s *Server) ctfFindChallengeFile(ctx context.Context, challengeID, fileID int64) (*db.CTFChallengeFile, error) {
	files, err := s.m.pg.ListCTFChallengeFiles(ctx, challengeID)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if f != nil && f.ID == fileID {
			return f, nil
		}
	}
	return nil, nil
}

// ctfSafeFilePath resolves a stored attachment inside its challenge files dir.
func (s *Server) ctfSafeFilePath(f *db.CTFChallengeFile) (string, error) {
	if f == nil {
		return "", db.ErrCTFChallengeFileInvalid
	}
	name, err := sanitizeCTFFilename(f.Filename)
	if err != nil {
		return "", err
	}
	dir := s.ctfChallengeFilesDir(f.ChallengeID)
	if dir == "" {
		return "", db.ErrCTFChallengeFileInvalid
	}
	path := filepath.Join(dir, name)
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", db.ErrCTFChallengeFileInvalid
	}
	return path, nil
}

// ctfDownloadChallengeFile handles GET /api/ctf/challenges/{id}/files/{fid}.
func (s *Server) ctfDownloadChallengeFile(w http.ResponseWriter, r *http.Request) {
	challengeID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fileID, err := pathID(r, "fid")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	ch, err := s.m.pg.GetCTFChallenge(ctx, challengeID)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if ch == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}
	f, err := s.ctfFindChallengeFile(ctx, challengeID, fileID)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if f == nil {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	path, err := s.ctfSafeFilePath(f)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	fh, err := os.Open(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	defer fh.Close()
	contentType := f.Mime
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	if disposition := mime.FormatMediaType("attachment", map[string]string{"filename": f.Filename}); disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	http.ServeContent(w, r, f.Filename, fi.ModTime(), fh)
}

// ctfDeleteChallengeFile handles DELETE /api/ctf/challenges/{id}/files/{fid}.
func (s *Server) ctfDeleteChallengeFile(w http.ResponseWriter, r *http.Request) {
	challengeID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fileID, err := pathID(r, "fid")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	f, err := s.ctfFindChallengeFile(ctx, challengeID, fileID)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if f == nil {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	if path, perr := s.ctfSafeFilePath(f); perr == nil {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Printf("[ctf] 删除附件文件 %s 失败: %v", path, err)
		}
	}
	if _, err := s.m.pg.ExecContext(ctx, `DELETE FROM ctf_challenge_files WHERE id=$1 AND challenge_id=$2`, fileID, challengeID); err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": fileID})
}

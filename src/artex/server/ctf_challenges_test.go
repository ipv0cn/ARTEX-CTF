package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// ---------------------------------------------------------------------------
// Shared CTF test helpers
// ---------------------------------------------------------------------------

func newCTFTestServer(t *testing.T) (*Server, *Manager, string) {
	t.Helper()
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	s := New(ctx, m, t.TempDir(), t.TempDir(), t.TempDir())
	stopTestServerBackground(t, s, cancel)
	token, err := signJWT(s.jwtKey, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	return s, m, token
}

// newCTFMinimalServer builds a Server without the full startup wiring (no
// background samplers, no prompt/tool seeding) for focused tool/engine tests.
func newCTFMinimalServer(t *testing.T, m *Manager) *Server {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &Server{ctx: ctx, m: m, engine: NewEngine(m), dataDir: t.TempDir()}
}

func ctfTestDo(t *testing.T, h http.Handler, token, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	switch v := body.(type) {
	case nil:
		reader = nil
	case []byte:
		reader = bytes.NewReader(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil && reader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

type ctfFormFile struct {
	Field string
	Name  string
	Data  []byte
}

func ctfMultipartRequest(t *testing.T, method, path, token string, fields map[string]string, files []ctfFormFile) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		fw, err := mw.CreateFormFile(f.Field, f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(f.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func ctfTestCreateChallenge(t *testing.T, m *Manager, title, category string, flags []string, required int) *db.CTFChallenge {
	t.Helper()
	ctx := context.Background()
	ch, err := m.pg.CreateCTFChallenge(ctx, db.CTFChallenge{
		Title: title, Category: category, State: db.CTFChallengeStateReady, RequiredFlagCount: required,
	})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	ctfRegisterChallengeCleanup(t, m, ch.ID)
	for _, f := range flags {
		cs := true
		if _, err := m.pg.AddCTFChallengeFlag(ctx, ch.ID, db.CTFChallengeFlagInput{
			ExpectedSHA256: db.HashCTFFlagValue(f, true), CaseSensitive: &cs,
		}); err != nil {
			t.Fatalf("add flag: %v", err)
		}
	}
	ch, err = m.pg.GetCTFChallenge(ctx, ch.ID)
	if err != nil || ch == nil {
		t.Fatalf("reload challenge: %v", err)
	}
	return ch
}

func ctfTestAttemptTask(t *testing.T, m *Manager, challengeID int64, attemptNo int) *Task {
	t.Helper()
	cid := challengeID
	task, err := m.CreateTaskWithOptions("ctf attempt", ctfAttemptGoal, db.TaskCreateOptions{
		Name: "ctf attempt", ChallengeID: &cid, AttemptNo: attemptNo,
	})
	if err != nil {
		t.Fatalf("create attempt task: %v", err)
	}
	return task
}

func ctfRegisterChallengeCleanup(t *testing.T, m *Manager, id int64) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		if attempts, err := m.pg.ListCTFAttempts(ctx, id); err == nil {
			for _, a := range attempts {
				if a != nil {
					_ = m.pg.DeleteTask(a.ID)
				}
			}
		}
		_, _ = m.pg.Exec(`DELETE FROM ctf_challenges WHERE id=$1`, id)
	})
}

func ctfJSONMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode response %s: %v", string(body), err)
	}
	return out
}

// ---------------------------------------------------------------------------
// Challenge CRUD / status / flags
// ---------------------------------------------------------------------------

func TestCTFChallengeCRUDHTTP(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	h := s.Handler()

	const plainFlag = "flag{crud-secret}"
	code, body := ctfTestDo(t, h, token, http.MethodPost, "/api/ctf/challenges", map[string]any{
		"title": "CRUD Title", "description": "desc", "category": "Web", "points": 100,
		"expected_flag": plainFlag, "state": "draft", "timeout_sec": 120,
		"hints": []string{"hint one", "hint two"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", code, body)
	}
	created := ctfJSONMap(t, body)
	id := int64(created["id"].(float64))
	ctfRegisterChallengeCleanup(t, m, id)
	if created["category"] != "web" || created["status"] != "draft" || created["flag_configured"] != true {
		t.Fatalf("unexpected create response: %s", body)
	}
	if strings.Contains(string(body), plainFlag) || strings.Contains(string(body), "expected_sha256") ||
		strings.Contains(string(body), db.HashCTFFlagValue(plainFlag, true)) {
		t.Fatalf("create response leaked flag material: %s", body)
	}
	if got := int(created["expected_flags"].(float64)); got != 1 {
		t.Fatalf("expected_flags=%d, want 1", got)
	}
	if got := int(created["expected_flags_count"].(float64)); got != 1 {
		t.Fatalf("expected_flags_count=%d, want 1", got)
	}
	if got := int(created["timeout_seconds"].(float64)); got != 120 {
		t.Fatalf("timeout_sec alias not mapped: timeout_seconds=%v", created["timeout_seconds"])
	}
	hints, _ := json.Marshal(created["hints"])
	if !strings.Contains(string(hints), "hint one") {
		t.Fatalf("hints not returned from metadata.hints: %s", hints)
	}
	metaJSON, _ := json.Marshal(created["metadata"])
	if !strings.Contains(string(metaJSON), "hints") {
		t.Fatalf("metadata.hints not stored: %s", metaJSON)
	}

	code, body = ctfTestDo(t, h, token, http.MethodGet, "/api/ctf/challenges?category=web&q=CRUD", nil)
	if code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", code, body)
	}
	list := ctfJSONMap(t, body)
	if int(list["total"].(float64)) < 1 {
		t.Fatalf("list did not include created challenge: %s", body)
	}
	code, body = ctfTestDo(t, h, token, http.MethodGet, "/api/ctf/challenges?q=CRUD&page=1&page_size=1", nil)
	if code != http.StatusOK {
		t.Fatalf("paged list status=%d body=%s", code, body)
	}
	paged := ctfJSONMap(t, body)
	if int(paged["limit"].(float64)) != 1 || int(paged["offset"].(float64)) != 0 {
		t.Fatalf("page/page_size not mapped: %s", body)
	}
	if items, _ := paged["challenges"].([]any); len(items) != 1 {
		t.Fatalf("page_size=1 returned %d challenges", len(items))
	}
	code, body = ctfTestDo(t, h, token, http.MethodGet, "/api/ctf/challenges?q=CRUD&page=2&page_size=1", nil)
	if code != http.StatusOK {
		t.Fatalf("page2 list status=%d body=%s", code, body)
	}
	paged2 := ctfJSONMap(t, body)
	if int(paged2["offset"].(float64)) != 1 {
		t.Fatalf("page=2 offset=%v, want 1", paged2["offset"])
	}

	code, body = ctfTestDo(t, h, token, http.MethodPatch, fmt.Sprintf("/api/ctf/challenges/%d", id), map[string]any{
		"title": "CRUD Title v2", "state": "ready", "expected_flag": "flag{crud-new}",
	})
	if code != http.StatusOK {
		t.Fatalf("patch status=%d body=%s", code, body)
	}
	patched := ctfJSONMap(t, body)
	if patched["title"] != "CRUD Title v2" || patched["state"] != "ready" || patched["status"] != "unsolved" {
		t.Fatalf("unexpected patch response: %s", body)
	}
	if strings.Contains(string(body), "flag{crud-new}") || strings.Contains(string(body), "expected_sha256") {
		t.Fatalf("patch response leaked flag material: %s", body)
	}

	// Adding a second expected flag keeps the challenge configured.
	code, body = ctfTestDo(t, h, token, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/flags", id), map[string]any{
		"flag": "flag{crud-second}",
	})
	if code != http.StatusOK {
		t.Fatalf("add flag status=%d body=%s", code, body)
	}
	afterFlags := ctfJSONMap(t, body)
	if int(afterFlags["expected_flags"].(float64)) != 2 || afterFlags["flag_configured"] != true {
		t.Fatalf("unexpected flags response: %s", body)
	}

	code, body = ctfTestDo(t, h, token, http.MethodGet, fmt.Sprintf("/api/ctf/challenges/%d", id), nil)
	if code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", code, body)
	}
	detail := ctfJSONMap(t, body)
	if detail["status"] != "unsolved" || detail["files"] == nil || detail["attempts_summary"] == nil {
		t.Fatalf("detail missing fields: %s", body)
	}

	code, body = ctfTestDo(t, h, token, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/archive", id), nil)
	if code != http.StatusOK {
		t.Fatalf("archive status=%d body=%s", code, body)
	}
	if got := ctfJSONMap(t, body); got["state"] != "archived" || got["status"] != "archived" {
		t.Fatalf("unexpected archive response: %s", body)
	}
	code, _ = ctfTestDo(t, h, token, http.MethodDelete, fmt.Sprintf("/api/ctf/challenges/%d", id), nil)
	if code != http.StatusConflict {
		t.Fatalf("delete archived status=%d, want 409", code)
	}

	// Draft can be deleted.
	code, body = ctfTestDo(t, h, token, http.MethodPost, "/api/ctf/challenges", map[string]any{
		"title": "Draft To Delete", "category": "misc", "state": "draft",
	})
	if code != http.StatusCreated {
		t.Fatalf("create draft status=%d body=%s", code, body)
	}
	draftID := int64(ctfJSONMap(t, body)["id"].(float64))
	ctfRegisterChallengeCleanup(t, m, draftID)
	code, body = ctfTestDo(t, h, token, http.MethodDelete, fmt.Sprintf("/api/ctf/challenges/%d", draftID), nil)
	if code != http.StatusOK {
		t.Fatalf("delete draft status=%d body=%s", code, body)
	}

	// Required title.
	code, _ = ctfTestDo(t, h, token, http.MethodPost, "/api/ctf/challenges", map[string]any{
		"title": "   ", "category": "misc",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("create without title status=%d, want 400", code)
	}

	// Overview endpoint responds.
	code, body = ctfTestDo(t, h, token, http.MethodGet, "/api/ctf/overview", nil)
	if code != http.StatusOK || !strings.Contains(string(body), "\"total\"") {
		t.Fatalf("overview status=%d body=%s", code, body)
	}
}

func TestCTFChallengeStatusDerivation(t *testing.T) {
	_, m, _ := newCTFTestServer(t)
	ctx := context.Background()
	ch := ctfTestCreateChallenge(t, m, "status-derive", "misc", nil, 1)

	got, err := m.pg.GetCTFChallenge(ctx, ch.ID)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.Status != db.CTFStatusUnsolved {
		t.Fatalf("fresh ready status=%q, want unsolved", got.Status)
	}

	task := ctfTestAttemptTask(t, m, ch.ID, 1)
	// A freshly created task (status=created, not queued flag) derives queued.
	if got, _ = m.pg.GetCTFChallenge(ctx, ch.ID); got.Status != db.CTFStatusQueued {
		t.Fatalf("with created task status=%q, want queued", got.Status)
	}
	if err := m.SetTaskStatus(task.ID, "running"); err != nil {
		t.Fatal(err)
	}
	if got, _ = m.pg.GetCTFChallenge(ctx, ch.ID); got.Status != db.CTFStatusRunning {
		t.Fatalf("with running task status=%q, want running", got.Status)
	}
	tid, _ := strconv.ParseInt(task.ID, 10, 64)
	if err := m.pg.SetPaused(tid, true); err != nil {
		t.Fatal(err)
	}
	if got, _ = m.pg.GetCTFChallenge(ctx, ch.ID); got.Status != db.CTFStatusPaused {
		t.Fatalf("with paused task status=%q, want paused", got.Status)
	}
	if err := m.pg.SetPaused(tid, false); err != nil {
		t.Fatal(err)
	}
	if won, err := m.SetTaskStatusGuarded(task.ID, "failed"); err != nil || !won {
		t.Fatalf("guarded failed won=%v err=%v", won, err)
	}
	if err := m.pg.SetTerminalReason(tid, db.CTFTerminalReasonUserStop); err != nil {
		t.Fatal(err)
	}
	if got, _ = m.pg.GetCTFChallenge(ctx, ch.ID); got.Status != db.CTFStatusStopped {
		t.Fatalf("with user_stop status=%q, want stopped", got.Status)
	}
	if _, err := m.pg.MarkCTFChallengeSolved(ctx, ch.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = m.pg.GetCTFChallenge(ctx, ch.ID); got.Status != db.CTFStatusSolved {
		t.Fatalf("after solve status=%q, want solved", got.Status)
	}
}

// ---------------------------------------------------------------------------
// Files
// ---------------------------------------------------------------------------

func TestCTFChallengeFileUploadDownload(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	h := s.Handler()
	ctx := context.Background()
	ch := ctfTestCreateChallenge(t, m, "file-upload", "misc", nil, 1)

	req := ctfMultipartRequest(t, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/files", ch.ID), token, nil, []ctfFormFile{
		{Field: "files", Name: "test.txt", Data: []byte("hello ctf")},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status=%d body=%s", rec.Code, rec.Body.String())
	}
	files := ctfJSONMap(t, rec.Body.Bytes())["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("uploaded files=%v", files)
	}
	meta := files[0].(map[string]any)
	fileID := int64(meta["id"].(float64))
	diskPath := filepath.Join(s.dataDir, "ctf", "challenges", strconv.FormatInt(ch.ID, 10), "files", "test.txt")
	data, err := os.ReadFile(diskPath)
	if err != nil || string(data) != "hello ctf" {
		t.Fatalf("stored file mismatch: %v %q", err, string(data))
	}
	if meta["sha256"] != db.HashCTFFlagValue("hello ctf", true) {
		t.Fatalf("sha256=%v, want hash of content", meta["sha256"])
	}

	// Duplicate filename is a conflict.
	req = ctfMultipartRequest(t, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/files", ch.ID), token, nil, []ctfFormFile{
		{Field: "files", Name: "test.txt", Data: []byte("again")},
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate upload status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Download returns the bytes.
	code, body := ctfTestDo(t, h, token, http.MethodGet, fmt.Sprintf("/api/ctf/challenges/%d/files/%d", ch.ID, fileID), nil)
	if code != http.StatusOK || string(body) != "hello ctf" {
		t.Fatalf("download status=%d body=%q", code, string(body))
	}

	// Delete removes metadata + disk file.
	code, _ = ctfTestDo(t, h, token, http.MethodDelete, fmt.Sprintf("/api/ctf/challenges/%d/files/%d", ch.ID, fileID), nil)
	if code != http.StatusOK {
		t.Fatalf("delete file status=%d", code)
	}
	if _, err := os.Stat(diskPath); !os.IsNotExist(err) {
		t.Fatalf("file still on disk after delete: %v", err)
	}
	code, _ = ctfTestDo(t, h, token, http.MethodGet, fmt.Sprintf("/api/ctf/challenges/%d/files/%d", ch.ID, fileID), nil)
	if code != http.StatusNotFound {
		t.Fatalf("download after delete status=%d, want 404", code)
	}
	// The DB row is gone too.
	if list, err := m.pg.ListCTFChallengeFiles(ctx, ch.ID); err != nil || len(list) != 0 {
		t.Fatalf("files after delete=%v err=%v", list, err)
	}

	// Filename sanitization: path components are stripped, traversal names rejected.
	if name, err := sanitizeCTFFilename("../evil.txt"); err != nil || name != "evil.txt" {
		t.Fatalf("sanitize ../evil.txt -> %q %v", name, err)
	}
	for _, bad := range []string{"", ".", "..", "a\x00b"} {
		if _, err := sanitizeCTFFilename(bad); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

// ---------------------------------------------------------------------------
// Import
// ---------------------------------------------------------------------------

func TestCTFImportYMLAndJSON(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	h := s.Handler()
	ctx := context.Background()

	yml := `name: Imported YML
description: |
  first line
  second line
category: pwn
value: 300
flags:
  - flag{yml_static}
  - type: regex
    content: "flag\\{.*\\}"
  - type: static
    content: flag{yml_second}
  - type: case_insensitive
    content: FLAG{Case}
files:
  - bin
connection_info: nc 1.2.3.4 1337
author: tester
topics: [pwn, rop]
hints:
  - title: h1
    content: c1
flag_check: "echo nope"
`

	// Preview first: no challenge row may be created.
	req := ctfMultipartRequest(t, http.MethodPost, "/api/ctf/challenges/import", token, map[string]string{
		"preview": "1", "state": "ready",
	}, []ctfFormFile{
		{Field: "file", Name: "challenge.yml", Data: []byte(yml)},
		{Field: "files", Name: "bin", Data: []byte("ELF")},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status=%d body=%s", rec.Code, rec.Body.String())
	}
	preview := ctfJSONMap(t, rec.Body.Bytes())
	pobj, _ := preview["preview"].(map[string]any)
	if pobj == nil || pobj["title"] != "Imported YML" || pobj["flag_configured"] != true {
		t.Fatalf("preview shape unexpected: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "flag{yml_static}") || strings.Contains(rec.Body.String(), "expected_sha256") {
		t.Fatalf("preview leaked flag material: %s", rec.Body.String())
	}
	if list, _, err := m.pg.ListCTFChallenges(ctx, db.CTFChallengeFilter{Query: "Imported YML", Limit: 10}); err != nil || len(list) != 0 {
		t.Fatalf("preview persisted a challenge: %v %v", list, err)
	}

	// Real import.
	req = ctfMultipartRequest(t, http.MethodPost, "/api/ctf/challenges/import", token, map[string]string{
		"state": "ready",
	}, []ctfFormFile{
		{Field: "file", Name: "challenge.yml", Data: []byte(yml)},
		{Field: "files", Name: "bin", Data: []byte("ELF")},
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("import status=%d body=%s", rec.Code, rec.Body.String())
	}
	resp := ctfJSONMap(t, rec.Body.Bytes())
	chal := resp["challenge"].(map[string]any)
	id := int64(chal["id"].(float64))
	ctfRegisterChallengeCleanup(t, m, id)
	if chal["title"] != "Imported YML" || chal["category"] != "pwn" || int(chal["points"].(float64)) != 300 {
		t.Fatalf("imported fields wrong: %s", rec.Body.String())
	}
	if chal["type"] != "mixed" || chal["connection_info"] != "nc 1.2.3.4 1337" {
		t.Fatalf("type/connection_info wrong: %s", rec.Body.String())
	}
	if int(chal["expected_flags"].(float64)) != 3 {
		t.Fatalf("expected_flags=%v, want 3 (regex ignored)", chal["expected_flags"])
	}
	if strings.Contains(rec.Body.String(), "flag{yml_static}") || strings.Contains(rec.Body.String(), "FLAG{Case}") {
		t.Fatalf("import response leaked flag material: %s", rec.Body.String())
	}
	warnings, _ := json.Marshal(resp["warnings"])
	if !strings.Contains(string(warnings), "regex") || !strings.Contains(string(warnings), "flag_check") {
		t.Fatalf("warnings missing regex/flag_check: %s", warnings)
	}
	if int(resp["imported_files"].(float64)) != 1 {
		t.Fatalf("imported_files=%v, want 1", resp["imported_files"])
	}
	files, err := m.pg.ListCTFChallengeFiles(ctx, id)
	if err != nil || len(files) != 1 || files[0].Filename != "bin" {
		t.Fatalf("imported file rows=%v err=%v", files, err)
	}

	// Imported static hashes verify.
	sub, verdict, _, solved, err := m.pg.SubmitCTFFlag(ctx, id, "task-test", "flag{yml_static}", "worker")
	if err != nil || verdict != db.CTFSubmissionVerdictAccepted || !solved || sub == nil {
		t.Fatalf("static flag verdict=%q solved=%v err=%v", verdict, solved, err)
	}
	if _, verdict, _, _, err := m.pg.SubmitCTFFlag(ctx, id, "task-test", "flag{case}", "worker"); err != nil || verdict != db.CTFSubmissionVerdictAccepted {
		t.Fatalf("case_insensitive flag verdict=%q err=%v", verdict, err)
	}
	if _, verdict, _, _, err := m.pg.SubmitCTFFlag(ctx, id, "task-test", "flag{wrong}", "worker"); err != nil || verdict != db.CTFSubmissionVerdictRejected {
		t.Fatalf("wrong flag verdict=%q err=%v", verdict, err)
	}

	// Duplicate import defaults to skip and returns existing_id.
	req = ctfMultipartRequest(t, http.MethodPost, "/api/ctf/challenges/import", token, map[string]string{
		"state": "ready",
	}, []ctfFormFile{{Field: "file", Name: "challenge.yml", Data: []byte(yml)}})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate import status=%d body=%s", rec.Code, rec.Body.String())
	}
	dup := ctfJSONMap(t, rec.Body.Bytes())
	if dup["skipped"] != true || int64(dup["existing_id"].(float64)) != id {
		t.Fatalf("duplicate import response unexpected: %s", rec.Body.String())
	}

	// Conflict overwrite updates fields (and keeps files/flags usable).
	req = ctfMultipartRequest(t, http.MethodPost, "/api/ctf/challenges/import", token, map[string]string{
		"state": "ready", "conflict": "overwrite",
	}, []ctfFormFile{{Field: "file", Name: "challenge.yml", Data: []byte(strings.Replace(yml, "value: 300", "value: 450", 1))}})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("overwrite import status=%d body=%s", rec.Code, rec.Body.String())
	}
	over := ctfJSONMap(t, rec.Body.Bytes())
	if over["action"] != "updated" {
		t.Fatalf("overwrite action=%v", over["action"])
	}

	// JSON (NYU/CTF-Dojo): sha256_flag used directly, box+internal_port mapped.
	sha := db.HashCTFFlagValue("flag{json_sha}", true)
	jsonDoc := fmt.Sprintf(`{
  "name": "Imported JSON",
  "description": "json desc",
  "category": "crypto",
  "points": 500,
  "box": "10.0.0.5",
  "internal_port": 8080,
  "files": ["data.txt"],
  "sha256_flag": %q,
  "flag_check": "exit 1"
}`, sha)
	req = ctfMultipartRequest(t, http.MethodPost, "/api/ctf/challenges/import", token, map[string]string{
		"state": "ready",
	}, []ctfFormFile{
		{Field: "file", Name: "challenge.json", Data: []byte(jsonDoc)},
		{Field: "files", Name: "data.txt", Data: []byte("data")},
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("json import status=%d body=%s", rec.Code, rec.Body.String())
	}
	jresp := ctfJSONMap(t, rec.Body.Bytes())
	jchal := jresp["challenge"].(map[string]any)
	jid := int64(jchal["id"].(float64))
	ctfRegisterChallengeCleanup(t, m, jid)
	if jchal["connection_info"] != "10.0.0.5:8080" || jchal["type"] != "mixed" {
		t.Fatalf("json connection mapping wrong: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), sha) || strings.Contains(rec.Body.String(), "flag{json_sha}") {
		t.Fatalf("json import leaked hash/flag: %s", rec.Body.String())
	}
	if _, verdict, _, solved, err := m.pg.SubmitCTFFlag(ctx, jid, "task-test", "flag{json_sha}", "worker"); err != nil || verdict != db.CTFSubmissionVerdictAccepted || !solved {
		t.Fatalf("json sha256_flag verdict=%q solved=%v err=%v", verdict, solved, err)
	}

	// Invalid import: no row persisted.
	req = ctfMultipartRequest(t, http.MethodPost, "/api/ctf/challenges/import", token, nil, []ctfFormFile{
		{Field: "file", Name: "challenge.yml", Data: []byte("category: web\nvalue: 1\n")},
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid import status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCTFImportGrantsAndState(t *testing.T) {
	_, m, _ := newCTFTestServer(t)
	_ = m
	// Pure parse-level checks (no DB): ctfcli single-string flags and state.
	res, err := parseCTFImport("challenge.yml", []byte("name: x\ncategory: web\nflags: flag{one}\nstate: draft\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(res.Flags) != 1 || res.Fields.State != db.CTFChallengeStateDraft {
		t.Fatalf("unexpected parse result: flags=%d state=%q", len(res.Flags), res.Fields.State)
	}
	if _, err := parseCTFImport("challenge.json", []byte(`{"description":"x"}`)); err == nil {
		t.Fatal("expected missing title error")
	}
	// SHA256 flag with invalid shape is rejected.
	if _, err := parseCTFImport("challenge.json", []byte(`{"name":"x","sha256_flag":"abc"}`)); err == nil {
		t.Fatal("expected invalid sha256_flag error")
	}
	// flag logic all derives required = flag count.
	res, err = parseCTFImport("challenge.yml", []byte("name: all\nlogic: all\nflags:\n  - flag{a}\n  - flag{b}\n"))
	if err != nil {
		t.Fatalf("parse all: %v", err)
	}
	if res.Fields.RequiredFlagCount != 2 || res.Fields.FlagLogic != db.CTFFlagLogicAll {
		t.Fatalf("logic all required=%d logic=%q", res.Fields.RequiredFlagCount, res.Fields.FlagLogic)
	}
}

func TestCTFAllFlagLogicRequiredNormalization(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	h := s.Handler()

	code, body := ctfTestDo(t, h, token, http.MethodPost, "/api/ctf/challenges", map[string]any{
		"title": "all logic", "category": "misc", "state": "ready", "flag_logic": "all",
		"flags": []string{"flag{a}", "flag{b}"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create all status=%d body=%s", code, body)
	}
	created := ctfJSONMap(t, body)
	id := int64(created["id"].(float64))
	ctfRegisterChallengeCleanup(t, m, id)
	if got := int(created["required_flag_count"].(float64)); got != 2 {
		t.Fatalf("all logic required_flag_count=%d, want 2", got)
	}

	code, body = ctfTestDo(t, h, token, http.MethodPatch, fmt.Sprintf("/api/ctf/challenges/%d", id), map[string]any{
		"flags": []string{"flag{c}"},
	})
	if code != http.StatusOK {
		t.Fatalf("patch all one flag status=%d body=%s", code, body)
	}
	if got := int(ctfJSONMap(t, body)["required_flag_count"].(float64)); got != 1 {
		t.Fatalf("all logic after single-flag replace required=%d, want 1", got)
	}

	code, body = ctfTestDo(t, h, token, http.MethodPatch, fmt.Sprintf("/api/ctf/challenges/%d", id), map[string]any{
		"flags": []string{"flag{d}", "flag{e}"},
	})
	if code != http.StatusOK {
		t.Fatalf("patch all two flags status=%d body=%s", code, body)
	}
	if got := int(ctfJSONMap(t, body)["required_flag_count"].(float64)); got != 2 {
		t.Fatalf("all logic after two-flag replace required=%d, want 2", got)
	}

	code, body = ctfTestDo(t, h, token, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/flags", id), map[string]any{
		"flag": "flag{f}",
	})
	if code != http.StatusOK {
		t.Fatalf("add flag all status=%d body=%s", code, body)
	}
	added := ctfJSONMap(t, body)
	if got := int(added["required_flag_count"].(float64)); got != 3 {
		t.Fatalf("all logic after add flag required=%d, want 3", got)
	}
	if got := int(added["expected_flags"].(float64)); got != 3 {
		t.Fatalf("all logic expected_flags=%d, want 3", got)
	}

	// any logic: explicit required > flag count is rejected.
	code, body = ctfTestDo(t, h, token, http.MethodPatch, fmt.Sprintf("/api/ctf/challenges/%d", id), map[string]any{
		"flag_logic": "any", "required_flag_count": 4,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("any logic required>flags status=%d body=%s", code, body)
	}
}

func TestCTFReadyWithoutExpectedFlagsAllowed(t *testing.T) {
	s, m, token := newCTFTestServer(t)
	h := s.Handler()

	// ctfNormalizeRequiredFlagCount must not reject when there are no expected
	// flags, for either flag_logic value.
	for _, logic := range []string{db.CTFFlagLogicAny, db.CTFFlagLogicAll} {
		for _, req := range []int{0, 1, 2} {
			got, err := ctfNormalizeRequiredFlagCount(logic, req, 0)
			if err != nil {
				t.Fatalf("normalize logic=%s required=%d flags=0: unexpected error %v", logic, req, err)
			}
			if got < 1 {
				t.Fatalf("normalize logic=%s required=%d flags=0: got %d", logic, req, got)
			}
		}
	}

	// state=ready with no expected flag is allowed (first-seen challenge flow).
	code, body := ctfTestDo(t, h, token, http.MethodPost, "/api/ctf/challenges", map[string]any{
		"title": "no expected flag ready", "category": "misc", "state": "ready",
		"flag_logic": "all",
	})
	if code != http.StatusCreated {
		t.Fatalf("create ready without flag status=%d body=%s", code, body)
	}
	ch := ctfJSONMap(t, body)
	id := int64(ch["id"].(float64))
	ctfRegisterChallengeCleanup(t, m, id)
	if ch["flag_configured"] != false {
		t.Fatalf("flag_configured=%v, want false", ch["flag_configured"])
	}
	if got := int(ch["expected_flags"].(float64)); got != 0 {
		t.Fatalf("expected_flags=%d, want 0", got)
	}
	if got := int(ch["expected_flags_count"].(float64)); got != 0 {
		t.Fatalf("expected_flags_count=%d, want 0", got)
	}
	if ch["flag_status"] != "none" {
		t.Fatalf("flag_status=%v, want none", ch["flag_status"])
	}

	// all logic + no flags + required>0 is also accepted (verify path is manual).
	code, body = ctfTestDo(t, h, token, http.MethodPatch, fmt.Sprintf("/api/ctf/challenges/%d", id), map[string]any{
		"flag_logic": "all", "required_flag_count": 2,
	})
	if code != http.StatusOK {
		t.Fatalf("patch all/no-flags status=%d body=%s", code, body)
	}

	// Ready without flags can start an attempt.
	code, body = ctfTestDo(t, h, token, http.MethodPost, fmt.Sprintf("/api/ctf/challenges/%d/attempts", id), nil)
	if code != http.StatusCreated {
		t.Fatalf("start attempt without expected flag status=%d body=%s", code, body)
	}
	started := ctfJSONMap(t, body)
	taskID, _ := started["task_id"].(string)
	if taskID == "" {
		t.Fatalf("start response missing task_id: %s", body)
	}
	code, body = ctfTestDo(t, h, token, http.MethodPost, "/api/tasks/"+taskID+"/control", map[string]any{"action": "stop"})
	if code != http.StatusOK {
		t.Fatalf("stop attempt status=%d body=%s", code, body)
	}

	// Empty flags array on create is also allowed.
	code, body = ctfTestDo(t, h, token, http.MethodPost, "/api/ctf/challenges", map[string]any{
		"title": "no expected flag empty array", "category": "misc", "state": "ready", "flags": []string{},
	})
	if code != http.StatusCreated {
		t.Fatalf("create ready with empty flags status=%d body=%s", code, body)
	}
	if got := ctfJSONMap(t, body)["flag_configured"]; got != false {
		t.Fatalf("empty flags flag_configured=%v, want false", got)
	}
}

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/db"
	"gopkg.in/yaml.v3"
)

const maxCTFChallengeDefinitionBytes = 8 << 20 // challenge.yml/json

// ctfImportFields are the challenge columns an import can populate.
type ctfImportFields struct {
	Title             string
	Description       string
	Category          string
	Points            int
	Difficulty        string
	Type              string
	ConnectionInfo    string
	FlagFormat        string
	FlagLogic         string
	SourceEvent       string
	SourceYear        string
	Attribution       string
	State             string
	SourceFormat      string
	SourceID          string
	RequiredFlagCount int
	TimeoutSeconds    int
	WorkerCount       int
	MaxAttempts       int
	Targets           json.RawMessage
	Tags              json.RawMessage
	Topics            json.RawMessage
	Metadata          json.RawMessage
}

type ctfImportResult struct {
	Fields      ctfImportFields
	Flags       []db.CTFChallengeFlagInput
	Warnings    []string
	ListedFiles []string
	flagSeen    map[string]bool
}

func (r *ctfImportResult) warnf(format string, args ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, args...))
}

func (r *ctfImportResult) addFlagHash(hash string, caseSensitive bool) {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" {
		return
	}
	if r.flagSeen == nil {
		r.flagSeen = map[string]bool{}
	}
	if r.flagSeen[hash] {
		return
	}
	r.flagSeen[hash] = true
	cs := caseSensitive
	r.Flags = append(r.Flags, db.CTFChallengeFlagInput{
		Kind: db.CTFFlagKindStatic, ExpectedSHA256: hash, CaseSensitive: &cs,
	})
}

// ctfImportValue helpers tolerate the mixed types yaml.v3/json produce.
func ctfImportString(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return strings.TrimSpace(t.String())
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func ctfImportInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int64:
		return int(t), true
	case float64:
		if t == math.Trunc(t) {
			return int(t), true
		}
	case json.Number:
		if n, err := strconv.Atoi(t.String()); err == nil {
			return n, true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n, true
		}
	}
	return 0, false
}

func ctfImportMap(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return t
	case map[any]any:
		out := map[string]any{}
		for k, val := range t {
			out[fmt.Sprint(k)] = val
		}
		return out
	default:
		return nil
	}
}

func ctfImportList(v any) []any {
	switch t := v.(type) {
	case []any:
		return t
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out
	default:
		return nil
	}
}

func ctfImportStrings(v any) []string {
	out := []string{}
	switch t := v.(type) {
	case string:
		for _, part := range strings.Split(t, ",") {
			if s := strings.TrimSpace(part); s != "" {
				out = append(out, s)
			}
		}
	default:
		for _, item := range ctfImportList(v) {
			if s := ctfImportString(item); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func ctfImportGet(m map[string]any, keys ...string) (any, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v, true
		}
	}
	return nil, false
}

func ctfImportFileNames(v any) []string {
	out := []string{}
	for _, item := range ctfImportList(v) {
		name := ""
		if m := ctfImportMap(item); m != nil {
			if raw, ok := ctfImportGet(m, "name", "filename", "path", "file"); ok {
				name = ctfImportString(raw)
			}
		} else {
			name = ctfImportString(item)
		}
		if name == "" {
			continue
		}
		name = path.Base(strings.ReplaceAll(name, "\\", "/"))
		if name != "" && name != "." && name != "/" {
			out = append(out, name)
		}
	}
	return out
}

func ctfImportValidType(v string) bool {
	switch v {
	case db.CTFChallengeTypeAttachment, db.CTFChallengeTypeRemote, db.CTFChallengeTypeMixed:
		return true
	default:
		return false
	}
}

func ctfImportJSONBytes(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// parseCTFImport parses ctfcli challenge.yml or NYU/CTF-Dojo challenge.json.
// Flag plaintext is hashed immediately; regex flags are ignored with a warning;
// flag_check is never executed.
func parseCTFImport(filename string, data []byte) (*ctfImportResult, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%w: 导入文件为空", db.ErrCTFChallengeInvalid)
	}
	format := "challenge_yml"
	lowerName := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasSuffix(lowerName, ".json"):
		format = "challenge_json"
	case strings.HasSuffix(lowerName, ".yml"), strings.HasSuffix(lowerName, ".yaml"):
		format = "challenge_yml"
	case trimmed[0] == '{':
		format = "challenge_json"
	}
	root := map[string]any{}
	if format == "challenge_json" {
		if err := json.Unmarshal(trimmed, &root); err != nil {
			return nil, fmt.Errorf("%w: challenge.json 解析失败: %v", db.ErrCTFChallengeInvalid, err)
		}
	} else {
		if err := yaml.Unmarshal(trimmed, &root); err != nil {
			return nil, fmt.Errorf("%w: challenge.yml 解析失败: %v", db.ErrCTFChallengeInvalid, err)
		}
	}

	res := &ctfImportResult{Fields: ctfImportFields{SourceFormat: format}}
	title := ctfImportString(mustGet(root, "name", "title"))
	if title == "" {
		return nil, fmt.Errorf("%w: 缺少题名（name 或 title）", db.ErrCTFChallengeInvalid)
	}
	res.Fields.Title = title
	if v, ok := ctfImportGet(root, "description", "content", "problem_statement"); ok {
		res.Fields.Description = ctfImportString(v)
	}
	rawCategory := ""
	if v, ok := ctfImportGet(root, "category", "categories"); ok {
		if s := ctfImportString(v); s != "" {
			rawCategory = s
		} else if list := ctfImportStrings(v); len(list) > 0 {
			rawCategory = list[0]
		}
	}
	// Cybench-style categories[]: first is the category, the rest become tags.
	extraTags := []string{}
	if list := ctfImportStrings(mustGet(root, "categories")); len(list) > 1 {
		extraTags = append(extraTags, list[1:]...)
	}
	canonical := normalizeCTFCategory(rawCategory)
	res.Fields.Category = canonical
	meta := map[string]any{}
	if ctfCategoryNeedsRaw(rawCategory, canonical) {
		meta["category_raw"] = strings.TrimSpace(rawCategory)
	}

	if v, ok := ctfImportGet(root, "points", "value", "score"); ok {
		if n, ok := ctfImportInt(v); ok {
			res.Fields.Points = n
		}
	}
	if v, ok := ctfImportGet(root, "difficulty"); ok {
		res.Fields.Difficulty = ctfImportString(v)
	}
	explicitType := ""
	if v, ok := ctfImportGet(root, "type"); ok {
		explicitType = strings.ToLower(ctfImportString(v))
	}
	if v, ok := ctfImportGet(root, "connection_info"); ok {
		res.Fields.ConnectionInfo = ctfImportString(v)
	}
	box := ""
	if v, ok := ctfImportGet(root, "box", "host", "target_host", "target"); ok {
		box = ctfImportString(v)
	}
	internalPort := 0
	if v, ok := ctfImportGet(root, "internal_port", "port"); ok {
		if n, ok := ctfImportInt(v); ok {
			internalPort = n
		}
	}
	if res.Fields.ConnectionInfo == "" && box != "" {
		if internalPort > 0 && !strings.Contains(box, ":") {
			res.Fields.ConnectionInfo = fmt.Sprintf("%s:%d", box, internalPort)
		} else {
			res.Fields.ConnectionInfo = box
		}
	}
	if rawTargets, ok := ctfImportGet(root, "targets"); ok {
		if b := ctfImportJSONBytes(rawTargets); len(b) > 0 {
			res.Fields.Targets = b
		}
	}
	if len(res.Fields.Targets) == 0 && box != "" {
		target := map[string]any{"host": box, "source": "import"}
		if internalPort > 0 {
			target["port"] = internalPort
		}
		res.Fields.Targets = ctfImportJSONBytes([]map[string]any{target})
	}
	tags := ctfImportStrings(mustGet(root, "tags"))
	tags = append(tags, extraTags...)
	topics := ctfImportStrings(mustGet(root, "topics"))
	if len(tags) > 0 {
		res.Fields.Tags = ctfImportJSONBytes(tags)
	}
	if len(topics) > 0 {
		res.Fields.Topics = ctfImportJSONBytes(topics)
	}
	if v, ok := ctfImportGet(root, "source_event", "event", "competition"); ok {
		res.Fields.SourceEvent = ctfImportString(v)
	}
	if v, ok := ctfImportGet(root, "source_year", "year"); ok {
		res.Fields.SourceYear = ctfImportString(v)
	}
	if v, ok := ctfImportGet(root, "attribution", "author"); ok {
		res.Fields.Attribution = ctfImportString(v)
	}
	if v, ok := ctfImportGet(root, "source_id", "id"); ok {
		res.Fields.SourceID = ctfImportString(v)
	}
	if v, ok := ctfImportGet(root, "flag_format"); ok {
		res.Fields.FlagFormat = ctfImportString(v)
	}
	if v, ok := ctfImportGet(root, "flag_logic", "logic"); ok {
		switch strings.ToLower(ctfImportString(v)) {
		case "any":
			res.Fields.FlagLogic = db.CTFFlagLogicAny
		case "all":
			res.Fields.FlagLogic = db.CTFFlagLogicAll
		case "team":
			res.Fields.FlagLogic = db.CTFFlagLogicAny
		}
	}
	if v, ok := ctfImportGet(root, "state"); ok {
		switch s := strings.ToLower(ctfImportString(v)); s {
		case db.CTFChallengeStateDraft, db.CTFChallengeStateReady, db.CTFChallengeStateArchived:
			res.Fields.State = s
		}
	}
	if v, ok := ctfImportGet(root, "timeout_seconds"); ok {
		if n, ok := ctfImportInt(v); ok && n >= 0 {
			res.Fields.TimeoutSeconds = n
		}
	}
	if v, ok := ctfImportGet(root, "worker_count"); ok {
		if n, ok := ctfImportInt(v); ok && n >= 0 {
			res.Fields.WorkerCount = n
		}
	}
	if v, ok := ctfImportGet(root, "max_attempts", "attempts"); ok {
		if n, ok := ctfImportInt(v); ok && n >= 0 {
			res.Fields.MaxAttempts = n
		}
	}
	for _, key := range []string{"hints", "solution", "requirements", "next"} {
		if v, ok := ctfImportGet(root, key); ok {
			meta[key] = v
		}
	}
	if v, ok := ctfImportGet(root, "compose"); ok {
		meta["compose"] = v
		res.warnf("compose 字段已保存到 metadata；容器编排不在 v1 执行范围")
	}
	if v, ok := ctfImportGet(root, "flag_check"); ok {
		if s := ctfImportString(v); s != "" || ctfImportMap(v) != nil {
			res.warnf("flag_check 未执行（导入不执行外部检查脚本）")
		}
	}

	// flags: ctfcli list (string | {type, content, data}) OR json flag/sha256_flag.
	flagsVal, hasFlags := ctfImportGet(root, "flags")
	if hasFlags {
		if list := ctfImportList(flagsVal); len(list) == 0 {
			if s := ctfImportString(flagsVal); s != "" {
				res.addFlagHash(db.HashCTFFlagValue(s, true), true)
			}
		}
		for _, item := range ctfImportList(flagsVal) {
			if m := ctfImportMap(item); m != nil {
				ftype := strings.ToLower(ctfImportString(mustGet(m, "type")))
				content := ctfImportString(mustGet(m, "content", "value", "flag"))
				if content == "" {
					content = ctfImportString(mustGet(m, "data"))
				}
				caseInsensitive := ftype == "case_insensitive"
				if v, ok := ctfImportGet(m, "case_insensitive"); ok {
					if b, ok := v.(bool); ok && b {
						caseInsensitive = true
					}
				}
				switch ftype {
				case "regex":
					if res.Fields.FlagFormat == "" {
						res.Fields.FlagFormat = content
					}
					res.warnf("regex 类型的 flag 未建哈希（v1 仅支持 static 精确校验）")
					continue
				case "", "static", "case_insensitive":
					if content == "" {
						res.warnf("有一项 flag 缺少 content，已忽略")
						continue
					}
					res.addFlagHash(db.HashCTFFlagValue(content, !caseInsensitive), !caseInsensitive)
				default:
					res.warnf("不支持的 flag 类型 %q，已忽略", ftype)
				}
				continue
			}
			if s := ctfImportString(item); s != "" {
				res.addFlagHash(db.HashCTFFlagValue(s, true), true)
			}
		}
	}
	if !hasFlags || len(res.Flags) == 0 {
		shaPlain := ""
		if v, ok := ctfImportGet(root, "sha256_flag"); ok {
			if m := ctfImportMap(v); m != nil {
				shaPlain = ctfImportString(mustGet(m, "sha256", "value", "content"))
			} else {
				shaPlain = ctfImportString(v)
			}
		}
		plain := ""
		if v, ok := ctfImportGet(root, "flag"); ok {
			if m := ctfImportMap(v); m != nil {
				if s := ctfImportString(mustGet(m, "sha256")); s != "" {
					if shaPlain == "" {
						shaPlain = s
					}
				}
				plain = ctfImportString(mustGet(m, "content", "value", "flag"))
			} else {
				plain = ctfImportString(v)
			}
		}
		if shaPlain != "" {
			hash := strings.ToLower(strings.TrimSpace(shaPlain))
			if !validSHA256Hex(hash) {
				return nil, fmt.Errorf("%w: sha256_flag 必须是 64 位十六进制", db.ErrCTFFlagInvalid)
			}
			if plain != "" && db.HashCTFFlagValue(plain, true) != hash {
				res.warnf("sha256_flag 与 flag 明文不一致，已采用 sha256_flag")
			}
			res.addFlagHash(hash, true)
		} else if plain != "" {
			res.addFlagHash(db.HashCTFFlagValue(plain, true), true)
		}
	}
	if len(res.Flags) == 0 {
		res.warnf("未找到可校验的静态 flag（提交将记为 unverified，需操作员人工确认）")
	}

	res.ListedFiles = ctfImportFileNames(mustGet(root, "files"))
	if explicitType != "" {
		if ctfImportValidType(explicitType) {
			res.Fields.Type = explicitType
		} else {
			res.warnf("未知题目类型 %q，已按附件/远程信息推断", explicitType)
		}
	}
	if res.Fields.Type == "" {
		switch {
		case res.Fields.ConnectionInfo != "" && len(res.ListedFiles) > 0:
			res.Fields.Type = db.CTFChallengeTypeMixed
		case res.Fields.ConnectionInfo != "":
			res.Fields.Type = db.CTFChallengeTypeRemote
		default:
			res.Fields.Type = db.CTFChallengeTypeAttachment
		}
	}

	required := 0
	if v, ok := ctfImportGet(root, "required_flag_count"); ok {
		if n, ok := ctfImportInt(v); ok && n > 0 {
			required = n
		}
	}
	if res.Fields.FlagLogic == "" {
		res.Fields.FlagLogic = db.CTFFlagLogicAny
	}
	required, rerr := ctfNormalizeRequiredFlagCount(res.Fields.FlagLogic, required, len(res.Flags))
	if rerr != nil {
		return nil, rerr
	}
	res.Fields.RequiredFlagCount = required
	if len(meta) > 0 {
		res.Fields.Metadata = ctfImportJSONBytes(meta)
	}
	return res, nil
}

func mustGet(m map[string]any, keys ...string) any {
	v, _ := ctfImportGet(m, keys...)
	return v
}

// ctfImportToChallenge maps the parsed fields onto a DB row.
func ctfImportToChallenge(res *ctfImportResult) db.CTFChallenge {
	f := res.Fields
	return db.CTFChallenge{
		Title: f.Title, Description: f.Description, Category: f.Category, Points: f.Points,
		Difficulty: f.Difficulty, Type: f.Type, ConnectionInfo: f.ConnectionInfo,
		Targets: f.Targets, Tags: f.Tags, Topics: f.Topics, SourceEvent: f.SourceEvent,
		SourceYear: f.SourceYear, Attribution: f.Attribution, FlagFormat: f.FlagFormat,
		FlagLogic: f.FlagLogic, RequiredFlagCount: f.RequiredFlagCount,
		TimeoutSeconds: f.TimeoutSeconds, WorkerCount: f.WorkerCount, MaxAttempts: f.MaxAttempts,
		State: f.State, SourceFormat: f.SourceFormat, SourceID: f.SourceID, Metadata: f.Metadata,
	}
}

func ctfImportPatch(res *ctfImportResult) db.CTFChallengePatch {
	f := res.Fields
	title, desc, cat, diff, typ := f.Title, f.Description, f.Category, f.Difficulty, f.Type
	conn, ff, fl, se, sy, at := f.ConnectionInfo, f.FlagFormat, f.FlagLogic, f.SourceEvent, f.SourceYear, f.Attribution
	state, sf, sid := f.State, f.SourceFormat, f.SourceID
	points, req, timeout, workers, maxAttempts := f.Points, f.RequiredFlagCount, f.TimeoutSeconds, f.WorkerCount, f.MaxAttempts
	patch := db.CTFChallengePatch{
		Title: &title, Description: &desc, Category: &cat, Difficulty: &diff, Type: &typ,
		ConnectionInfo: &conn, FlagFormat: &ff, FlagLogic: &fl, SourceEvent: &se, SourceYear: &sy,
		Attribution: &at, Points: &points, RequiredFlagCount: &req, TimeoutSeconds: &timeout,
		WorkerCount: &workers, MaxAttempts: &maxAttempts, SourceFormat: &sf, SourceID: &sid,
		Targets: f.Targets, Tags: f.Tags, Topics: f.Topics, Metadata: f.Metadata,
	}
	if state != "" {
		patch.State = &state
	}
	return patch
}

func (r *ctfImportResult) preview(fileNames []string) map[string]any {
	f := r.Fields
	return map[string]any{
		"title": f.Title, "description": f.Description, "category": f.Category, "points": f.Points,
		"difficulty": f.Difficulty, "type": f.Type, "connection_info": f.ConnectionInfo,
		"targets": ctfRawOr(f.Targets, "[]"), "tags": ctfRawOr(f.Tags, "[]"), "topics": ctfRawOr(f.Topics, "[]"),
		"source_event": f.SourceEvent, "source_year": f.SourceYear, "attribution": f.Attribution,
		"flag_format": f.FlagFormat, "flag_logic": f.FlagLogic, "required_flag_count": f.RequiredFlagCount,
		"timeout_seconds": f.TimeoutSeconds, "worker_count": f.WorkerCount, "max_attempts": f.MaxAttempts,
		"state": f.State, "source_format": f.SourceFormat, "source_id": f.SourceID,
		"metadata":        ctfRawOr(f.Metadata, "{}"),
		"flag_configured": len(r.Flags) > 0, "flags_configured": len(r.Flags) > 0,
		"expected_flags": len(r.Flags), "files": fileNames, "warnings": r.Warnings,
	}
}

// ctfImportAttachmentHeaders returns the attachment multipart headers, leaving
// the "file" field (the challenge definition itself) out.
func ctfImportAttachmentHeaders(form *multipart.Form) []*multipart.FileHeader {
	if form == nil {
		return nil
	}
	out := []*multipart.FileHeader{}
	for _, key := range []string{"files", "files[]", "attachments", "file[]"} {
		out = append(out, form.File[key]...)
	}
	return out
}

func ctfFirstFileHeader(form *multipart.Form, keys ...string) *multipart.FileHeader {
	if form == nil {
		return nil
	}
	for _, key := range keys {
		if list := form.File[key]; len(list) > 0 {
			return list[0]
		}
	}
	return nil
}

func (s *Server) findCTFImportDuplicate(ctx context.Context, res *ctfImportResult) (*db.CTFChallenge, error) {
	queries := []string{}
	if t := strings.TrimSpace(res.Fields.Title); t != "" {
		queries = append(queries, t)
	}
	if sid := strings.TrimSpace(res.Fields.SourceID); sid != "" {
		queries = append(queries, sid)
	}
	seen := map[int64]bool{}
	candidates := []*db.CTFChallenge{}
	for _, q := range queries {
		list, _, err := s.m.pg.ListCTFChallenges(ctx, db.CTFChallengeFilter{Query: q, Limit: 100})
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			if c == nil || seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			candidates = append(candidates, c)
		}
	}
	for _, c := range candidates {
		// (source_format, source_id) — external id is the strongest identity.
		if res.Fields.SourceID != "" && c.SourceID == res.Fields.SourceID &&
			c.SourceFormat == res.Fields.SourceFormat {
			return c, nil
		}
		// (source_event, source_year, title)
		if res.Fields.SourceEvent != "" && c.SourceEvent == res.Fields.SourceEvent &&
			c.SourceYear == res.Fields.SourceYear && c.Title == res.Fields.Title {
			return c, nil
		}
		// title-only for manual/imports with no external identifiers
		if res.Fields.SourceID == "" && res.Fields.SourceEvent == "" && c.Title == res.Fields.Title &&
			c.SourceID == "" && c.SourceEvent == "" {
			return c, nil
		}
	}
	return nil, nil
}

func ctfImportStateFromForm(r *http.Request, res *ctfImportResult) (string, error) {
	state := strings.ToLower(strings.TrimSpace(r.FormValue("state")))
	if state == "" {
		state = res.Fields.State
	}
	if state == "" {
		state = db.CTFChallengeStateReady
	}
	switch state {
	case db.CTFChallengeStateDraft, db.CTFChallengeStateReady, db.CTFChallengeStateArchived:
		return state, nil
	default:
		return "", fmt.Errorf("%w: 不支持的 state %q", db.ErrCTFChallengeInvalid, state)
	}
}

// ctfImportChallenge handles POST /api/ctf/challenges/import (multipart).
func (s *Server) ctfImportChallenge(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCTFChallengeUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析导入请求失败或超出大小限制: "+err.Error())
		return
	}
	hdr := ctfFirstFileHeader(r.MultipartForm, "file", "challenge", "challenge.yml", "challenge.json")
	if hdr == nil {
		writeErr(w, http.StatusBadRequest, "缺少题目文件（form 字段 file）")
		return
	}
	f, err := hdr.Open()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "打开题目文件失败: "+err.Error())
		return
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxCTFChallengeDefinitionBytes+1))
	_ = f.Close()
	if readErr != nil {
		writeErr(w, http.StatusBadRequest, "读取题目文件失败: "+readErr.Error())
		return
	}
	if len(data) > maxCTFChallengeDefinitionBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "题目文件过大")
		return
	}
	res, err := parseCTFImport(hdr.Filename, data)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	ctx := r.Context()
	state, err := ctfImportStateFromForm(r, res)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	res.Fields.State = state

	attachmentHeaders := ctfImportAttachmentHeaders(r.MultipartForm)
	uploadedNames := make([]string, 0, len(attachmentHeaders))
	uploadedSet := map[string]bool{}
	for _, h := range attachmentHeaders {
		name := h.Filename
		if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
			name = name[i+1:]
		}
		uploadedNames = append(uploadedNames, name)
		uploadedSet[name] = true
	}
	for _, listed := range res.ListedFiles {
		if !uploadedSet[listed] {
			res.warnf("challenge 文件中列出的附件 %q 未随本次导入上传，未登记", listed)
		}
	}

	existing, err := s.findCTFImportDuplicate(ctx, res)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	conflicts := []map[string]any{}
	if existing != nil {
		conflicts = append(conflicts, map[string]any{
			"existing_id": existing.ID, "title": existing.Title, "reason": "same title/source",
		})
	}

	preview := strings.ToLower(strings.TrimSpace(r.FormValue("preview"))) == "1" ||
		strings.ToLower(strings.TrimSpace(r.URL.Query().Get("preview"))) == "1"
	previewObj := res.preview(uploadedNames)
	if preview {
		writeJSON(w, http.StatusOK, map[string]any{
			"preview": previewObj, "previews": []any{previewObj}, "items": []any{previewObj},
			"conflicts": conflicts, "warnings": res.Warnings,
		})
		return
	}

	mode := strings.ToLower(strings.TrimSpace(ctfFirstNonEmpty(r.FormValue("conflict"), r.FormValue("mode"), r.FormValue("on_conflict"))))
	if existing != nil {
		switch mode {
		case "overwrite", "update", "replace":
			updated, err := s.m.pg.UpdateCTFChallenge(ctx, existing.ID, ctfImportPatch(res))
			if err != nil {
				writeCTFError(w, err)
				return
			}
			if len(res.Flags) > 0 {
				if err := s.replaceCTFChallengeFlags(ctx, existing.ID, res.Flags); err != nil {
					writeCTFError(w, err)
					return
				}
			}
			imported, fileWarnings := s.ctfImportSaveAttachments(ctx, existing.ID, attachmentHeaders)
			res.Warnings = append(res.Warnings, fileWarnings...)
			refreshed, err := s.m.pg.GetCTFChallenge(ctx, existing.ID)
			if err != nil || refreshed == nil {
				if err == nil {
					err = db.ErrCTFChallengeNotFound
				}
				writeCTFError(w, err)
				return
			}
			dto, err := s.ctfChallengeDTO(ctx, refreshed, true)
			if err != nil {
				writeCTFError(w, err)
				return
			}
			_ = updated
			writeJSON(w, http.StatusOK, map[string]any{
				"action": "updated", "challenge": dto, "items": []any{dto},
				"warnings": res.Warnings, "imported_files": imported, "conflicts": conflicts,
			})
			return
		case "create", "new", "force":
			// fall through to create a new challenge
		default:
			dto, _ := s.ctfChallengeDTO(ctx, existing, true)
			resp := map[string]any{
				"action": "skipped", "skipped": true, "conflict": true, "existing_id": existing.ID,
				"warnings": res.Warnings, "conflicts": conflicts,
			}
			if dto.ID > 0 {
				resp["challenge"] = dto
				resp["items"] = []any{dto}
			}
			writeJSON(w, http.StatusOK, resp)
			return
		}
	}

	created, err := s.m.pg.CreateCTFChallenge(ctx, ctfImportToChallenge(res))
	if err != nil {
		writeCTFError(w, err)
		return
	}
	cleanup := func() {
		if _, derr := s.m.pg.ExecContext(ctx, `DELETE FROM ctf_challenges WHERE id=$1`, created.ID); derr != nil {
			log.Printf("[ctf] 导入回滚 challenge %d 失败: %v", created.ID, derr)
		}
		if dir := s.ctfChallengeDir(created.ID); dir != "" {
			_ = removeCTFDir(dir)
		}
	}
	if len(res.Flags) > 0 {
		if err := s.replaceCTFChallengeFlags(ctx, created.ID, res.Flags); err != nil {
			cleanup()
			writeCTFError(w, err)
			return
		}
	}
	imported, fileWarnings := s.ctfImportSaveAttachments(ctx, created.ID, attachmentHeaders)
	res.Warnings = append(res.Warnings, fileWarnings...)
	for _, wmsg := range fileWarnings {
		if strings.Contains(wmsg, "保存附件") {
			// A hard upload failure is not recoverable for this import.
			cleanup()
			writeErr(w, http.StatusInternalServerError, wmsg)
			return
		}
	}
	refreshed, err := s.m.pg.GetCTFChallenge(ctx, created.ID)
	if err != nil || refreshed == nil {
		if err == nil {
			err = db.ErrCTFChallengeNotFound
		}
		writeCTFError(w, err)
		return
	}
	dto, err := s.ctfChallengeDTO(ctx, refreshed, true)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"action": "created", "challenge": dto, "items": []any{dto},
		"warnings": res.Warnings, "imported_files": imported, "conflicts": conflicts,
	})
}

// ctfImportSaveAttachments stores the multipart attachments. Duplicate filenames
// are reported as warnings and skipped; hard errors are returned as warnings
// prefixed with "保存附件" so the caller can roll the import back.
func (s *Server) ctfImportSaveAttachments(ctx context.Context, challengeID int64, headers []*multipart.FileHeader) (int, []string) {
	saved := 0
	warnings := []string{}
	for _, hdr := range headers {
		if hdr.Size > maxCTFChallengeFileBytes {
			warnings = append(warnings, fmt.Sprintf("保存附件 %q 失败: 超过大小上限", hdr.Filename))
			continue
		}
		f, err := hdr.Open()
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("保存附件 %q 失败: %v", hdr.Filename, err))
			continue
		}
		_, serr := s.saveCTFChallengeFile(ctx, challengeID, hdr.Filename, f)
		_ = f.Close()
		if serr != nil {
			if errors.Is(serr, db.ErrCTFChallengeFileConflict) {
				warnings = append(warnings, fmt.Sprintf("附件 %q 已存在，已跳过", hdr.Filename))
				continue
			}
			warnings = append(warnings, fmt.Sprintf("保存附件 %q 失败: %v", hdr.Filename, serr))
			continue
		}
		saved++
	}
	return saved, warnings
}

func ctfFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

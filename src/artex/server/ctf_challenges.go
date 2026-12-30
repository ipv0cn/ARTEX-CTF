package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
)

// ---------------------------------------------------------------------------
// CTF challenge DTOs (snake_case, the contract the /ctf frontend consumes).
// Expected flag values/hashes are NEVER part of any DTO.
// ---------------------------------------------------------------------------

type ctfChallengeFileDTO struct {
	ID          int64     `json:"id"`
	ChallengeID int64     `json:"challenge_id"`
	Filename    string    `json:"filename"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	Mime        string    `json:"mime"`
	CreatedAt   time.Time `json:"created_at"`
}

func ctfFileDTO(f *db.CTFChallengeFile) ctfChallengeFileDTO {
	return ctfChallengeFileDTO{
		ID: f.ID, ChallengeID: f.ChallengeID, Filename: f.Filename, Size: f.Size,
		SHA256: f.SHA256, Mime: f.Mime, CreatedAt: f.CreatedAt,
	}
}

func ctfFileDTOs(list []*db.CTFChallengeFile) []ctfChallengeFileDTO {
	out := make([]ctfChallengeFileDTO, 0, len(list))
	for _, f := range list {
		if f != nil {
			out = append(out, ctfFileDTO(f))
		}
	}
	return out
}

type ctfAttemptSummaryDTO struct {
	TaskID         string     `json:"task_id"`
	AttemptNo      int        `json:"attempt_no"`
	Status         string     `json:"status"`
	WorkerCount    int        `json:"worker_count,omitempty"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	TerminalReason string     `json:"terminal_reason,omitempty"`
}

type ctfChallengeDTO struct {
	ID                int64                  `json:"id"`
	Title             string                 `json:"title"`
	Description       string                 `json:"description"`
	Category          string                 `json:"category"`
	Points            int                    `json:"points"`
	Difficulty        string                 `json:"difficulty"`
	Type              string                 `json:"type"`
	ConnectionInfo    string                 `json:"connection_info"`
	Targets           json.RawMessage        `json:"targets"`
	Tags              json.RawMessage        `json:"tags"`
	Topics            json.RawMessage        `json:"topics"`
	SourceEvent       string                 `json:"source_event"`
	SourceYear        string                 `json:"source_year"`
	Attribution       string                 `json:"attribution"`
	FlagFormat        string                 `json:"flag_format"`
	FlagLogic         string                 `json:"flag_logic"`
	RequiredFlagCount int                    `json:"required_flag_count"`
	TimeoutSeconds    int                    `json:"timeout_seconds"`
	WorkerCount       int                    `json:"worker_count"`
	MaxAttempts       int                    `json:"max_attempts"`
	State             string                 `json:"state"`
	SourceFormat      string                 `json:"source_format"`
	SourceID          string                 `json:"source_id"`
	Metadata          json.RawMessage        `json:"metadata"`
	Hints             json.RawMessage        `json:"hints,omitempty"`
	SolvedAt          *time.Time             `json:"solved_at,omitempty"`
	Status            string                 `json:"status"`
	ActiveTaskID      *string                `json:"active_task_id,omitempty"`
	AttemptsCount     int                    `json:"attempts_count"`
	GotFlags          int                    `json:"got_flags"`
	RequiredFlags     int                    `json:"required_flags"`
	ExpectedFlags     int                    `json:"expected_flags"`
	ExpectedFlagsCnt  int                    `json:"expected_flags_count"`
	FlagConfigured    bool                   `json:"flag_configured"`
	FlagStatus        string                 `json:"flag_status"`
	Files             []ctfChallengeFileDTO  `json:"files"`
	AttemptsSummary   []ctfAttemptSummaryDTO `json:"attempts_summary"`
	CreatedAt         time.Time              `json:"created_at"`
	UpdatedAt         time.Time              `json:"updated_at"`
}

// ctfChallengeDTOs builds DTOs (with file metadata) for a list of challenges.
func (s *Server) ctfChallengeDTOs(ctx context.Context, list []*db.CTFChallenge, withAttempts bool) ([]ctfChallengeDTO, error) {
	out := make([]ctfChallengeDTO, 0, len(list))
	for _, c := range list {
		dto, err := s.ctfChallengeDTO(ctx, c, withAttempts)
		if err != nil {
			return nil, err
		}
		out = append(out, dto)
	}
	return out, nil
}

func (s *Server) ctfChallengeDTO(ctx context.Context, c *db.CTFChallenge, withAttempts bool) (ctfChallengeDTO, error) {
	if c == nil {
		return ctfChallengeDTO{}, db.ErrCTFChallengeNotFound
	}
	files, err := s.m.pg.ListCTFChallengeFiles(ctx, c.ID)
	if err != nil {
		return ctfChallengeDTO{}, err
	}
	required := c.RequiredFlagCount
	if required < 1 {
		required = 1
	}
	dto := ctfChallengeDTO{
		ID: c.ID, Title: c.Title, Description: c.Description, Category: c.Category,
		Points: c.Points, Difficulty: c.Difficulty, Type: c.Type, ConnectionInfo: c.ConnectionInfo,
		Targets: ctfRawOr(c.Targets, "[]"), Tags: ctfRawOr(c.Tags, "[]"), Topics: ctfRawOr(c.Topics, "[]"),
		SourceEvent: c.SourceEvent, SourceYear: c.SourceYear, Attribution: c.Attribution,
		FlagFormat: c.FlagFormat, FlagLogic: c.FlagLogic, RequiredFlagCount: required,
		TimeoutSeconds: c.TimeoutSeconds, WorkerCount: c.WorkerCount, MaxAttempts: c.MaxAttempts,
		State: c.State, SourceFormat: c.SourceFormat, SourceID: c.SourceID,
		Metadata: ctfRawOr(c.Metadata, "{}"), Hints: ctfMetadataHints(c.Metadata),
		SolvedAt: c.SolvedAt, Status: c.Status,
		AttemptsCount: c.AttemptsCount, GotFlags: c.AcceptedFlagCount, RequiredFlags: required,
		ExpectedFlags: c.ExpectedFlagCount, ExpectedFlagsCnt: c.ExpectedFlagCount,
		FlagConfigured: c.FlagConfigured,
		FlagStatus:     ctfFlagStatus(c), Files: ctfFileDTOs(files),
		AttemptsSummary: []ctfAttemptSummaryDTO{},
		CreatedAt:       c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
	if c.ActiveTaskID != nil && *c.ActiveTaskID > 0 {
		id := strconv.FormatInt(*c.ActiveTaskID, 10)
		dto.ActiveTaskID = &id
	}
	if withAttempts {
		summary, err := s.ctfAttemptSummaries(ctx, c.ID)
		if err != nil {
			return ctfChallengeDTO{}, err
		}
		dto.AttemptsSummary = summary
	}
	return dto, nil
}

func ctfRawOr(raw json.RawMessage, def string) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage(def)
	}
	return raw
}

func ctfFlagStatus(c *db.CTFChallenge) string {
	switch {
	case c.SolvedAt != nil:
		return "solved"
	case c.AcceptedFlagCount > 0:
		return "partial"
	default:
		return "none"
	}
}

// ---------------------------------------------------------------------------
// Category normalization (fixed enum + aliases; unknown -> misc, raw kept in
// metadata.category_raw).
// ---------------------------------------------------------------------------

var ctfCategoryAliases = map[string]string{
	"web": "web", "pwn": "pwn", "rev": "rev", "reverse": "rev", "reversing": "rev",
	"crypto": "crypto", "cryptography": "crypto", "misc": "misc", "forensics": "forensics",
	"forensic": "forensics", "osint": "osint", "ai": "ai-ml", "ai-ml": "ai-ml", "ml": "ai-ml",
	"mobile": "mobile", "blockchain": "blockchain", "web3": "blockchain", "hardware": "hardware",
	"ppc": "ppc",
}

func normalizeCTFCategory(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "misc"
	}
	if c, ok := ctfCategoryAliases[v]; ok {
		return c
	}
	return "misc"
}

func ctfCategoryNeedsRaw(raw, canonical string) bool {
	v := strings.ToLower(strings.TrimSpace(raw))
	return v != "" && v != canonical
}

// ctfMetadataSet sets/replaces one key in a JSON object metadata blob.
func ctfMetadataSet(raw json.RawMessage, key string, val any) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	m := map[string]any{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	m[key] = val
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

// ctfMetadataHints reads metadata.hints back for the DTO.
func ctfMetadataHints(raw json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	h, ok := m["hints"]
	if !ok || len(bytes.TrimSpace(h)) == 0 || bytes.Equal(bytes.TrimSpace(h), []byte("null")) {
		return nil
	}
	return h
}

func ctfMetadataWith(raw json.RawMessage, key string, val any) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	m := map[string]any{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	if _, exists := m[key]; exists {
		return raw
	}
	m[key] = val
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

func validSHA256Hex(v string) bool {
	if len(v) != 64 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Requests
// ---------------------------------------------------------------------------

type ctfFlagInput struct {
	ExpectedFlag   string `json:"expected_flag"`
	ExpectedSHA256 string `json:"expected_sha256"`
	Flag           string `json:"flag"`
	Content        string `json:"content"`
	Value          string `json:"value"`
	Type           string `json:"type"`
	CaseSensitive  *bool  `json:"case_sensitive"`
	Required       *bool  `json:"required"`
}

// ctfParseFlagRaw accepts the flexible shapes the UI (and imports) send for a
// flag field: a plain string, a single object, or an array of either.
func ctfParseFlagRaw(raw json.RawMessage) ([]ctfFlagInput, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil, err
		}
		if strings.TrimSpace(s) == "" {
			return nil, nil
		}
		return []ctfFlagInput{{ExpectedFlag: s}}, nil
	case '[':
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
		out := []ctfFlagInput{}
		for _, item := range items {
			sub, err := ctfParseFlagRaw(item)
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		}
		return out, nil
	case '{':
		var in ctfFlagInput
		if err := json.Unmarshal(trimmed, &in); err != nil {
			return nil, err
		}
		if t := strings.ToLower(strings.TrimSpace(in.Type)); t == "regex" {
			return nil, fmt.Errorf("%w: regex 类型的 flag 不在 v1 支持范围", db.ErrCTFFlagInvalid)
		}
		return []ctfFlagInput{in}, nil
	default:
		return nil, fmt.Errorf("%w: 无法解析 flag 值", db.ErrCTFFlagInvalid)
	}
}

func ctfParseFlagFields(fields ...json.RawMessage) ([]ctfFlagInput, bool, error) {
	out := []ctfFlagInput{}
	provided := false
	for _, raw := range fields {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			continue
		}
		provided = true
		items, err := ctfParseFlagRaw(raw)
		if err != nil {
			return nil, true, err
		}
		out = append(out, items...)
	}
	return out, provided, nil
}

func ctfApplyCaseSensitive(list []ctfFlagInput, cs *bool) []ctfFlagInput {
	if cs == nil {
		return list
	}
	out := make([]ctfFlagInput, len(list))
	copy(out, list)
	for i := range out {
		if out[i].CaseSensitive == nil {
			v := *cs
			out[i].CaseSensitive = &v
		}
	}
	return out
}

func ctfResolveFlagInputs(list []ctfFlagInput) ([]db.CTFChallengeFlagInput, error) {
	out := make([]db.CTFChallengeFlagInput, 0, len(list))
	seen := map[string]bool{}
	for i, in := range list {
		plain := strings.TrimSpace(in.ExpectedFlag)
		if plain == "" {
			plain = strings.TrimSpace(in.Flag)
		}
		if plain == "" {
			plain = strings.TrimSpace(in.Content)
		}
		if plain == "" {
			plain = strings.TrimSpace(in.Value)
		}
		cs := true
		if in.CaseSensitive != nil {
			cs = *in.CaseSensitive
		}
		sha := strings.ToLower(strings.TrimSpace(in.ExpectedSHA256))
		if plain != "" {
			sha = db.HashCTFFlagValue(plain, cs)
		} else {
			if sha == "" {
				return nil, fmt.Errorf("%w: 第 %d 个 flag 缺少 expected_flag 或 expected_sha256", db.ErrCTFFlagInvalid, i+1)
			}
			if !validSHA256Hex(sha) {
				return nil, fmt.Errorf("%w: 第 %d 个 flag 的 expected_sha256 必须是 64 位小写十六进制", db.ErrCTFFlagInvalid, i+1)
			}
		}
		if seen[sha] {
			continue
		}
		seen[sha] = true
		caseSensitive := cs
		required := in.Required
		out = append(out, db.CTFChallengeFlagInput{
			Kind: db.CTFFlagKindStatic, ExpectedSHA256: sha, CaseSensitive: &caseSensitive, Required: required,
		})
	}
	return out, nil
}

// ctfNormalizeRequiredFlagCount keeps required_flag_count consistent with
// flag_logic: for "all" the required count is the number of expected flags
// (one flag set → one required); otherwise the caller's count is used (default
// 1) and may not exceed the number of configured flags.
func ctfNormalizeRequiredFlagCount(logic string, required, flagCount int) (int, error) {
	if strings.EqualFold(strings.TrimSpace(logic), db.CTFFlagLogicAll) && flagCount > 0 {
		return flagCount, nil
	}
	if required <= 0 {
		required = 1
	}
	if flagCount > 0 && required > flagCount {
		return 0, fmt.Errorf("%w: required_flag_count (%d) 不能大于预期 flag 数量 (%d)", db.ErrCTFChallengeInvalid, required, flagCount)
	}
	return required, nil
}

type ctfChallengeRequest struct {
	Title             string          `json:"title"`
	Description       string          `json:"description"`
	Category          string          `json:"category"`
	Points            int             `json:"points"`
	Difficulty        string          `json:"difficulty"`
	Type              string          `json:"type"`
	ConnectionInfo    string          `json:"connection_info"`
	Targets           json.RawMessage `json:"targets"`
	Tags              json.RawMessage `json:"tags"`
	Topics            json.RawMessage `json:"topics"`
	SourceEvent       string          `json:"source_event"`
	SourceYear        string          `json:"source_year"`
	Attribution       string          `json:"attribution"`
	FlagFormat        string          `json:"flag_format"`
	FlagLogic         string          `json:"flag_logic"`
	RequiredFlagCount int             `json:"required_flag_count"`
	TimeoutSeconds    int             `json:"timeout_seconds"`
	TimeoutSec        *int            `json:"timeout_sec"`
	WorkerCount       int             `json:"worker_count"`
	MaxAttempts       int             `json:"max_attempts"`
	State             string          `json:"state"`
	SourceFormat      string          `json:"source_format"`
	SourceID          string          `json:"source_id"`
	Metadata          json.RawMessage `json:"metadata"`
	Hints             json.RawMessage `json:"hints"`
	ExpectedFlag      json.RawMessage `json:"expected_flag"`
	ExpectedFlags     json.RawMessage `json:"expected_flags"`
	ExpectedSHA256    string          `json:"expected_sha256"`
	Flag              json.RawMessage `json:"flag"`
	Flags             json.RawMessage `json:"flags"`
	FlagValues        json.RawMessage `json:"values"`
	CaseSensitive     *bool           `json:"case_sensitive"`
}

type ctfChallengePatchRequest struct {
	Title             *string         `json:"title"`
	Description       *string         `json:"description"`
	Category          *string         `json:"category"`
	Points            *int            `json:"points"`
	Difficulty        *string         `json:"difficulty"`
	Type              *string         `json:"type"`
	ConnectionInfo    *string         `json:"connection_info"`
	Targets           json.RawMessage `json:"targets"`
	Tags              json.RawMessage `json:"tags"`
	Topics            json.RawMessage `json:"topics"`
	SourceEvent       *string         `json:"source_event"`
	SourceYear        *string         `json:"source_year"`
	Attribution       *string         `json:"attribution"`
	FlagFormat        *string         `json:"flag_format"`
	FlagLogic         *string         `json:"flag_logic"`
	RequiredFlagCount *int            `json:"required_flag_count"`
	TimeoutSeconds    *int            `json:"timeout_seconds"`
	TimeoutSec        *int            `json:"timeout_sec"`
	WorkerCount       *int            `json:"worker_count"`
	MaxAttempts       *int            `json:"max_attempts"`
	State             *string         `json:"state"`
	SourceFormat      *string         `json:"source_format"`
	SourceID          *string         `json:"source_id"`
	Metadata          json.RawMessage `json:"metadata"`
	Hints             json.RawMessage `json:"hints"`
	ExpectedFlag      json.RawMessage `json:"expected_flag"`
	ExpectedFlags     json.RawMessage `json:"expected_flags"`
	ExpectedSHA256    *string         `json:"expected_sha256"`
	Flag              json.RawMessage `json:"flag"`
	Flags             json.RawMessage `json:"flags"`
	FlagValues        json.RawMessage `json:"values"`
	CaseSensitive     *bool           `json:"case_sensitive"`
}

// ctfRequestToChallenge maps a create request to a DB row.
func ctfRequestToChallenge(req ctfChallengeRequest) (db.CTFChallenge, []db.CTFChallengeFlagInput, error) {
	canonical := normalizeCTFCategory(req.Category)
	meta := req.Metadata
	if ctfCategoryNeedsRaw(req.Category, canonical) {
		meta = ctfMetadataWith(meta, "category_raw", strings.TrimSpace(req.Category))
	}
	if len(bytes.TrimSpace(req.Hints)) > 0 && !bytes.Equal(bytes.TrimSpace(req.Hints), []byte("null")) {
		var hv any
		if err := json.Unmarshal(req.Hints, &hv); err == nil {
			meta = ctfMetadataSet(meta, "hints", hv)
		}
	}
	flags, _, err := ctfParseFlagFields(req.Flags, req.ExpectedFlags, req.ExpectedFlag, req.Flag, req.FlagValues)
	if err != nil {
		return db.CTFChallenge{}, nil, err
	}
	if strings.TrimSpace(req.ExpectedSHA256) != "" {
		flags = append(flags, ctfFlagInput{ExpectedSHA256: req.ExpectedSHA256})
	}
	flags = ctfApplyCaseSensitive(flags, req.CaseSensitive)
	flagInputs, err := ctfResolveFlagInputs(flags)
	if err != nil {
		return db.CTFChallenge{}, nil, err
	}
	logic := strings.ToLower(strings.TrimSpace(req.FlagLogic))
	if logic == "" {
		logic = db.CTFFlagLogicAny
	}
	required, rerr := ctfNormalizeRequiredFlagCount(logic, req.RequiredFlagCount, len(flagInputs))
	if rerr != nil {
		return db.CTFChallenge{}, nil, rerr
	}
	req.FlagLogic = logic
	req.RequiredFlagCount = required
	in := db.CTFChallenge{
		Title: req.Title, Description: req.Description, Category: canonical, Points: req.Points,
		Difficulty: req.Difficulty, Type: req.Type, ConnectionInfo: req.ConnectionInfo,
		Targets: req.Targets, Tags: req.Tags, Topics: req.Topics,
		SourceEvent: req.SourceEvent, SourceYear: req.SourceYear, Attribution: req.Attribution,
		FlagFormat: req.FlagFormat, FlagLogic: req.FlagLogic, RequiredFlagCount: req.RequiredFlagCount,
		TimeoutSeconds: req.TimeoutSeconds, WorkerCount: req.WorkerCount, MaxAttempts: req.MaxAttempts,
		State: req.State, SourceFormat: req.SourceFormat, SourceID: req.SourceID, Metadata: meta,
	}
	return in, flagInputs, nil
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (s *Server) ctfListChallenges(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := db.CTFChallengeFilter{
		Query:    q.Get("q"),
		Category: q.Get("category"),
		State:    q.Get("state"),
		Status:   q.Get("status"),
		Limit:    atoiDefault(q.Get("limit"), 100),
		Offset:   atoiDefault(q.Get("offset"), 0),
	}
	if raw := strings.TrimSpace(q.Get("page_size")); raw != "" {
		pageSize := atoiDefault(raw, 100)
		if pageSize <= 0 {
			pageSize = 100
		}
		if pageSize > 500 {
			pageSize = 500
		}
		page := atoiDefault(q.Get("page"), 1)
		if page < 1 {
			page = 1
		}
		filter.Limit = pageSize
		filter.Offset = (page - 1) * pageSize
	}
	if raw := strings.TrimSpace(q.Get("solved")); raw != "" {
		switch strings.ToLower(raw) {
		case "true", "1":
			v := true
			filter.Solved = &v
		case "false", "0":
			v := false
			filter.Solved = &v
		default:
			writeErr(w, http.StatusBadRequest, "solved 必须是 true/false")
			return
		}
	}
	ctx := r.Context()
	list, total, err := s.m.pg.ListCTFChallenges(ctx, filter)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	dtos, err := s.ctfChallengeDTOs(ctx, list, false)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"challenges": dtos, "items": dtos, "total": total, "limit": filter.Limit, "offset": filter.Offset,
	})
}

func (s *Server) ctfCreateChallenge(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	var req ctfChallengeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		writeErr(w, http.StatusBadRequest, "title 为必填")
		return
	}
	if req.TimeoutSec != nil && req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = *req.TimeoutSec
	}
	in, flagInputs, err := ctfRequestToChallenge(req)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	ctx := r.Context()
	created, err := s.m.pg.CreateCTFChallenge(ctx, in)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if len(flagInputs) > 0 {
		if err := s.replaceCTFChallengeFlags(ctx, created.ID, flagInputs); err != nil {
			if _, delErr := s.m.pg.ExecContext(ctx, `DELETE FROM ctf_challenges WHERE id=$1`, created.ID); delErr != nil {
				log.Printf("[ctf] 回滚 challenge %d 失败: %v", created.ID, delErr)
			}
			writeCTFError(w, err)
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
	dto, err := s.ctfChallengeDTO(ctx, refreshed, false)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, dto)
}

func (s *Server) ctfGetChallenge(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	c, err := s.m.pg.GetCTFChallenge(ctx, id)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if c == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}
	dto, err := s.ctfChallengeDTO(ctx, c, true)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) ctfPatchChallenge(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	var req ctfChallengePatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if req.TimeoutSeconds == nil && req.TimeoutSec != nil {
		req.TimeoutSeconds = req.TimeoutSec
	}
	ctx := r.Context()
	existing, err := s.m.pg.GetCTFChallenge(ctx, id)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	if existing == nil {
		writeErr(w, http.StatusNotFound, "challenge not found")
		return
	}

	patch := db.CTFChallengePatch{
		Title: req.Title, Description: req.Description, Points: req.Points, Difficulty: req.Difficulty,
		Type: req.Type, ConnectionInfo: req.ConnectionInfo, Targets: req.Targets, Tags: req.Tags,
		Topics: req.Topics, SourceEvent: req.SourceEvent, SourceYear: req.SourceYear,
		Attribution: req.Attribution, FlagFormat: req.FlagFormat, FlagLogic: req.FlagLogic,
		RequiredFlagCount: req.RequiredFlagCount, TimeoutSeconds: req.TimeoutSeconds,
		WorkerCount: req.WorkerCount, MaxAttempts: req.MaxAttempts, State: req.State,
		SourceFormat: req.SourceFormat, SourceID: req.SourceID, Metadata: req.Metadata,
	}
	if req.Category != nil {
		canonical := normalizeCTFCategory(*req.Category)
		patch.Category = &canonical
		if ctfCategoryNeedsRaw(*req.Category, canonical) {
			meta := patch.Metadata
			if len(bytes.TrimSpace(meta)) == 0 {
				meta = existing.Metadata
			}
			patch.Metadata = ctfMetadataWith(meta, "category_raw", strings.TrimSpace(*req.Category))
		}
	}
	if len(bytes.TrimSpace(req.Hints)) > 0 && !bytes.Equal(bytes.TrimSpace(req.Hints), []byte("null")) {
		var hv any
		if err := json.Unmarshal(req.Hints, &hv); err == nil {
			meta := patch.Metadata
			if len(bytes.TrimSpace(meta)) == 0 {
				meta = existing.Metadata
			}
			patch.Metadata = ctfMetadataSet(meta, "hints", hv)
		}
	}

	// Collect flags when the request supplies any (replaces the expected set).
	var flagInputs []db.CTFChallengeFlagInput
	flagsProvided := false
	list, provided, perr := ctfParseFlagFields(req.Flags, req.ExpectedFlags, req.ExpectedFlag, req.Flag, req.FlagValues)
	if perr != nil {
		writeCTFError(w, perr)
		return
	}
	if provided {
		flagsProvided = true
	}
	if req.ExpectedSHA256 != nil && strings.TrimSpace(*req.ExpectedSHA256) != "" {
		flagsProvided = true
		list = append(list, ctfFlagInput{ExpectedSHA256: *req.ExpectedSHA256})
	}
	if flagsProvided {
		list = ctfApplyCaseSensitive(list, req.CaseSensitive)
		flagInputs, err = ctfResolveFlagInputs(list)
		if err != nil {
			writeCTFError(w, err)
			return
		}
		if len(flagInputs) == 0 {
			// Empty/blank flag fields (the edit form echoes them) are not a
			// request to wipe the stored expected flags.
			flagsProvided = false
		}
	}
	// Keep required_flag_count consistent with the effective logic + flag set.
	effectiveLogic := existing.FlagLogic
	if req.FlagLogic != nil {
		effectiveLogic = strings.ToLower(strings.TrimSpace(*req.FlagLogic))
	}
	effectiveFlagCount := existing.ExpectedFlagCount
	if flagsProvided {
		effectiveFlagCount = len(flagInputs)
	}
	effectiveRequired := existing.RequiredFlagCount
	if flagsProvided && req.RequiredFlagCount == nil {
		effectiveRequired = 0 // re-derive (1 for any / flag count for all)
	}
	if req.RequiredFlagCount != nil {
		effectiveRequired = *req.RequiredFlagCount
	}
	normalizedRequired, rerr := ctfNormalizeRequiredFlagCount(effectiveLogic, effectiveRequired, effectiveFlagCount)
	if rerr != nil {
		writeCTFError(w, rerr)
		return
	}
	if flagsProvided || req.FlagLogic != nil || req.RequiredFlagCount != nil {
		patch.RequiredFlagCount = &normalizedRequired
	}

	var updated *db.CTFChallenge
	if ctfChallengePatchEmpty(patch) {
		if !flagsProvided {
			writeErr(w, http.StatusBadRequest, "no fields supplied")
			return
		}
		updated = existing
	} else {
		updated, err = s.m.pg.UpdateCTFChallenge(ctx, id, patch)
		if err != nil {
			writeCTFError(w, err)
			return
		}
	}
	if flagsProvided {
		if err := s.replaceCTFChallengeFlags(ctx, id, flagInputs); err != nil {
			writeCTFError(w, err)
			return
		}
		updated, err = s.m.pg.GetCTFChallenge(ctx, id)
		if err != nil {
			writeCTFError(w, err)
			return
		}
		if updated == nil {
			writeErr(w, http.StatusNotFound, "challenge not found")
			return
		}
	}
	dto, err := s.ctfChallengeDTO(ctx, updated, true)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) ctfDeleteChallenge(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	if err := s.m.pg.DeleteDraftCTFChallenge(ctx, id); err != nil {
		writeCTFError(w, err)
		return
	}
	// Files are stored under dataDir/ctf/challenges/<id>; drop them with the row.
	if dir := s.ctfChallengeDir(id); dir != "" {
		if err := removeCTFDir(dir); err != nil {
			log.Printf("[ctf] 删除 challenge %d 文件目录失败: %v", id, err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) ctfArchiveChallenge(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	c, err := s.m.pg.ArchiveCTFChallenge(ctx, id)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	dto, err := s.ctfChallengeDTO(ctx, c, true)
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) ctfOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := s.m.pg.CTFOverview(r.Context())
	if err != nil {
		writeCTFError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

// ctfChallengePatchEmpty reports whether a patch carries no field changes.
func ctfChallengePatchEmpty(p db.CTFChallengePatch) bool {
	return p.Title == nil && p.Description == nil && p.Category == nil && p.Points == nil &&
		p.Difficulty == nil && p.Type == nil && p.ConnectionInfo == nil && p.Targets == nil &&
		p.Tags == nil && p.Topics == nil && p.SourceEvent == nil && p.SourceYear == nil &&
		p.Attribution == nil && p.FlagFormat == nil && p.FlagLogic == nil &&
		p.RequiredFlagCount == nil && p.TimeoutSeconds == nil && p.WorkerCount == nil &&
		p.MaxAttempts == nil && p.State == nil && p.SourceFormat == nil && p.SourceID == nil &&
		p.Metadata == nil
}

// replaceCTFChallengeFlags swaps a challenge's expected flag set inside one
// transaction. Only hashes are written; plaintext never reaches the DB.
func (s *Server) replaceCTFChallengeFlags(ctx context.Context, challengeID int64, inputs []db.CTFChallengeFlagInput) error {
	tx, err := s.m.pg.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, `DELETE FROM ctf_challenge_flags WHERE challenge_id=$1`, challengeID); err != nil {
		return err
	}
	for _, in := range inputs {
		kind := strings.ToLower(strings.TrimSpace(in.Kind))
		if kind == "" {
			kind = db.CTFFlagKindStatic
		}
		if kind != db.CTFFlagKindStatic {
			return fmt.Errorf("%w: unsupported kind %q", db.ErrCTFFlagInvalid, kind)
		}
		hash := strings.ToLower(strings.TrimSpace(in.ExpectedSHA256))
		if !validSHA256Hex(hash) {
			return fmt.Errorf("%w: expected_sha256 必须是 64 位小写十六进制", db.ErrCTFFlagInvalid)
		}
		cs := true
		if in.CaseSensitive != nil {
			cs = *in.CaseSensitive
		}
		required := true
		if in.Required != nil {
			required = *in.Required
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO ctf_challenge_flags(challenge_id, kind, expected_sha256, case_sensitive, required)
VALUES ($1,$2,$3,$4,$5)`, challengeID, kind, hash, cs, required); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// writeCTFError maps DB-layer errors onto HTTP status codes.
func writeCTFError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	switch {
	case errors.Is(err, db.ErrCTFChallengeNotFound), errors.Is(err, db.ErrCTFFlagSubmissionNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, db.ErrCTFChallengeNotDraft), errors.Is(err, db.ErrCTFFlagConflict),
		errors.Is(err, db.ErrCTFChallengeFileConflict), errors.Is(err, db.ErrCTFFlagSubmissionNotVerifiable):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrCTFChallengeInvalid), errors.Is(err, db.ErrCTFFlagInvalid),
		errors.Is(err, db.ErrCTFChallengeFileInvalid), errors.Is(err, db.ErrCTFFlagSubmissionInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

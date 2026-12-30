package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// CTF challenge states (persisted in ctf_challenges.state).
const (
	CTFChallengeStateDraft    = "draft"
	CTFChallengeStateReady    = "ready"
	CTFChallengeStateArchived = "archived"
)

// CTF challenge types (persisted in ctf_challenges.type).
const (
	CTFChallengeTypeAttachment = "attachment"
	CTFChallengeTypeRemote     = "remote"
	CTFChallengeTypeMixed      = "mixed"
)

// CTF flag policies (persisted in ctf_challenges.flag_logic).
const (
	CTFFlagLogicAny = "any"
	CTFFlagLogicAll = "all"
)

// CTFFlagKindStatic is the only flag kind supported in v1.
const CTFFlagKindStatic = "static"

// Flag submission verdicts (persisted in ctf_flag_submissions.verdict).
const (
	CTFSubmissionVerdictAccepted   = "accepted"
	CTFSubmissionVerdictRejected   = "rejected"
	CTFSubmissionVerdictUnverified = "unverified"
)

// Default flag submission source.
const CTFSubmissionSourceWorker = "worker"

// Task terminal reasons used by the CTF stop paths.
const (
	CTFTerminalReasonFlagAccepted    = "flag_accepted"
	CTFTerminalReasonUserStop        = "user_stop"
	CTFTerminalReasonChallengeSolved = "challenge_solved"
)

// Challenge statuses derived from state + solved_at + the latest attempt. They
// are not persisted; CTFChallenge.Status carries them for list/detail views.
const (
	CTFStatusDraft    = "draft"
	CTFStatusUnsolved = "unsolved"
	CTFStatusQueued   = "queued"
	CTFStatusRunning  = "running"
	CTFStatusPaused   = "paused"
	CTFStatusSolved   = "solved"
	CTFStatusFailed   = "failed"
	CTFStatusTimeout  = "timeout"
	CTFStatusStopped  = "stopped"
	CTFStatusArchived = "archived"
)

// MaxCTFFlagValueBytes bounds one submitted flag value. Flags are short; the
// limit only stops a runaway submission from bloating the submissions table.
const MaxCTFFlagValueBytes = 4096

var (
	ErrCTFChallengeInvalid            = errors.New("invalid ctf challenge")
	ErrCTFChallengeNotFound           = errors.New("ctf challenge not found")
	ErrCTFChallengeNotDraft           = errors.New("ctf challenge is not a draft")
	ErrCTFChallengeFileInvalid        = errors.New("invalid ctf challenge file")
	ErrCTFChallengeFileConflict       = errors.New("ctf challenge file already exists")
	ErrCTFFlagInvalid                 = errors.New("invalid ctf challenge flag")
	ErrCTFFlagConflict                = errors.New("ctf challenge flag already exists")
	ErrCTFFlagSubmissionInvalid       = errors.New("invalid ctf flag submission")
	ErrCTFFlagSubmissionNotFound      = errors.New("ctf flag submission not found")
	ErrCTFFlagSubmissionNotVerifiable = errors.New("ctf flag submission is not unverified")
)

// CTFChallenge is a row in ctf_challenges (the static challenge definition)
// plus derived status fields used by the API/UI.
type CTFChallenge struct {
	ID                int64           `json:"id"`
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
	WorkerCount       int             `json:"worker_count"`
	MaxAttempts       int             `json:"max_attempts"`
	State             string          `json:"state"`
	SourceFormat      string          `json:"source_format"`
	SourceID          string          `json:"source_id"`
	Metadata          json.RawMessage `json:"metadata"`
	SolvedAt          *time.Time      `json:"solved_at,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`

	// Derived (not persisted): filled by Create/Get/List/Update/Archive.
	Status            string `json:"status,omitempty"`
	ActiveTaskID      *int64 `json:"active_task_id,omitempty"`
	AttemptsCount     int    `json:"attempts_count"`
	AcceptedFlagCount int    `json:"got_flags"`
	ExpectedFlagCount int    `json:"expected_flags"`
	FlagConfigured    bool   `json:"flag_configured"`
}

// CTFChallengePatch changes only fields whose pointer/slice is non-nil.
// JSONB fields use json.RawMessage: nil = unchanged; use []byte("[]") /
// []byte("{}") to explicitly reset them.
type CTFChallengePatch struct {
	Title             *string
	Description       *string
	Category          *string
	Points            *int
	Difficulty        *string
	Type              *string
	ConnectionInfo    *string
	Targets           json.RawMessage
	Tags              json.RawMessage
	Topics            json.RawMessage
	SourceEvent       *string
	SourceYear        *string
	Attribution       *string
	FlagFormat        *string
	FlagLogic         *string
	RequiredFlagCount *int
	TimeoutSeconds    *int
	WorkerCount       *int
	MaxAttempts       *int
	State             *string
	SourceFormat      *string
	SourceID          *string
	Metadata          json.RawMessage
}

// CTFChallengeFilter selects challenges for the board/management list. Status
// is the derived status (draft/unsolved/queued/running/paused/solved/failed/
// timeout/stopped/archived). Limit <= 0 defaults to 100 (capped at 500).
type CTFChallengeFilter struct {
	Query    string
	Category string
	State    string
	Status   string
	Solved   *bool
	Limit    int
	Offset   int
}

// CTFChallengeFile is a row in ctf_challenge_files.
type CTFChallengeFile struct {
	ID          int64     `json:"id"`
	ChallengeID int64     `json:"challenge_id"`
	Filename    string    `json:"filename"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	StoragePath string    `json:"storage_path"`
	Mime        string    `json:"mime"`
	CreatedAt   time.Time `json:"created_at"`
}

// CTFChallengeFlag is a row in ctf_challenge_flags. Only the normalized
// expected flag's SHA-256 is stored — never the expected plaintext.
type CTFChallengeFlag struct {
	ID             int64     `json:"id"`
	ChallengeID    int64     `json:"challenge_id"`
	Kind           string    `json:"kind"`
	ExpectedSHA256 string    `json:"expected_sha256"`
	CaseSensitive  bool      `json:"case_sensitive"`
	Required       bool      `json:"required"`
	CreatedAt      time.Time `json:"created_at"`
}

// CTFChallengeFlagInput is the input for AddCTFChallengeFlag. Nil
// CaseSensitive/Required take the schema defaults (both true).
type CTFChallengeFlagInput struct {
	Kind           string
	ExpectedSHA256 string
	CaseSensitive  *bool
	Required       *bool
}

// CTFFlagSubmission is a row in ctf_flag_submissions. Value is populated only
// for accepted submissions; rejected/unverified rows only carry value_sha256.
type CTFFlagSubmission struct {
	ID          int64     `json:"id"`
	ChallengeID int64     `json:"challenge_id"`
	TaskID      string    `json:"task_id,omitempty"`
	ValueSHA256 string    `json:"value_sha256"`
	Value       string    `json:"value,omitempty"`
	Verdict     string    `json:"verdict"`
	Source      string    `json:"source"`
	CreatedAt   time.Time `json:"created_at"`
}

// CTFCategoryStat is one challenge-category aggregate for CTFOverview.
type CTFCategoryStat struct {
	Category string `json:"category"`
	Total    int    `json:"total"`
	Solved   int    `json:"solved"`
}

// CTFOverview is the challenge dashboard aggregate.
type CTFOverview struct {
	Total               int               `json:"total"`
	Draft               int               `json:"draft"`
	Ready               int               `json:"ready"`
	Archived            int               `json:"archived"`
	Solved              int               `json:"solved"`
	Unsolved            int               `json:"unsolved"`
	ActiveAttempts      int               `json:"active_attempts"`
	Submissions         int               `json:"submissions"`
	AcceptedSubmissions int               `json:"accepted_submissions"`
	Categories          []CTFCategoryStat `json:"categories"`
	RecentSolved        []*CTFChallenge   `json:"recent_solved"`
}

type ctfAttemptInfo struct {
	id             int64
	status         string
	paused         bool
	queued         bool
	terminalReason string
}

const ctfChallengeCols = `id, title, description, category, points, difficulty, type,
    connection_info, COALESCE(targets,'[]'::jsonb)::text, COALESCE(tags,'[]'::jsonb)::text,
    COALESCE(topics,'[]'::jsonb)::text, source_event, source_year, attribution, flag_format,
    flag_logic, required_flag_count, timeout_seconds, worker_count, max_attempts, state,
    source_format, source_id, COALESCE(metadata,'{}'::jsonb)::text, solved_at, created_at, updated_at`

const ctfChallengeFileCols = `id, challenge_id, filename, size, sha256, storage_path, mime, created_at`

const ctfChallengeFlagCols = `id, challenge_id, kind, expected_sha256, case_sensitive, required, created_at`

const ctfFlagSubmissionCols = `id, challenge_id, COALESCE(task_id,''), value_sha256, COALESCE(value,''), verdict, COALESCE(source,''), created_at`

func scanCTFChallenge(sc interface{ Scan(...any) error }) (*CTFChallenge, error) {
	var c CTFChallenge
	var targetsRaw, tagsRaw, topicsRaw, metadataRaw string
	if err := sc.Scan(
		&c.ID, &c.Title, &c.Description, &c.Category, &c.Points, &c.Difficulty, &c.Type,
		&c.ConnectionInfo, &targetsRaw, &tagsRaw, &topicsRaw, &c.SourceEvent, &c.SourceYear,
		&c.Attribution, &c.FlagFormat, &c.FlagLogic, &c.RequiredFlagCount, &c.TimeoutSeconds,
		&c.WorkerCount, &c.MaxAttempts, &c.State, &c.SourceFormat, &c.SourceID, &metadataRaw,
		&c.SolvedAt, &c.CreatedAt, &c.UpdatedAt,
	); err != nil {
		return nil, err
	}
	c.Targets = json.RawMessage(targetsRaw)
	c.Tags = json.RawMessage(tagsRaw)
	c.Topics = json.RawMessage(topicsRaw)
	c.Metadata = json.RawMessage(metadataRaw)
	return &c, nil
}

func scanCTFChallengeFile(sc interface{ Scan(...any) error }) (*CTFChallengeFile, error) {
	var f CTFChallengeFile
	if err := sc.Scan(&f.ID, &f.ChallengeID, &f.Filename, &f.Size, &f.SHA256, &f.StoragePath, &f.Mime, &f.CreatedAt); err != nil {
		return nil, err
	}
	return &f, nil
}

func scanCTFChallengeFlag(sc interface{ Scan(...any) error }) (*CTFChallengeFlag, error) {
	var f CTFChallengeFlag
	if err := sc.Scan(&f.ID, &f.ChallengeID, &f.Kind, &f.ExpectedSHA256, &f.CaseSensitive, &f.Required, &f.CreatedAt); err != nil {
		return nil, err
	}
	return &f, nil
}

func scanCTFFlagSubmission(sc interface{ Scan(...any) error }) (*CTFFlagSubmission, error) {
	var s CTFFlagSubmission
	if err := sc.Scan(&s.ID, &s.ChallengeID, &s.TaskID, &s.ValueSHA256, &s.Value, &s.Verdict, &s.Source, &s.CreatedAt); err != nil {
		return nil, err
	}
	return &s, nil
}

func ctfUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func ctfForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// NormalizeCTFFlagValue applies the server-side flag normalization: trim
// surrounding whitespace; lowercase when the flag is case-insensitive.
func NormalizeCTFFlagValue(value string, caseSensitive bool) string {
	v := strings.TrimSpace(value)
	if !caseSensitive {
		v = strings.ToLower(v)
	}
	return v
}

// HashCTFFlagValue returns the lowercase hex SHA-256 of the normalized flag.
// This is the only representation persisted for expected flags.
func HashCTFFlagValue(value string, caseSensitive bool) string {
	sum := sha256.Sum256([]byte(NormalizeCTFFlagValue(value, caseSensitive)))
	return hex.EncodeToString(sum[:])
}

func isSHA256Hex(v string) bool {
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

func validCTFChallengeType(v string) bool {
	switch v {
	case CTFChallengeTypeAttachment, CTFChallengeTypeRemote, CTFChallengeTypeMixed:
		return true
	default:
		return false
	}
}

func validCTFChallengeState(v string) bool {
	switch v {
	case CTFChallengeStateDraft, CTFChallengeStateReady, CTFChallengeStateArchived:
		return true
	default:
		return false
	}
}

func ctfJSONText(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", fmt.Errorf("%w: empty JSON value", ErrCTFChallengeInvalid)
	}
	if !json.Valid(trimmed) {
		return "", fmt.Errorf("%w: invalid JSON value", ErrCTFChallengeInvalid)
	}
	return string(trimmed), nil
}

func ctfJSONOrDefault(raw json.RawMessage, def string) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return def, nil
	}
	return ctfJSONText(raw)
}

func normalizeCTFChallengeInput(in CTFChallenge) (CTFChallenge, error) {
	out := in
	out.Title = strings.TrimSpace(out.Title)
	if out.Title == "" {
		return out, fmt.Errorf("%w: title is required", ErrCTFChallengeInvalid)
	}
	out.Category = strings.ToLower(strings.TrimSpace(out.Category))
	if out.Category == "" {
		out.Category = "misc"
	}
	out.Difficulty = strings.TrimSpace(out.Difficulty)
	out.Type = strings.ToLower(strings.TrimSpace(out.Type))
	if out.Type == "" {
		out.Type = CTFChallengeTypeAttachment
	}
	if !validCTFChallengeType(out.Type) {
		return out, fmt.Errorf("%w: unsupported type %q", ErrCTFChallengeInvalid, out.Type)
	}
	out.ConnectionInfo = strings.TrimSpace(out.ConnectionInfo)
	out.SourceEvent = strings.TrimSpace(out.SourceEvent)
	out.SourceYear = strings.TrimSpace(out.SourceYear)
	out.Attribution = strings.TrimSpace(out.Attribution)
	out.FlagFormat = strings.TrimSpace(out.FlagFormat)
	out.FlagLogic = strings.ToLower(strings.TrimSpace(out.FlagLogic))
	if out.FlagLogic == "" {
		out.FlagLogic = CTFFlagLogicAny
	}
	if out.FlagLogic != CTFFlagLogicAny && out.FlagLogic != CTFFlagLogicAll {
		return out, fmt.Errorf("%w: unsupported flag_logic %q", ErrCTFChallengeInvalid, out.FlagLogic)
	}
	if out.Points < 0 {
		return out, fmt.Errorf("%w: points must be >= 0", ErrCTFChallengeInvalid)
	}
	if out.RequiredFlagCount <= 0 {
		out.RequiredFlagCount = 1
	}
	if out.TimeoutSeconds < 0 {
		return out, fmt.Errorf("%w: timeout_seconds must be >= 0", ErrCTFChallengeInvalid)
	}
	if out.WorkerCount < 0 {
		return out, fmt.Errorf("%w: worker_count must be >= 0", ErrCTFChallengeInvalid)
	}
	if out.MaxAttempts < 0 {
		return out, fmt.Errorf("%w: max_attempts must be >= 0", ErrCTFChallengeInvalid)
	}
	out.State = strings.ToLower(strings.TrimSpace(out.State))
	if out.State == "" {
		out.State = CTFChallengeStateDraft
	}
	if !validCTFChallengeState(out.State) {
		return out, fmt.Errorf("%w: unsupported state %q", ErrCTFChallengeInvalid, out.State)
	}
	out.SourceFormat = strings.ToLower(strings.TrimSpace(out.SourceFormat))
	if out.SourceFormat == "" {
		out.SourceFormat = "manual"
	}
	out.SourceID = strings.TrimSpace(out.SourceID)

	targets, err := ctfJSONOrDefault(out.Targets, "[]")
	if err != nil {
		return out, fmt.Errorf("%w: targets: %v", ErrCTFChallengeInvalid, err)
	}
	tags, err := ctfJSONOrDefault(out.Tags, "[]")
	if err != nil {
		return out, fmt.Errorf("%w: tags: %v", ErrCTFChallengeInvalid, err)
	}
	topics, err := ctfJSONOrDefault(out.Topics, "[]")
	if err != nil {
		return out, fmt.Errorf("%w: topics: %v", ErrCTFChallengeInvalid, err)
	}
	metadata, err := ctfJSONOrDefault(out.Metadata, "{}")
	if err != nil {
		return out, fmt.Errorf("%w: metadata: %v", ErrCTFChallengeInvalid, err)
	}
	out.Targets = json.RawMessage(targets)
	out.Tags = json.RawMessage(tags)
	out.Topics = json.RawMessage(topics)
	out.Metadata = json.RawMessage(metadata)
	return out, nil
}

func normalizeCTFChallengePatch(patch CTFChallengePatch) (CTFChallengePatch, error) {
	if patch.Title != nil {
		v := strings.TrimSpace(*patch.Title)
		if v == "" {
			return patch, fmt.Errorf("%w: title is required", ErrCTFChallengeInvalid)
		}
		patch.Title = &v
	}
	if patch.Category != nil {
		v := strings.ToLower(strings.TrimSpace(*patch.Category))
		if v == "" {
			v = "misc"
		}
		patch.Category = &v
	}
	if patch.Difficulty != nil {
		v := strings.TrimSpace(*patch.Difficulty)
		patch.Difficulty = &v
	}
	if patch.Type != nil {
		v := strings.ToLower(strings.TrimSpace(*patch.Type))
		if !validCTFChallengeType(v) {
			return patch, fmt.Errorf("%w: unsupported type %q", ErrCTFChallengeInvalid, v)
		}
		patch.Type = &v
	}
	if patch.ConnectionInfo != nil {
		v := strings.TrimSpace(*patch.ConnectionInfo)
		patch.ConnectionInfo = &v
	}
	if patch.SourceEvent != nil {
		v := strings.TrimSpace(*patch.SourceEvent)
		patch.SourceEvent = &v
	}
	if patch.SourceYear != nil {
		v := strings.TrimSpace(*patch.SourceYear)
		patch.SourceYear = &v
	}
	if patch.Attribution != nil {
		v := strings.TrimSpace(*patch.Attribution)
		patch.Attribution = &v
	}
	if patch.FlagFormat != nil {
		v := strings.TrimSpace(*patch.FlagFormat)
		patch.FlagFormat = &v
	}
	if patch.FlagLogic != nil {
		v := strings.ToLower(strings.TrimSpace(*patch.FlagLogic))
		if v != CTFFlagLogicAny && v != CTFFlagLogicAll {
			return patch, fmt.Errorf("%w: unsupported flag_logic %q", ErrCTFChallengeInvalid, v)
		}
		patch.FlagLogic = &v
	}
	if patch.Points != nil && *patch.Points < 0 {
		return patch, fmt.Errorf("%w: points must be >= 0", ErrCTFChallengeInvalid)
	}
	if patch.RequiredFlagCount != nil {
		v := *patch.RequiredFlagCount
		if v <= 0 {
			v = 1
		}
		patch.RequiredFlagCount = &v
	}
	if patch.TimeoutSeconds != nil && *patch.TimeoutSeconds < 0 {
		return patch, fmt.Errorf("%w: timeout_seconds must be >= 0", ErrCTFChallengeInvalid)
	}
	if patch.WorkerCount != nil && *patch.WorkerCount < 0 {
		return patch, fmt.Errorf("%w: worker_count must be >= 0", ErrCTFChallengeInvalid)
	}
	if patch.MaxAttempts != nil && *patch.MaxAttempts < 0 {
		return patch, fmt.Errorf("%w: max_attempts must be >= 0", ErrCTFChallengeInvalid)
	}
	if patch.State != nil {
		v := strings.ToLower(strings.TrimSpace(*patch.State))
		if !validCTFChallengeState(v) {
			return patch, fmt.Errorf("%w: unsupported state %q", ErrCTFChallengeInvalid, v)
		}
		patch.State = &v
	}
	if patch.SourceFormat != nil {
		v := strings.ToLower(strings.TrimSpace(*patch.SourceFormat))
		if v == "" {
			v = "manual"
		}
		patch.SourceFormat = &v
	}
	if patch.SourceID != nil {
		v := strings.TrimSpace(*patch.SourceID)
		patch.SourceID = &v
	}
	for _, field := range []struct {
		name string
		raw  *json.RawMessage
	}{
		{"targets", &patch.Targets},
		{"tags", &patch.Tags},
		{"topics", &patch.Topics},
		{"metadata", &patch.Metadata},
	} {
		if *field.raw == nil {
			continue
		}
		s, err := ctfJSONText(*field.raw)
		if err != nil {
			return patch, fmt.Errorf("%w: %s: %v", ErrCTFChallengeInvalid, field.name, err)
		}
		*field.raw = json.RawMessage(s)
	}
	return patch, nil
}

// CreateCTFChallenge inserts a new challenge definition. Empty
// state/type/category/flag_logic/source_format take their documented defaults.
func (d *DB) CreateCTFChallenge(ctx context.Context, in CTFChallenge) (*CTFChallenge, error) {
	c, err := normalizeCTFChallengeInput(in)
	if err != nil {
		return nil, err
	}
	created, err := scanCTFChallenge(d.QueryRowContext(ctx, `
INSERT INTO ctf_challenges(
    title, description, category, points, difficulty, type, connection_info,
    targets, tags, topics, source_event, source_year, attribution, flag_format,
    flag_logic, required_flag_count, timeout_seconds, worker_count, max_attempts,
    state, source_format, source_id, metadata)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9::jsonb,$10::jsonb,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23::jsonb)
RETURNING `+ctfChallengeCols,
		c.Title, c.Description, c.Category, c.Points, c.Difficulty, c.Type, c.ConnectionInfo,
		string(c.Targets), string(c.Tags), string(c.Topics), c.SourceEvent, c.SourceYear, c.Attribution,
		c.FlagFormat, c.FlagLogic, c.RequiredFlagCount, c.TimeoutSeconds, c.WorkerCount, c.MaxAttempts,
		c.State, c.SourceFormat, c.SourceID, string(c.Metadata)))
	if err != nil {
		return nil, err
	}
	if err := d.enrichCTFChallenges(ctx, []*CTFChallenge{created}); err != nil {
		return nil, err
	}
	return created, nil
}

// GetCTFChallenge returns one challenge with derived status fields, or nil when
// it does not exist.
func (d *DB) GetCTFChallenge(ctx context.Context, id int64) (*CTFChallenge, error) {
	c, err := scanCTFChallenge(d.QueryRowContext(ctx, `SELECT `+ctfChallengeCols+` FROM ctf_challenges WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := d.enrichCTFChallenges(ctx, []*CTFChallenge{c}); err != nil {
		return nil, err
	}
	return c, nil
}

func ctfLikePattern(q string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(q) + "%"
}

func ctfStatusFilterCondition(status string) (string, error) {
	const activeExists = `EXISTS (SELECT 1 FROM tasks t WHERE t.challenge_id=ctf_challenges.id AND t.deleted_at IS NULL AND t.status NOT IN ('done','failed','timeout'))`
	const activePaused = `EXISTS (SELECT 1 FROM tasks t WHERE t.challenge_id=ctf_challenges.id AND t.deleted_at IS NULL AND t.status NOT IN ('done','failed','timeout') AND t.paused)`
	const activeQueued = `EXISTS (SELECT 1 FROM tasks t WHERE t.challenge_id=ctf_challenges.id AND t.deleted_at IS NULL AND t.status NOT IN ('done','failed','timeout') AND NOT t.paused AND (t.queued OR t.status='created'))`
	const activeRunning = `EXISTS (SELECT 1 FROM tasks t WHERE t.challenge_id=ctf_challenges.id AND t.deleted_at IS NULL AND t.status NOT IN ('done','failed','timeout') AND NOT t.paused AND t.status='running')`
	const latestStatus = `(SELECT t.status FROM tasks t WHERE t.challenge_id=ctf_challenges.id AND t.deleted_at IS NULL ORDER BY t.created_at DESC, t.id DESC LIMIT 1)`
	const latestReason = `(SELECT t.terminal_reason FROM tasks t WHERE t.challenge_id=ctf_challenges.id AND t.deleted_at IS NULL ORDER BY t.created_at DESC, t.id DESC LIMIT 1)`

	switch status {
	case CTFStatusDraft:
		return `state = 'draft'`, nil
	case CTFStatusArchived:
		return `state = 'archived'`, nil
	case CTFStatusSolved:
		return `state = 'ready' AND solved_at IS NOT NULL`, nil
	case CTFStatusUnsolved:
		return `state = 'ready' AND solved_at IS NULL AND NOT ` + activeExists, nil
	case CTFStatusQueued:
		return `state = 'ready' AND solved_at IS NULL AND ` + activeQueued, nil
	case CTFStatusRunning:
		return `state = 'ready' AND solved_at IS NULL AND ` + activeRunning, nil
	case CTFStatusPaused:
		return `state = 'ready' AND solved_at IS NULL AND ` + activePaused, nil
	case CTFStatusFailed:
		return `state = 'ready' AND solved_at IS NULL AND NOT ` + activeExists + ` AND ` + latestStatus + ` = 'failed' AND COALESCE(` + latestReason + `, '') NOT IN ('user_stop','challenge_solved')`, nil
	case CTFStatusTimeout:
		return `state = 'ready' AND solved_at IS NULL AND NOT ` + activeExists + ` AND ` + latestStatus + ` = 'timeout'`, nil
	case CTFStatusStopped:
		return `state = 'ready' AND solved_at IS NULL AND NOT ` + activeExists + ` AND ` + latestStatus + ` = 'failed' AND COALESCE(` + latestReason + `, '') IN ('user_stop','challenge_solved')`, nil
	default:
		return "", fmt.Errorf("%w: unknown status %q", ErrCTFChallengeInvalid, status)
	}
}

// ListCTFChallenges returns one page of challenges plus the total matching
// count. Empty filter returns all states, newest-updated first.
func (d *DB) ListCTFChallenges(ctx context.Context, filter CTFChallengeFilter) ([]*CTFChallenge, int, error) {
	args := []any{}
	where := []string{}
	addArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		ph := addArg(ctfLikePattern(q))
		where = append(where, fmt.Sprintf(`(title ILIKE %s ESCAPE '\' OR description ILIKE %s ESCAPE '\' OR category ILIKE %s ESCAPE '\' OR tags::text ILIKE %s ESCAPE '\' OR topics::text ILIKE %s ESCAPE '\' OR source_event ILIKE %s ESCAPE '\' OR source_id ILIKE %s ESCAPE '\' OR attribution ILIKE %s ESCAPE '\')`, ph, ph, ph, ph, ph, ph, ph, ph))
	}
	if category := strings.TrimSpace(filter.Category); category != "" {
		where = append(where, fmt.Sprintf(`lower(category) = %s`, addArg(strings.ToLower(category))))
	}
	if state := strings.ToLower(strings.TrimSpace(filter.State)); state != "" && state != "all" {
		where = append(where, fmt.Sprintf(`state = %s`, addArg(state)))
	}
	if status := strings.ToLower(strings.TrimSpace(filter.Status)); status != "" && status != "all" {
		cond, err := ctfStatusFilterCondition(status)
		if err != nil {
			return nil, 0, err
		}
		where = append(where, cond)
	}
	if filter.Solved != nil {
		if *filter.Solved {
			where = append(where, `solved_at IS NOT NULL`)
		} else {
			where = append(where, `solved_at IS NULL`)
		}
	}
	whereSQL := "TRUE"
	if len(where) > 0 {
		whereSQL = strings.Join(where, " AND ")
	}

	var total int
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM ctf_challenges WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	query := fmt.Sprintf(`SELECT %s FROM ctf_challenges WHERE %s ORDER BY updated_at DESC, id DESC LIMIT $%d OFFSET $%d`,
		ctfChallengeCols, whereSQL, len(args)-1, len(args))
	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*CTFChallenge{}
	for rows.Next() {
		c, err := scanCTFChallenge(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := d.enrichCTFChallenges(ctx, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func deriveCTFChallengeStatus(c *CTFChallenge, latest *ctfAttemptInfo) string {
	switch c.State {
	case CTFChallengeStateDraft:
		return CTFStatusDraft
	case CTFChallengeStateArchived:
		return CTFStatusArchived
	}
	if c.SolvedAt != nil {
		return CTFStatusSolved
	}
	if c.ActiveTaskID != nil && latest != nil {
		switch {
		case latest.paused:
			return CTFStatusPaused
		case latest.queued || latest.status == "created":
			return CTFStatusQueued
		case latest.status == "running":
			return CTFStatusRunning
		default:
			return CTFStatusQueued
		}
	}
	if latest != nil {
		switch latest.status {
		case "failed":
			if latest.terminalReason == CTFTerminalReasonUserStop || latest.terminalReason == CTFTerminalReasonChallengeSolved {
				return CTFStatusStopped
			}
			return CTFStatusFailed
		case "timeout":
			return CTFStatusTimeout
		case "done":
			return CTFStatusFailed
		}
	}
	return CTFStatusUnsolved
}

// enrichCTFChallenges fills the derived fields (status, active task, attempt
// count, flag counters) in as few queries as possible.
func (d *DB) enrichCTFChallenges(ctx context.Context, list []*CTFChallenge) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(list))
	for _, c := range list {
		if c == nil {
			continue
		}
		ids = append(ids, c.ID)
		c.Status = ""
		c.ActiveTaskID = nil
		c.AttemptsCount = 0
		c.AcceptedFlagCount = 0
		c.ExpectedFlagCount = 0
		c.FlagConfigured = false
	}
	if len(ids) == 0 {
		return nil
	}

	rows, err := d.QueryContext(ctx, `SELECT challenge_id, count(*) FILTER (WHERE verdict='accepted')
FROM ctf_flag_submissions WHERE challenge_id = ANY($1::bigint[]) GROUP BY challenge_id`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return err
		}
		for _, c := range list {
			if c != nil && c.ID == id {
				c.AcceptedFlagCount = n
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = d.QueryContext(ctx, `SELECT challenge_id, count(*) FROM ctf_challenge_flags
WHERE challenge_id = ANY($1::bigint[]) GROUP BY challenge_id`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return err
		}
		for _, c := range list {
			if c != nil && c.ID == id {
				c.ExpectedFlagCount = n
				c.FlagConfigured = n > 0
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = d.QueryContext(ctx, `SELECT challenge_id, count(*) FROM tasks
WHERE challenge_id = ANY($1::bigint[]) AND deleted_at IS NULL GROUP BY challenge_id`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return err
		}
		for _, c := range list {
			if c != nil && c.ID == id {
				c.AttemptsCount = n
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	latest := make(map[int64]ctfAttemptInfo, len(ids))
	rows, err = d.QueryContext(ctx, `SELECT DISTINCT ON (challenge_id)
    challenge_id, id, status, paused, queued, COALESCE(terminal_reason,'')
FROM tasks
WHERE challenge_id = ANY($1::bigint[]) AND deleted_at IS NULL
ORDER BY challenge_id, created_at DESC, id DESC`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var challengeID int64
		var info ctfAttemptInfo
		if err := rows.Scan(&challengeID, &info.id, &info.status, &info.paused, &info.queued, &info.terminalReason); err != nil {
			rows.Close()
			return err
		}
		latest[challengeID] = info
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, c := range list {
		if c == nil {
			continue
		}
		info, ok := latest[c.ID]
		if ok {
			if !IsTerminal(info.status) {
				taskID := info.id
				c.ActiveTaskID = &taskID
			}
			infoCopy := info
			c.Status = deriveCTFChallengeStatus(c, &infoCopy)
		} else {
			c.Status = deriveCTFChallengeStatus(c, nil)
		}
	}
	return nil
}

// UpdateCTFChallenge applies a partial update and returns the refreshed row.
func (d *DB) UpdateCTFChallenge(ctx context.Context, id int64, patch CTFChallengePatch) (*CTFChallenge, error) {
	patch, err := normalizeCTFChallengePatch(patch)
	if err != nil {
		return nil, err
	}
	args := []any{id}
	sets := []string{}
	set := func(expr string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf(expr, len(args)))
	}
	if patch.Title != nil {
		set("title=$%d", *patch.Title)
	}
	if patch.Description != nil {
		set("description=$%d", *patch.Description)
	}
	if patch.Category != nil {
		set("category=$%d", *patch.Category)
	}
	if patch.Points != nil {
		set("points=$%d", *patch.Points)
	}
	if patch.Difficulty != nil {
		set("difficulty=$%d", *patch.Difficulty)
	}
	if patch.Type != nil {
		set("type=$%d", *patch.Type)
	}
	if patch.ConnectionInfo != nil {
		set("connection_info=$%d", *patch.ConnectionInfo)
	}
	if patch.Targets != nil {
		set("targets=$%d::jsonb", string(patch.Targets))
	}
	if patch.Tags != nil {
		set("tags=$%d::jsonb", string(patch.Tags))
	}
	if patch.Topics != nil {
		set("topics=$%d::jsonb", string(patch.Topics))
	}
	if patch.SourceEvent != nil {
		set("source_event=$%d", *patch.SourceEvent)
	}
	if patch.SourceYear != nil {
		set("source_year=$%d", *patch.SourceYear)
	}
	if patch.Attribution != nil {
		set("attribution=$%d", *patch.Attribution)
	}
	if patch.FlagFormat != nil {
		set("flag_format=$%d", *patch.FlagFormat)
	}
	if patch.FlagLogic != nil {
		set("flag_logic=$%d", *patch.FlagLogic)
	}
	if patch.RequiredFlagCount != nil {
		set("required_flag_count=$%d", *patch.RequiredFlagCount)
	}
	if patch.TimeoutSeconds != nil {
		set("timeout_seconds=$%d", *patch.TimeoutSeconds)
	}
	if patch.WorkerCount != nil {
		set("worker_count=$%d", *patch.WorkerCount)
	}
	if patch.MaxAttempts != nil {
		set("max_attempts=$%d", *patch.MaxAttempts)
	}
	if patch.State != nil {
		set("state=$%d", *patch.State)
	}
	if patch.SourceFormat != nil {
		set("source_format=$%d", *patch.SourceFormat)
	}
	if patch.SourceID != nil {
		set("source_id=$%d", *patch.SourceID)
	}
	if patch.Metadata != nil {
		set("metadata=$%d::jsonb", string(patch.Metadata))
	}
	if len(sets) == 0 {
		return nil, fmt.Errorf("%w: no fields supplied", ErrCTFChallengeInvalid)
	}
	query := fmt.Sprintf(`UPDATE ctf_challenges SET %s WHERE id=$1 RETURNING %s`, strings.Join(sets, ", "), ctfChallengeCols)
	updated, err := scanCTFChallenge(d.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCTFChallengeNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := d.enrichCTFChallenges(ctx, []*CTFChallenge{updated}); err != nil {
		return nil, err
	}
	return updated, nil
}

// ArchiveCTFChallenge moves a challenge to state=archived (idempotent).
func (d *DB) ArchiveCTFChallenge(ctx context.Context, id int64) (*CTFChallenge, error) {
	updated, err := scanCTFChallenge(d.QueryRowContext(ctx, `UPDATE ctf_challenges SET state='archived' WHERE id=$1 RETURNING `+ctfChallengeCols, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCTFChallengeNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := d.enrichCTFChallenges(ctx, []*CTFChallenge{updated}); err != nil {
		return nil, err
	}
	return updated, nil
}

// DeleteDraftCTFChallenge hard-deletes a challenge only when it is still a
// draft; anything else must be archived instead.
func (d *DB) DeleteDraftCTFChallenge(ctx context.Context, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM ctf_challenges WHERE id=$1 AND state='draft'`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		return nil
	}
	var state string
	err = d.QueryRowContext(ctx, `SELECT state FROM ctf_challenges WHERE id=$1`, id).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCTFChallengeNotFound
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: state=%s", ErrCTFChallengeNotDraft, state)
}

// AddCTFChallengeFile records one attachment's metadata row.
func (d *DB) AddCTFChallengeFile(ctx context.Context, file *CTFChallengeFile) (*CTFChallengeFile, error) {
	if file == nil {
		return nil, fmt.Errorf("%w: file is required", ErrCTFChallengeFileInvalid)
	}
	if file.ChallengeID <= 0 {
		return nil, fmt.Errorf("%w: challenge id must be positive", ErrCTFChallengeFileInvalid)
	}
	filename := strings.TrimSpace(file.Filename)
	if filename == "" {
		return nil, fmt.Errorf("%w: filename is required", ErrCTFChallengeFileInvalid)
	}
	if filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\") || strings.ContainsRune(filename, 0) {
		return nil, fmt.Errorf("%w: invalid filename %q", ErrCTFChallengeFileInvalid, filename)
	}
	if file.Size < 0 {
		return nil, fmt.Errorf("%w: size must be >= 0", ErrCTFChallengeFileInvalid)
	}
	sha := strings.ToLower(strings.TrimSpace(file.SHA256))
	storagePath := strings.TrimSpace(file.StoragePath)
	mime := strings.TrimSpace(file.Mime)
	created, err := scanCTFChallengeFile(d.QueryRowContext(ctx, `
INSERT INTO ctf_challenge_files(challenge_id, filename, size, sha256, storage_path, mime)
VALUES ($1,$2,$3,$4,$5,$6)
RETURNING `+ctfChallengeFileCols,
		file.ChallengeID, filename, file.Size, sha, storagePath, mime))
	if ctfUniqueViolation(err) {
		return nil, ErrCTFChallengeFileConflict
	}
	if ctfForeignKeyViolation(err) {
		return nil, ErrCTFChallengeNotFound
	}
	if err != nil {
		return nil, err
	}
	return created, nil
}

// ListCTFChallengeFiles returns a challenge's attachment metadata ordered by id.
func (d *DB) ListCTFChallengeFiles(ctx context.Context, challengeID int64) ([]*CTFChallengeFile, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+ctfChallengeFileCols+` FROM ctf_challenge_files WHERE challenge_id=$1 ORDER BY id`, challengeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*CTFChallengeFile{}
	for rows.Next() {
		f, err := scanCTFChallengeFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// AddCTFChallengeFlag inserts an expected flag hash. Nil CaseSensitive/Required
// take the documented defaults (true).
func (d *DB) AddCTFChallengeFlag(ctx context.Context, challengeID int64, in CTFChallengeFlagInput) (*CTFChallengeFlag, error) {
	if challengeID <= 0 {
		return nil, fmt.Errorf("%w: challenge id must be positive", ErrCTFFlagInvalid)
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = CTFFlagKindStatic
	}
	if kind != CTFFlagKindStatic {
		return nil, fmt.Errorf("%w: unsupported kind %q", ErrCTFFlagInvalid, kind)
	}
	hash := strings.ToLower(strings.TrimSpace(in.ExpectedSHA256))
	if !isSHA256Hex(hash) {
		return nil, fmt.Errorf("%w: expected_sha256 must be a 64-char lowercase hex sha256", ErrCTFFlagInvalid)
	}
	caseSensitive := true
	if in.CaseSensitive != nil {
		caseSensitive = *in.CaseSensitive
	}
	required := true
	if in.Required != nil {
		required = *in.Required
	}
	flag, err := scanCTFChallengeFlag(d.QueryRowContext(ctx, `
INSERT INTO ctf_challenge_flags(challenge_id, kind, expected_sha256, case_sensitive, required)
VALUES ($1,$2,$3,$4,$5)
RETURNING `+ctfChallengeFlagCols, challengeID, kind, hash, caseSensitive, required))
	if ctfUniqueViolation(err) {
		return nil, ErrCTFFlagConflict
	}
	if ctfForeignKeyViolation(err) {
		return nil, ErrCTFChallengeNotFound
	}
	if err != nil {
		return nil, err
	}
	return flag, nil
}

// ListCTFChallengeFlags returns the expected flag hashes for one challenge.
func (d *DB) ListCTFChallengeFlags(ctx context.Context, challengeID int64) ([]*CTFChallengeFlag, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+ctfChallengeFlagCols+` FROM ctf_challenge_flags WHERE challenge_id=$1 ORDER BY id`, challengeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*CTFChallengeFlag{}
	for rows.Next() {
		f, err := scanCTFChallengeFlag(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SubmitCTFFlag normalizes the submitted value, hashes it, matches it against
// the challenge's expected flag hashes, and records the submission in one
// transaction. It returns the stored submission, the verdict, whether the
// accepted count has reached required_flag_count, and whether this call was the
// first to stamp solved_at.
//
// Dedup: UNIQUE(challenge_id, value_sha256). A duplicate accepted row stays
// accepted; other duplicates refresh the verdict/value in place.
func (d *DB) SubmitCTFFlag(ctx context.Context, challengeID int64, taskID, value, source string) (*CTFFlagSubmission, string, bool, bool, error) {
	if challengeID <= 0 {
		return nil, "", false, false, fmt.Errorf("%w: challenge id must be positive", ErrCTFFlagSubmissionInvalid)
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, "", false, false, fmt.Errorf("%w: flag value is required", ErrCTFFlagSubmissionInvalid)
	}
	if len(trimmed) > MaxCTFFlagValueBytes {
		return nil, "", false, false, fmt.Errorf("%w: flag value exceeds %d bytes", ErrCTFFlagSubmissionInvalid, MaxCTFFlagValueBytes)
	}
	taskID = strings.TrimSpace(taskID)
	source = strings.TrimSpace(source)
	if source == "" {
		source = CTFSubmissionSourceWorker
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", false, false, err
	}
	defer tx.Rollback() //nolint:errcheck

	var required int
	var solvedAt sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT required_flag_count, solved_at FROM ctf_challenges WHERE id=$1 FOR UPDATE`, challengeID).Scan(&required, &solvedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", false, false, ErrCTFChallengeNotFound
		}
		return nil, "", false, false, err
	}
	if required < 1 {
		required = 1
	}

	type expectedFlag struct {
		hash          string
		caseSensitive bool
	}
	flagRows, err := tx.QueryContext(ctx, `SELECT expected_sha256, case_sensitive FROM ctf_challenge_flags WHERE challenge_id=$1`, challengeID)
	if err != nil {
		return nil, "", false, false, err
	}
	expected := []expectedFlag{}
	for flagRows.Next() {
		var f expectedFlag
		if err := flagRows.Scan(&f.hash, &f.caseSensitive); err != nil {
			flagRows.Close()
			return nil, "", false, false, err
		}
		expected = append(expected, f)
	}
	flagRows.Close()
	if err := flagRows.Err(); err != nil {
		return nil, "", false, false, err
	}

	rawHash := HashCTFFlagValue(trimmed, true)
	lowerHash := HashCTFFlagValue(trimmed, false)
	verdict := CTFSubmissionVerdictRejected
	valueSHA := rawHash
	if len(expected) == 0 {
		verdict = CTFSubmissionVerdictUnverified
	} else {
		for _, f := range expected {
			candidate := rawHash
			if !f.caseSensitive {
				candidate = lowerHash
			}
			if candidate == f.hash {
				verdict = CTFSubmissionVerdictAccepted
				valueSHA = f.hash
				break
			}
		}
	}
	storedValue := ""
	// accepted keeps the value for display; unverified also keeps it so the
	// operator confirmation (verify) can show the accepted flag. rejected rows
	// only keep value_sha256.
	if verdict == CTFSubmissionVerdictAccepted || verdict == CTFSubmissionVerdictUnverified {
		storedValue = trimmed
	}

	sub, err := scanCTFFlagSubmission(tx.QueryRowContext(ctx, `
INSERT INTO ctf_flag_submissions(challenge_id, task_id, value_sha256, value, verdict, source)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (challenge_id, value_sha256) DO UPDATE SET
    verdict = CASE WHEN ctf_flag_submissions.verdict = 'accepted' THEN 'accepted' ELSE EXCLUDED.verdict END,
    value = CASE WHEN ctf_flag_submissions.verdict = 'accepted' THEN ctf_flag_submissions.value ELSE EXCLUDED.value END
RETURNING `+ctfFlagSubmissionCols,
		challengeID, taskID, valueSHA, storedValue, verdict, source))
	if err != nil {
		return nil, "", false, false, err
	}

	var accepted int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM ctf_flag_submissions WHERE challenge_id=$1 AND verdict='accepted'`, challengeID).Scan(&accepted); err != nil {
		return nil, "", false, false, err
	}
	requiredReached := accepted >= required
	challengeSolved := false
	if sub.Verdict == CTFSubmissionVerdictAccepted && requiredReached && !solvedAt.Valid {
		res, err := tx.ExecContext(ctx, `UPDATE ctf_challenges SET solved_at=now() WHERE id=$1 AND solved_at IS NULL`, challengeID)
		if err != nil {
			return nil, "", false, false, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			challengeSolved = true
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, "", false, false, err
	}
	return sub, sub.Verdict, requiredReached, challengeSolved, nil
}

// VerifyCTFSubmission is the operator confirmation path for an unverified
// submission. It applies the same required-count/solved_at transition as
// SubmitCTFFlag and is idempotent for an already-accepted row.
func (d *DB) VerifyCTFSubmission(ctx context.Context, challengeID, submissionID int64, source string) (*CTFFlagSubmission, bool, bool, error) {
	if challengeID <= 0 || submissionID <= 0 {
		return nil, false, false, fmt.Errorf("%w: challenge/submission id must be positive", ErrCTFFlagSubmissionInvalid)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, false, err
	}
	defer tx.Rollback() //nolint:errcheck

	var required int
	var solvedAt sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT required_flag_count, solved_at FROM ctf_challenges WHERE id=$1 FOR UPDATE`, challengeID).Scan(&required, &solvedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, false, ErrCTFChallengeNotFound
		}
		return nil, false, false, err
	}
	if required < 1 {
		required = 1
	}

	sub, err := scanCTFFlagSubmission(tx.QueryRowContext(ctx, `SELECT `+ctfFlagSubmissionCols+` FROM ctf_flag_submissions WHERE id=$1 AND challenge_id=$2 FOR UPDATE`, submissionID, challengeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, false, ErrCTFFlagSubmissionNotFound
	}
	if err != nil {
		return nil, false, false, err
	}
	switch sub.Verdict {
	case CTFSubmissionVerdictRejected:
		return nil, false, false, ErrCTFFlagSubmissionNotVerifiable
	case CTFSubmissionVerdictUnverified:
		source = strings.TrimSpace(source)
		sub, err = scanCTFFlagSubmission(tx.QueryRowContext(ctx, `
UPDATE ctf_flag_submissions
SET verdict='accepted', source=CASE WHEN $2 <> '' THEN $2 ELSE source END
WHERE id=$1
RETURNING `+ctfFlagSubmissionCols, submissionID, source))
		if err != nil {
			return nil, false, false, err
		}
	case CTFSubmissionVerdictAccepted:
		// idempotent: re-evaluate the solved transition below.
	}

	var accepted int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM ctf_flag_submissions WHERE challenge_id=$1 AND verdict='accepted'`, challengeID).Scan(&accepted); err != nil {
		return nil, false, false, err
	}
	requiredReached := accepted >= required
	challengeSolved := false
	if sub.Verdict == CTFSubmissionVerdictAccepted && requiredReached && !solvedAt.Valid {
		res, err := tx.ExecContext(ctx, `UPDATE ctf_challenges SET solved_at=now() WHERE id=$1 AND solved_at IS NULL`, challengeID)
		if err != nil {
			return nil, false, false, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			challengeSolved = true
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, false, err
	}
	return sub, requiredReached, challengeSolved, nil
}

// ListCTFFlagSubmissions returns all submissions for a challenge, newest first.
func (d *DB) ListCTFFlagSubmissions(ctx context.Context, challengeID int64) ([]*CTFFlagSubmission, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+ctfFlagSubmissionCols+` FROM ctf_flag_submissions WHERE challenge_id=$1 ORDER BY created_at DESC, id DESC`, challengeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*CTFFlagSubmission{}
	for rows.Next() {
		sub, err := scanCTFFlagSubmission(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// ListCTFAttempts returns the tasks that belong to a challenge, newest attempt
// first. Attempt is just a task with challenge_id set.
func (d *DB) ListCTFAttempts(ctx context.Context, challengeID int64) ([]*Task, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+taskCols+` FROM tasks
WHERE challenge_id=$1 AND deleted_at IS NULL
ORDER BY attempt_no DESC, created_at DESC, id DESC`, challengeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := d.hydrateTasksContext(out); err != nil {
		return nil, err
	}
	return out, nil
}

// ActiveCTFAttempt returns the challenge's single active attempt (status not
// terminal), or nil when there is none. The caller is responsible for enforcing
// the one-active-attempt rule inside its own transaction.
func (d *DB) ActiveCTFAttempt(ctx context.Context, challengeID int64) (*Task, error) {
	t, err := scanTask(d.QueryRowContext(ctx, `SELECT `+taskCols+` FROM tasks
WHERE challenge_id=$1 AND deleted_at IS NULL AND status NOT IN ('done','failed','timeout')
ORDER BY created_at DESC, id DESC LIMIT 1`, challengeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := d.hydrateTaskContext(t); err != nil {
		return nil, err
	}
	return t, nil
}

// MarkCTFChallengeSolved stamps solved_at once. It returns true when this call
// was the first to set it and false when it was already set (idempotent).
func (d *DB) MarkCTFChallengeSolved(ctx context.Context, challengeID int64) (bool, error) {
	res, err := d.ExecContext(ctx, `UPDATE ctf_challenges SET solved_at=now() WHERE id=$1 AND solved_at IS NULL`, challengeID)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return true, nil
	}
	var exists bool
	if err := d.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ctf_challenges WHERE id=$1)`, challengeID).Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		return false, ErrCTFChallengeNotFound
	}
	return false, nil
}

// CTFOverview returns dashboard aggregates across all challenges.
func (d *DB) CTFOverview(ctx context.Context) (*CTFOverview, error) {
	out := &CTFOverview{
		Categories:   []CTFCategoryStat{},
		RecentSolved: []*CTFChallenge{},
	}
	if err := d.QueryRowContext(ctx, `
SELECT count(*),
       count(*) FILTER (WHERE state='draft'),
       count(*) FILTER (WHERE state='ready'),
       count(*) FILTER (WHERE state='archived'),
       count(*) FILTER (WHERE solved_at IS NOT NULL),
       count(*) FILTER (WHERE state='ready' AND solved_at IS NULL)
FROM ctf_challenges`).Scan(&out.Total, &out.Draft, &out.Ready, &out.Archived, &out.Solved, &out.Unsolved); err != nil {
		return nil, err
	}
	if err := d.QueryRowContext(ctx, `
SELECT count(*) FROM tasks
WHERE challenge_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('done','failed','timeout')`).Scan(&out.ActiveAttempts); err != nil {
		return nil, err
	}
	if err := d.QueryRowContext(ctx, `
SELECT count(*), count(*) FILTER (WHERE verdict='accepted')
FROM ctf_flag_submissions`).Scan(&out.Submissions, &out.AcceptedSubmissions); err != nil {
		return nil, err
	}

	rows, err := d.QueryContext(ctx, `SELECT category, count(*), count(*) FILTER (WHERE solved_at IS NOT NULL)
FROM ctf_challenges GROUP BY category ORDER BY category`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var stat CTFCategoryStat
		if err := rows.Scan(&stat.Category, &stat.Total, &stat.Solved); err != nil {
			rows.Close()
			return nil, err
		}
		out.Categories = append(out.Categories, stat)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = d.QueryContext(ctx, `SELECT `+ctfChallengeCols+` FROM ctf_challenges
WHERE solved_at IS NOT NULL ORDER BY solved_at DESC, id DESC LIMIT 5`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		c, err := scanCTFChallenge(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out.RecentSolved = append(out.RecentSolved, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := d.enrichCTFChallenges(ctx, out.RecentSolved); err != nil {
		return nil, err
	}
	return out, nil
}

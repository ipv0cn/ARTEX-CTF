package db

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode"
)

// Task execution modes. TaskModeCoverage is a legacy value kept so stored rows
// and old clients can still be read; coverage mode and its frontier were removed,
// and NormalizeTaskModeAndCoverage accepts only goal and ctf now.
const (
	TaskModeGoal     = "goal"     // Existential reachability: stop once goals are proven (default).
	TaskModeCoverage = "coverage" // Legacy only: the coverage frontier was removed.
	// TaskModeCTF is the goal mode for an isolated lab or benchmark: the pacing rules
	// for production targets are off. Scope, egress, credentials and sandbox are not.
	TaskModeCTF = "ctf"
)

var (
	ErrTaskModeInvalid        = errors.New("invalid task_mode: must be goal or ctf")
	ErrCoverageProfileInvalid = errors.New("unknown coverage_profile")
)

// EndReasonBudget is the tasks.end_reason of a run settled by the run-budget
// wrap-up (server/engine_timeout.go). The column is per run: a revive to running
// clears it (ApplyTaskAdmission, SetStatus).
const EndReasonBudget = "budget"

// Field limits used to normalise the free-text identifiers the ingestion tools
// accept (target actor, surface and vector labels). They are not coverage
// behaviour: only the frontier that used to consume them was removed.
const (
	MaxCoverageSurface  = 200
	MaxCoverageRiskArea = 64
	MaxCoverageVector   = 64
	MaxCoverageEvidence = 500
	MaxCoverageReason   = 500
	MaxCoverageActor    = 128
)

// NormalizeTaskModeAndCoverage validates task_mode. Coverage mode and coverage
// profiles were removed with the coverage frontier; only goal and ctf remain and
// the profile/risk-class arguments are ignored.
func NormalizeTaskModeAndCoverage(mode, _ string, _ []string) (string, string, []string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		m = TaskModeGoal
	}
	if m != TaskModeGoal && m != TaskModeCTF {
		return "", "", nil, ErrTaskModeInvalid
	}
	return m, "", nil, nil
}

// NormalizeCoverageField folds a free-text field to one line: every control
// character (C0, DEL, C1) and the Unicode line/paragraph separators become a
// space, runs of whitespace collapse to one space, and the ends are trimmed.
func NormalizeCoverageField(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// ClampCoverageField shortens s to at most max runes, keeping a short hash suffix
// so two long values do not collapse onto the same label.
func ClampCoverageField(s string, max int) string {
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	sum := sha256.Sum256([]byte(s))
	hexSum := hex.EncodeToString(sum[:])
	const suffixLen = 9 // "~" + 8 hex
	if max <= suffixLen {
		return hexSum[:min(max, len(hexSum))]
	}
	return string(runes[:max-suffixLen]) + "~" + hexSum[:suffixLen-1]
}

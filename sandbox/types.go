package sandbox

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Autumn-27/artex/landlock"
)

// Shared policy and configuration defaults.
const (
	// EnvAuditRoot overrides where panel-side egress decisions are written
	// (defaults to <dataDir>/egress-audit/<task>/egress.jsonl).
	EnvAuditRoot = "ARTEX_AUDIT_ROOT"

	// WorkerUID and WorkerGID are the executor uid/gid; audit files created by
	// the panel are chowned to it so the same task's egress log stays writable.
	WorkerUID = 10001
	WorkerGID = 10001

	// WorkerPycachePrefix is the read-only Python bytecode prefix used by the
	// in-container interpreter.
	WorkerPycachePrefix = "/usr/local/lib/artex-pycache"

	// DefaultProxyPort and DefaultSocksPort are the HTTP and SOCKS5 ports an
	// egress proxy answers on. They seed the target-gate exemption for the task
	// proxy's own address.
	DefaultProxyPort = 3128
	DefaultSocksPort = 1080

	// CaptureMarkerUser and HostOverrideUser are recording-proxy credential
	// users; traffic mirrors these constants for the recording proxy.
	CaptureMarkerUser = "artex-capture"
	HostOverrideUser  = "artex-host"
	CallTokenUser     = "artex-call"

	// MaxDenyKindBytes and MaxDenyPatternBytes bound a deny rule's kind and
	// pattern. A kind is one of the fixed names the policy understands.
	MaxDenyKindBytes    = 32
	MaxDenyPatternBytes = 512
)

// EgressProxyHost is the host name of a task's own egress proxy, exempted from
// the target gate for that task's worker commands.
func EgressProxyHost(taskID string) string { return "artex-egress-" + taskID }

// ErrBadRequest marks malformed input to a sandbox helper.
var ErrBadRequest = errors.New("sandbox invalid request")

// PathGrant is one operator-approved extra directory for a task's filesystem
// policy. It can only add the rights it names.
type PathGrant struct {
	Path   string `json:"path"`
	Access string `json:"access"` // read | write
}

// Path grant access modes.
const (
	PathGrantRead  = "read"
	PathGrantWrite = "write"
)

// MaxPathGrants bounds one task's path grants.
const MaxPathGrants = 16

// LandlockRule converts a validated grant into a Landlock rule. It re-validates
// so a caller that skipped validation cannot smuggle a refused path.
func (g PathGrant) LandlockRule() (landlock.Rule, error) {
	clean, err := landlock.ValidateGrantPath(g.Path)
	if err != nil {
		return landlock.Rule{}, err
	}
	switch g.Access {
	case PathGrantRead:
		return landlock.Rule{Path: clean, Access: landlock.Read}, nil
	case PathGrantWrite:
		return landlock.Rule{Path: clean, Access: landlock.Write}, nil
	}
	return landlock.Rule{}, fmt.Errorf("invalid path grant access %q (want read or write)", g.Access)
}

// WorkerMemoryProfile selects the memory limit for a task's worker.
type WorkerMemoryProfile string

const (
	WorkerMemoryProfileStandard WorkerMemoryProfile = "standard"
	WorkerMemoryProfileHeavy    WorkerMemoryProfile = "heavy"
)

// NormalizeWorkerMemoryProfile validates a profile name; empty means standard.
func NormalizeWorkerMemoryProfile(raw string) (WorkerMemoryProfile, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(WorkerMemoryProfileStandard):
		return WorkerMemoryProfileStandard, nil
	case string(WorkerMemoryProfileHeavy):
		return WorkerMemoryProfileHeavy, nil
	default:
		return "", fmt.Errorf("%w: invalid worker memory profile %q (want standard or heavy)", ErrBadRequest, raw)
	}
}

// WireWorkerMemoryProfile omits the default profile on the wire.
func WireWorkerMemoryProfile(p WorkerMemoryProfile) WorkerMemoryProfile {
	if p == WorkerMemoryProfileStandard {
		return ""
	}
	return p
}

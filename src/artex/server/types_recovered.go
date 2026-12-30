// RECOVERED 0.4.8 DELTA (0.4.3 authoritative source + binary-derived structure).
// Package/file/function layout from Go pclntab; bodies not ported yet are stubs.
// Evidence: _reverse/decomp/ and _reverse/asm/.
package server

import "sync"

type AttackEdge struct {
	Src    int64   `json:"src"`
	Dst    int64   `json:"dst"`
	Rel    string  `json:"rel"`
	Weight float64 `json:"weight"`
	OnPath bool    `json:"on_path"`
}

type AttackNode struct {
	ID           int64   `json:"id"`
	Kind         string  `json:"kind"`
	AttackType   string  `json:"attack_type"`
	Label        string  `json:"label"`
	IsRCE        bool    `json:"is_rce"`
	Severity     string  `json:"severity"`
	VulnClass    string  `json:"vuln_class"`
	AssetIDs     []int64 `json:"asset_ids"`
	CreatedAt    int64   `json:"created_at"`
	Summary      string  `json:"summary,omitempty"`
	Evidence     string  `json:"evidence,omitempty"`
	Reproduction string  `json:"reproduction,omitempty"`
	Status       string  `json:"status,omitempty"`
	Score        int     `json:"score,omitempty"`
	UpdatedAt    int64   `json:"updated_at,omitempty"`
	Transport    bool    `json:"-"`
}

type AttackPathResult struct {
	Path             []int64 `json:"path"`
	Hops             int     `json:"hops"`
	Likelihood       float64 `json:"likelihood"`
	TerminalPriority int     `json:"terminal_priority"`
	Found            bool    `json:"found"`
	Reason           string  `json:"reason,omitempty"`
}

type FindingDetail struct {
	Summary      string `json:"summary"`
	Evidence     string `json:"evidence"`
	Reproduction string `json:"reproduction"`
	Status       string `json:"status"`
	Score        int    `json:"score"`
}

type LicenseState struct {
	Active   bool     `json:"active"`
	Client   string   `json:"client,omitempty"`
	Machine  string   `json:"machine"`
	MAC      string   `json:"mac"`
	Expires  string   `json:"expires,omitempty"`
	Devices  int      `json:"devices"`
	BoundIDs []string `json:"bound_ids,omitempty"`
	Reason   string   `json:"reason,omitempty"`
}

type dohResp struct {
	Answer []struct {
		Type int    "json:\"type\""
		Data string "json:\"data\""
	} `json:"Answer"`
}

type failItem struct {
	ID    int64  `json:"id"`
	Value string `json:"value"`
	Error string `json:"error"`
}

type junkCategory struct {
	Key   string
	Name  string
	Note  string
	Paths []string
	Sizes []int64
	Bytes int64
}

type kbBackupInfo struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
}

type kbShareToken struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Hash       string `json:"hash"`
	CreatedAt  string `json:"created_at"`
	ExpiresAt  string `json:"expires_at,omitempty"`
	LastUsedAt string `json:"last_used_at,omitempty"`
	Revoked    bool   `json:"revoked,omitempty"`
}

type kbSyncSourceResult struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	OK         bool     `json:"ok"`
	Error      string   `json:"error,omitempty"`
	Fetched    int      `json:"fetched"`
	Created    int      `json:"created"`
	Updated    int      `json:"updated"`
	Skipped    int      `json:"skipped"`
	Failed     int      `json:"failed"`
	Errors     []string `json:"errors,omitempty"`
	NextSince  string   `json:"next_since,omitempty"`
	SelfTarget bool     `json:"self_target,omitempty"`
}

type kbsource struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Token      string `json:"token"`
	Enabled    bool   `json:"enabled"`
	LastSyncAt string `json:"last_sync_at,omitempty"`
	LastResult string `json:"last_result,omitempty"`
	Insecure   bool   `json:"insecure,omitempty"`
}

type step struct {
	ID         int64  `json:"id"`
	AttackType string `json:"attack_type"`
	Label      string `json:"label"`
}

type systemNetworkState struct {
	AllowLAN     bool     `json:"allow_lan"`
	ListenAddr   string   `json:"listen_addr"`
	LoopbackOnly bool     `json:"loopback_only"`
	NeedsRestart bool     `json:"needs_restart"`
	LocalURLs    []string `json:"local_urls"`
}

type AttackGraph struct {
	Nodes []AttackNode    `json:"nodes"`
	Edges []AttackEdge    `json:"edges"`
	byIdx map[int64]int   `json:"-"`
	out   map[int64][]int `json:"-"`
}

type hit struct {
	url string
	ms  int64
}

type taskChan struct {
	Index  int
	Group  string
	Port   int
	Banned map[string]bool
	inited bool
}

type taskChanPool struct {
	mu      sync.Mutex
	byTask  map[int64]*taskChan
	free    []int
	nodeUse map[string]int
}

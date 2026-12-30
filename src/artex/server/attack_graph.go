// Reconstructed attack-graph subsystem for ARTEX 0.4.8 (server half, V2A1).
//
// The original binary builds a weighted graph out of exploration nodes/edges and
// scores terminal reachability. The implementation below keeps the same data
// model and externally visible JSON (nodes/edges for /attack-graph, an
// AttackPathResult for /attack-path).
package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Autumn-27/artex/db"
)

// BuildAttackGraphWithAssets maps exploration nodes/edges into the attack graph.
// findingAssets is the binary's extra map parameter (0x10a0ac0, key = finding
// exploration-node id, value = the finding's asset ids), built by
// buildTaskAttackGraph from ListFindingsPage before calling this function.
func BuildAttackGraphWithAssets(nodes []*db.Node, edges []db.Edge, findingAssets map[int64][]int64) *AttackGraph {
	g := &AttackGraph{
		Nodes: make([]AttackNode, 0, len(nodes)),
		Edges: make([]AttackEdge, 0, len(edges)),
		byIdx: make(map[int64]int, len(nodes)),
		out:   make(map[int64][]int, len(nodes)),
	}
	for _, n := range nodes {
		if n == nil {
			continue
		}
		an := mapToAttackNode(n)
		if ids, ok := findingAssets[an.ID]; ok && len(ids) > 0 {
			// Finding rows are the authoritative asset binding for their node.
			an.AssetIDs = append([]int64(nil), ids...)
		}
		g.byIdx[an.ID] = len(g.Nodes)
		g.Nodes = append(g.Nodes, an)
	}
	for _, e := range edges {
		from := g.nodeByID(e.From)
		to := g.nodeByID(e.To)
		rel, weight := deriveAttackRelation(e.Rel, from, to)
		if rel == "" {
			continue
		}
		g.addEdge(AttackEdge{Src: e.From, Dst: e.To, Rel: rel, Weight: weight})
	}
	return g
}

func (g *AttackGraph) nodeByID(id int64) AttackNode {
	if g == nil {
		return AttackNode{}
	}
	if i, ok := g.byIdx[id]; ok && i >= 0 && i < len(g.Nodes) {
		return g.Nodes[i]
	}
	return AttackNode{}
}

func (g *AttackGraph) addEdge(e AttackEdge) {
	if g == nil {
		return
	}
	if _, ok := g.byIdx[e.Src]; !ok {
		return
	}
	if _, ok := g.byIdx[e.Dst]; !ok {
		return
	}
	// Recovered from (*AttackGraph).addEdge (0x10a22c0): default 0.01, clamp at
	// 1.0, and de-duplicate on (src,dst,rel), keeping the larger weight.
	if e.Weight <= 0 {
		e.Weight = 0.01
	}
	if e.Weight > 1 {
		e.Weight = 1
	}
	for i := range g.Edges {
		if g.Edges[i].Src == e.Src && g.Edges[i].Dst == e.Dst && g.Edges[i].Rel == e.Rel {
			if e.Weight > g.Edges[i].Weight {
				g.Edges[i].Weight = e.Weight
			}
			return
		}
	}
	idx := len(g.Edges)
	g.Edges = append(g.Edges, e)
	if g.out == nil {
		g.out = make(map[int64][]int)
	}
	g.out[e.Src] = append(g.out[e.Src], idx)
}

// mapToAttackNode converts one exploration node into an attack-graph node. Most
// exploration payloads are JSON objects; unknown payloads degrade to a plain
// node labelled by kind.
func mapToAttackNode(n *db.Node) AttackNode {
	if n == nil {
		return AttackNode{}
	}
	an := AttackNode{
		ID:        n.ID,
		Kind:      n.Kind,
		Label:     n.Kind,
		AssetIDs:  append([]int64(nil), n.Anchors...),
		CreatedAt: n.CreatedAt.Unix(),
	}
	var m map[string]any
	if len(n.Payload) > 0 {
		_ = json.Unmarshal(n.Payload, &m)
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok {
				if s, ok := v.(string); ok && s != "" {
					return s
				}
			}
		}
		return ""
	}
	if s := get("label", "title", "name"); s != "" {
		an.Label = s
	} else if n.Kind == "goal" {
		an.Label = "goal#" + fmt.Sprintf("%d", n.ID)
	}
	if s := get("summary", "description"); s != "" && an.Label == n.Kind {
		// 0.4.8 uses the node summary text as the graph label for nodes that
		// carry no explicit label/title/name, and does not emit summary itself.
		an.Label = s
	}
	if s := get("evidence", "proof"); s != "" {
		an.Evidence = s
	}
	if s := get("reproduction", "poc"); s != "" {
		an.Reproduction = s
	}
	if s := get("status", "state"); s != "" {
		an.Status = s
	}
	if s := get("severity"); s != "" {
		an.Severity = s
	}
	// Attack type is driven by the exploration node kind, exactly as in
	// mapToAttackNode (0x10a2640):
	//   fact   -> classifyFact(payload)
	//   goal   -> "goal"
	//   finding-> "vuln" (+ vulnclass / severity / is_rce)
	//   digest/intent -> "" ; other kinds -> "info"
	an.AttackType = "info"
	switch n.Kind {
	case "fact":
		an.AttackType = classifyFact(m)
	case "goal":
		an.AttackType = "goal"
	case "finding":
		an.AttackType = "vuln"
		an.VulnClass = normalizeVulnClass(str(m["vulnclass"]))
		an.Severity = v2a1FloorSeverity(strings.ToLower(str(m["severity"])))
		if v, ok := m["is_rce"].(bool); ok {
			an.IsRCE = v
		}
	case "digest", "intent":
		an.AttackType = ""
	}
	if v, ok := m["is_rce"].(bool); ok {
		an.IsRCE = v
	}
	if !an.IsRCE && an.AttackType != "" {
		switch strings.ToLower(an.AttackType) {
		case "rce", "command_execution", "deserialization":
			an.IsRCE = true
		}
	}
	if v, ok := m["asset_ids"]; ok {
		// mapToAttackNode @ 0x10a2640 reads payload.asset_ids through int64Slice.
		if ids := int64Slice(v); len(ids) > 0 {
			an.AssetIDs = ids
		}
	}
	if v, ok := m["score"].(float64); ok {
		an.Score = int(v)
	}
	return an
}

// Fact classification tables recovered from classifyFact (0x10a30c0). The
// binary concatenates summary/subject/description/type/category with spaces,
// lowercases the result, and matches these ordered keyword groups.
var (
	factTargetPrefixes = []string{"任务起点", "起点：", "目标：", "目标 ", "task start", "entry point"}
	factTargetExtra    = []string{"一键创建", "自定义目标"}
	factServiceWords   = []string{
		"端口", "port", "服务", "service", "banner", "开放", "open", "监听", "listen",
		"server:", "http/", "https", "tcp", "udp", "ssh", "ftp", "mysql", "redis", "mssql", "smb",
	}
	factDangerWords = []string{"上传", "后台", "管理", "接口", "登录", "越权", "未授权", "危险", "风险"}
	factCredWords   = []string{"口令", "密码", "credential", "token", "cookie", "hash"}
)

// classifyFact maps a fact payload to one of target/service/danger/credential/info.
func classifyFact(m map[string]any) string {
	if m == nil {
		return "info"
	}
	text := strings.ToLower(strings.Join([]string{
		str(m["summary"]),
		str(m["subject"]),
		str(m["description"]),
		str(m["type"]),
		str(m["category"]),
	}, " "))
	containsAny := func(words []string) bool {
		for _, w := range words {
			if strings.Contains(text, w) {
				return true
			}
		}
		return false
	}
	if containsAny(factTargetPrefixes) || containsAny(factTargetExtra) {
		return "target"
	}
	if containsAny(factServiceWords) {
		return "service"
	}
	if containsAny(factDangerWords) {
		return "danger"
	}
	if containsAny(factCredWords) {
		return "credential"
	}
	return "info"
}

// attackKindClass maps a node kind to the ordinal used by deriveAttackRelation.
func attackKindClass(kind string) int {
	switch kind {
	case "target":
		return 0
	case "info", "service":
		return 1
	case "danger":
		return 2
	case "vuln":
		return 3
	case "credential":
		return 4
	case "foothold":
		return 5
	case "goal":
		return 6
	default:
		return 0
	}
}

// deriveAttackRelation returns the edge label and weight. It reproduces
// deriveAttackRelation (0x10a37a0).
func deriveAttackRelation(rel string, from, to AttackNode) (string, float64) {
	if from.AttackType == "" || to.AttackType == "" {
		return "", 0
	}
	fc := attackKindClass(from.AttackType)
	tc := attackKindClass(to.AttackType)
	switch rel {
	case "covers":
		return "CONTAINS", 0.4
	case "proves", "yields":
		if fc == tc {
			return "LEADS_TO", 0.5
		}
		return "LEADS_TO", 0.75
	case "derived_from":
		if fc == tc {
			return "", 0
		}
		return "LEADS_TO", 0.7
	}
	return "", 0
}

// normalizeVulnClass canonicalises a class label (0x10a5240).
func normalizeVulnClass(v string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(v)), "-", "_")
}

// str renders any scalar the way the UI expects (fmt.Sprint, empty for nil).
func str(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%f", t), "0"), ".")
	default:
		return fmt.Sprint(v)
	}
}

// int64Slice converts JSON arrays / []any / []int64 into []int64.
func int64Slice(v any) []int64 {
	switch t := v.(type) {
	case []int64:
		return append([]int64(nil), t...)
	case []any:
		out := make([]int64, 0, len(t))
		for _, x := range t {
			switch n := x.(type) {
			case float64:
				out = append(out, int64(n))
			case int64:
				out = append(out, n)
			case int:
				out = append(out, int64(n))
			case json.Number:
				if i, err := n.Int64(); err == nil {
					out = append(out, i)
				}
			}
		}
		return out
	}
	return nil
}

// sinkPriority ranks a terminal node (0x10a41c0).
func sinkPriority(n AttackNode) int {
	if n.AttackType == "goal" {
		label := strings.ToLower(n.Label)
		if strings.Contains(label, "shell") {
			return 4
		}
		for _, kw := range []string{"shell", "gets h", "权限", "后台", "flag", "root", "admin", "webshell", "提权"} {
			if strings.Contains(label, kw) {
				return 3
			}
		}
	}
	if n.AttackType == "foothold" {
		return 3
	}
	if n.AttackType == "vuln" && n.IsRCE {
		if n.VulnClass == "critical" || n.VulnClass == "high" {
			return 3
		}
		return 2
	}
	return 0
}

// Attack-chain search limits, recovered from searchBestChain/dfsPaths.
const (
	attackChainMaxDepth  = 16
	attackChainPathLimit = 4000
)

// searchBestChain finds the best path from any start to any target.
func (g *AttackGraph) searchBestChain(starts, targets []int64) AttackPathResult {
	if g == nil || len(starts) == 0 || len(targets) == 0 {
		return AttackPathResult{}
	}
	want := make(map[int64]bool, len(targets))
	for _, id := range targets {
		want[id] = true
	}
	bestHops := int(^uint(0) >> 1)
	bestScore := -1.0
	best := AttackPathResult{}
	pathsLeft := attackChainPathLimit
	for _, start := range starts {
		if pathsLeft <= 0 {
			break
		}
		seen := map[int64]bool{}
		var walk func(id int64, path []int64)
		walk = func(id int64, path []int64) {
			if seen[id] || pathsLeft <= 0 || len(path) > attackChainMaxDepth {
				return
			}
			seen[id] = true
			path = append(path, id)
			if want[id] {
				pathsLeft--
				hops := len(path) - 1
				score := 1.0
				if len(path) > 1 {
					score = g.pathLikelihood(path)
				}
				if hops < bestHops || (hops == bestHops && score > bestScore) {
					bestHops = hops
					bestScore = score
					best = AttackPathResult{
						Path:       append([]int64(nil), path...),
						Hops:       hops,
						Likelihood: score,
						Found:      true,
					}
				}
			} else {
				for _, ei := range g.out[id] {
					if ei < 0 || ei >= len(g.Edges) {
						continue
					}
					walk(g.Edges[ei].Dst, path)
				}
			}
			delete(seen, id)
		}
		walk(start, nil)
	}
	return best
}

// markAttackPath flags the edges that belong to the selected chain.
func (g *AttackGraph) markAttackPath(path []int64) {
	if g == nil || len(path) < 2 {
		return
	}
	for i := 0; i+1 < len(path); i++ {
		for j := range g.Edges {
			if g.Edges[j].Src == path[i] && g.Edges[j].Dst == path[i+1] {
				g.Edges[j].OnPath = true
				break
			}
		}
	}
}

// PickAttackChain picks the most promising chain to a terminal node
// (0x10a3aa0).
func (g *AttackGraph) PickAttackChain() AttackPathResult {
	entries := make([]int64, 0, len(g.Nodes))
	var buckets [5][]int64
	if g != nil {
		for _, n := range g.Nodes {
			if n.AttackType == "" || n.Transport {
				continue
			}
			switch n.AttackType {
			case "target", "service", "info":
				entries = append(entries, n.ID)
			}
			if p := sinkPriority(n); p > 0 && p < len(buckets) {
				buckets[p] = append(buckets[p], n.ID)
			}
		}
	}
	if len(entries) == 0 {
		return AttackPathResult{Reason: "图里没有可作为入口的目标/服务节点"}
	}
	for p := len(buckets) - 1; p >= 1; p-- {
		if len(buckets[p]) == 0 {
			continue
		}
		res := g.searchBestChain(entries, buckets[p])
		if !res.Found {
			continue
		}
		res.TerminalPriority = p
		g.markAttackPath(res.Path)
		return res
	}
	return AttackPathResult{Reason: "没有从入口到 RCE/立足点的可达路径"}
}

// dfsPaths enumerates simple paths (capped) for diagnostics/tests.
func (g *AttackGraph) dfsPaths(start int64) [][]int64 {
	var out [][]int64
	if g == nil {
		return out
	}
	seen := map[int64]bool{}
	var walk func(id int64, path []int64)
	walk = func(id int64, path []int64) {
		if seen[id] || len(path) >= 32 {
			return
		}
		seen[id] = true
		path = append(path, id)
		next := g.out[id]
		if len(next) == 0 {
			out = append(out, append([]int64(nil), path...))
		}
		for _, ei := range next {
			if ei < 0 || ei >= len(g.Edges) {
				continue
			}
			walk(g.Edges[ei].Dst, path)
		}
		delete(seen, id)
	}
	walk(start, nil)
	return out
}

// pathLikelihood is a bounded confidence score for a chain.
func (g *AttackGraph) pathLikelihood(path []int64) float64 {
	if g == nil || len(path) < 2 {
		return 0
	}
	score := 0.0
	for i := 0; i+1 < len(path); i++ {
		w := 1.0
		for _, ei := range g.out[path[i]] {
			if ei >= 0 && ei < len(g.Edges) && g.Edges[ei].Dst == path[i+1] {
				w = g.Edges[ei].Weight
				break
			}
		}
		score += 1 / (1 + w)
	}
	score /= float64(len(path) - 1)
	if score > 1 {
		score = 1
	}
	if score < 0 {
		score = 0
	}
	return score
}

// LearnEdgeWeight reports whether an edge carries enough information to learn a
// weight from (relation text and a positive observed weight).
func LearnEdgeWeight(e *AttackEdge) bool {
	return e != nil && len(e.Rel) > 2 && e.Weight > 0
}

// ApplyLearnedWeights replaces edge weights from a relation->weight table.
func (g *AttackGraph) ApplyLearnedWeights(weights map[string]float64) {
	if g == nil {
		return
	}
	for i := range g.Edges {
		if w, ok := weights[g.Edges[i].Rel]; ok && w > 0 {
			g.Edges[i].Weight = w
		}
	}
}

// InjectPivotDemo adds a synthetic lateral-movement hop after every RCE node so
// the UI can demo graph rendering on sparse tasks.
func (g *AttackGraph) InjectPivotDemo() {
	if g == nil || len(g.Nodes) == 0 {
		return
	}
	next := int64(0)
	for _, n := range g.Nodes {
		if n.ID >= next {
			next = n.ID + 1
		}
	}
	for _, n := range g.Nodes {
		if !n.IsRCE {
			continue
		}
		demo := AttackNode{
			ID:         next,
			Kind:       "pivot",
			AttackType: "pivot",
			VulnClass:  "pivot",
			Label:      "内网横向跳板",
			Severity:   "medium",
			CreatedAt:  n.CreatedAt,
		}
		next++
		g.byIdx[demo.ID] = len(g.Nodes)
		g.Nodes = append(g.Nodes, demo)
		g.addEdge(AttackEdge{Src: n.ID, Dst: demo.ID, Rel: "pivot_to", Weight: 1})
	}
}

// buildTaskAttackGraph loads the task's exploration graph plus its direct
// source-task graphs and maps them into an AttackGraph.
func (s *Server) buildTaskAttackGraph(t *Task) (*AttackGraph, error) {
	if t == nil || t.Store == nil {
		return &AttackGraph{}, nil
	}
	nodes, err := t.Store.Nodes(2000)
	if err != nil {
		return nil, err
	}
	edges, err := t.Store.Edges(5000)
	if err != nil {
		return nil, err
	}
	sources, _ := t.Store.DirectSourceStores()
	for _, src := range sources {
		if src.Store == nil {
			continue
		}
		sn, err := src.Store.Nodes(2000)
		if err != nil {
			continue
		}
		se, _ := src.Store.Edges(5000)
		nodes = append(nodes, sn...)
		edges = append(edges, se...)
	}
	// Binary queries this task's findings (FindingFilter{TaskID}, page 1,
	// pageSize 2000) and passes map[NodeID][]AssetIDs to the graph builder.
	findingAssets := map[int64][]int64{}
	if s.m != nil && s.m.pg != nil {
		if fs, _, ferr := s.m.pg.ListFindingsPage(db.FindingFilter{TaskID: t.ID}, 1, 2000); ferr == nil {
			for _, f := range fs {
				if f == nil || f.NodeID == nil || *f.NodeID <= 0 || len(f.AssetIDs) == 0 {
					continue
				}
				findingAssets[*f.NodeID] = append([]int64(nil), f.AssetIDs...)
			}
		}
	}
	return BuildAttackGraphWithAssets(nodes, edges, findingAssets), nil
}

// GET /api/exploration/attack-graph?task=<id>&demo=1
func (s *Server) attackGraph(w http.ResponseWriter, req *http.Request) {
	taskID := req.URL.Query().Get("task")
	t := s.m.ResolveTask(taskID)
	if t == nil {
		writeJSON(w, 200, map[string]any{"nodes": []AttackNode{}, "edges": []AttackEdge{}})
		return
	}
	g, err := s.buildTaskAttackGraph(t)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	g.PickAttackChain()
	if req.URL.Query().Get("demo") == "1" {
		g.InjectPivotDemo()
	}
	// The 0.4.8 binary writes the graph's raw edge slice: when the task has no
	// edges the field serialises as JSON null (nodes stays a []). Do not coerce
	// the empty slice to [] here — that was a reconstruction artifact.
	var edges []AttackEdge
	if len(g.Edges) > 0 {
		edges = g.Edges
	}
	writeJSON(w, 200, map[string]any{"nodes": g.Nodes, "edges": edges})
}

// GET /api/exploration/attack-path?task=<id>
func (s *Server) attackPath(w http.ResponseWriter, req *http.Request) {
	taskID := req.URL.Query().Get("task")
	t := s.m.ResolveTask(taskID)
	if t == nil {
		writeJSON(w, 200, map[string]any{"found": false, "reason": "任务不存在或已结束"})
		return
	}
	g, err := s.buildTaskAttackGraph(t)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	res := g.PickAttackChain()
	onPath := make([]int64, 0)
	pathSet := make(map[int64]bool, len(res.Path))
	for _, id := range res.Path {
		pathSet[id] = true
	}
	for i := range g.Edges {
		if pathSet[g.Edges[i].Src] && pathSet[g.Edges[i].Dst] {
			g.Edges[i].OnPath = true
			onPath = append(onPath, int64(i))
		}
	}
	out := map[string]any{
		"found":             res.Found,
		"path":              res.Path,
		"hops":              res.Hops,
		"likelihood":        res.Likelihood,
		"terminal_priority": res.TerminalPriority,
		"node_count":        len(g.Nodes),
		"edge_count":        len(g.Edges),
		"on_path_edges":     onPath,
		"steps":             []any{},
	}
	if res.Reason != "" {
		out["reason"] = res.Reason
	}
	writeJSON(w, 200, out)
}

// reproductionText joins finding reproduction fragments into one block.
func reproductionText(texts ...string) string {
	parts := make([]string, 0, len(texts))
	for _, t := range texts {
		if s := strings.TrimSpace(t); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

// writeRepro writes a reproduction block to w.
func writeRepro(w io.Writer, texts ...string) error {
	_, err := io.WriteString(w, reproductionText(texts...))
	return err
}

// writeReproLabel renders a short reproduction label.
func writeReproLabel(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return "复现步骤"
	}
	return label
}

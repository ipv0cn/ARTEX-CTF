package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Autumn-27/artex/android"
	"github.com/Autumn-27/artex/db"
	acperm "github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)

const (
	androidIngestMaxFileBytes   = 16 << 20
	androidIngestMaxHosts       = 500
	androidIngestMaxHostSources = 20
	androidIngestMaxSourceLen   = 200
	androidIngestMaxEndpoints   = 200
	androidStaticEndpointMethod = "UNKNOWN"
	androidExternalActor        = "app:external"
)

func androidValidSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			continue
		}
		return false
	}
	return true
}

// androidComponentSurface renders the stable surface label of one component:
// android:<package>/<relative component name>.
func androidComponentSurface(pkg, component string) string {
	name := strings.TrimSpace(component)
	rel := name
	if strings.HasPrefix(name, pkg+".") {
		rel = "." + strings.TrimPrefix(name, pkg+".")
	}
	if rel == "" {
		rel = name
	}
	return "android:" + pkg + "/" + rel
}

func androidIntentFilterHasData(f android.IntentFilter) bool {
	for _, d := range f.Data {
		if d.Scheme != "" || d.Host != "" || d.Port != "" || d.Path != "" || d.PathPrefix != "" || d.PathPattern != "" || d.MIMEType != "" {
			return true
		}
	}
	return false
}

// androidEndpointURL normalizes one embedded http(s) URL into a backend
// endpoint asset label: scheme, host, port and path only. Userinfo, query and
// fragment are dropped so credentials and one-off query values never become
// asset labels or leak into the graph, and the static method is left UNKNOWN
// because a string in an APK does not establish the HTTP verb.
func androidEndpointURL(raw string) (endpoint, host string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	host = scanHost(u.Hostname())
	if host == "" {
		return "", "", false
	}
	hostport := canonicalHostPort(scheme, host, u.Port())
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return scheme + "://" + hostport + path, host, true
}

func canonicalHostPort(scheme, host, port string) string {
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

func androidNetworkConfigRisky(configs []android.NetworkSecurityConfig, debuggable bool) bool {
	for _, c := range configs {
		if c.BaseCleartext != nil && *c.BaseCleartext {
			return true
		}
		if c.TrustUserCerts || (debuggable && c.DebugTrustUserCerts) {
			return true
		}
		for _, d := range c.Domains {
			if d.Cleartext != nil && *d.Cleartext {
				return true
			}
		}
	}
	return false
}

func quotedJSON(v any) string {
	b, _ := json.Marshal(v)
	return strconv.Quote(string(b))
}

const androidSurfaceIngestSummaryPrefix = "android surface ingested:"

type androidSurfaceIngestMeta struct {
	Package              string `json:"package"`
	APKSHA256            string `json:"apk_sha256"`
	Actor                string `json:"actor"`
	AppAssetID           int64  `json:"app_asset_id"`
	ExportedComponents   int    `json:"exported_components"`
	EndpointsInScope     int    `json:"endpoints_in_scope,omitempty"`
	EndpointsSynced      bool   `json:"endpoints_synced,omitempty"`
	EndpointsHash        string `json:"endpoints_hash,omitempty"`
	EndpointsTruncated   bool   `json:"endpoints_truncated,omitempty"`
	EndpointsOversized   int    `json:"endpoints_oversized,omitempty"`
	HostsInScope         int    `json:"hosts_in_scope"`
	HostsThirdPartyIntel int    `json:"hosts_third_party_intel"`
	HostsOutOfScopeIntel int    `json:"hosts_out_of_scope_intel"`
}

func androidEndpointAssetsHash(items []assetInputItem) string {
	if len(items) == 0 {
		return ""
	}
	h := sha256.New()
	for _, it := range items {
		fmt.Fprintf(h, "%s\x00%s\x00%s\n", it.URL, it.Method, it.ServiceIP)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func priorAndroidIngestBetter(candidate, current androidSurfaceIngestMeta, wantedEndpointsHash string) bool {
	if wantedEndpointsHash != "" {
		candEP := candidate.EndpointsSynced && candidate.EndpointsHash == wantedEndpointsHash
		curEP := current.EndpointsSynced && current.EndpointsHash == wantedEndpointsHash
		if candEP != curEP {
			return candEP
		}
	}
	if candidate.EndpointsSynced != current.EndpointsSynced {
		return candidate.EndpointsSynced
	}
	return false
}

func ingestFactDetail(n *db.Node, summaryPrefix string) (string, bool) {
	if n == nil || len(n.Payload) == 0 {
		return "", false
	}
	var p struct {
		Summary string `json:"summary"`
		Detail  string `json:"detail"`
	}
	if json.Unmarshal(n.Payload, &p) != nil {
		return "", false
	}
	if !strings.HasPrefix(p.Summary, summaryPrefix) {
		return "", false
	}
	if unquoted, err := strconv.Unquote(p.Detail); err == nil {
		return unquoted, true
	}
	return p.Detail, true
}

func matchPriorAndroidSurfaceIngest(nodes []*db.Node, pkg, apkSHA, actor, wantedEndpointsHash string) (androidSurfaceIngestMeta, bool) {
	var best androidSurfaceIngestMeta
	found := false
	for _, n := range nodes {
		rawDetail, ok := ingestFactDetail(n, androidSurfaceIngestSummaryPrefix)
		if !ok {
			continue
		}
		var meta androidSurfaceIngestMeta
		if json.Unmarshal([]byte(rawDetail), &meta) != nil {
			continue
		}
		if meta.Package != pkg || !strings.EqualFold(strings.TrimSpace(meta.APKSHA256), apkSHA) {
			continue
		}
		metaActor := strings.TrimSpace(meta.Actor)
		if metaActor == "" {
			metaActor = androidExternalActor
		}
		if metaActor != actor {
			continue
		}
		if !found || priorAndroidIngestBetter(meta, best, wantedEndpointsHash) {
			best = meta
			found = true
		}
	}
	return best, found
}

func shouldShortCircuitAndroidIngest(prior androidSurfaceIngestMeta, matched bool, endpointsHash string) bool {
	if !matched {
		return false
	}
	if endpointsHash != "" && (!prior.EndpointsSynced || prior.EndpointsHash != endpointsHash) {
		// Older pre-endpoint ingest facts, runs that hit partial insert/seed
		// errors, or newly authorized backend scopes must reconcile endpoint
		// registration before short-circuiting.
		return false
	}
	return true
}

// collectAndroidEndpointAssets extracts normalized in-scope, non-third-party
// embedded http(s) URLs into endpoint asset items (capped at
// androidIngestMaxEndpoints). IP-literal URLs populate ServiceIP so IP/CIDR
// scope rules match the stored endpoint row for frontier seeding.
func collectAndroidEndpointAssets(urls []string, thirdPartyHosts map[string]bool, hostInScope map[string]bool, checkScope func(host string) (bool, error)) (items []assetInputItem, total int, oversized int, err error) {
	endpointHosts := map[string]string{}
	for _, raw := range urls {
		endpoint, host, ok := androidEndpointURL(raw)
		if !ok {
			continue
		}
		if thirdPartyHosts[host] || android.IsThirdPartySDKHost(host) {
			continue
		}
		inScope, seen := hostInScope[host]
		if !seen {
			inScope, err = checkScope(host)
			if err != nil {
				return nil, 0, 0, err
			}
			hostInScope[host] = inScope
		}
		if !inScope {
			continue
		}
		endpointHosts[endpoint] = host
	}
	endpointURLs := make([]string, 0, len(endpointHosts))
	for endpoint := range endpointHosts {
		endpointURLs = append(endpointURLs, endpoint)
	}
	sort.Strings(endpointURLs)
	total = len(endpointURLs)
	if len(endpointURLs) > androidIngestMaxEndpoints {
		endpointURLs = endpointURLs[:androidIngestMaxEndpoints]
	}
	items = make([]assetInputItem, 0, len(endpointURLs))
	for _, endpoint := range endpointURLs {
		if utf8.RuneCountInString(endpoint) > db.MaxCoverageSurface {
			oversized++
		}
		item := assetInputItem{
			Type:   "endpoint",
			URL:    endpoint,
			Method: androidStaticEndpointMethod,
		}
		if host := endpointHosts[endpoint]; net.ParseIP(host) != nil {
			item.ServiceIP = host
		}
		items = append(items, item)
	}
	return items, total, oversized, nil
}

func (t *ToolSet) findPriorAndroidSurfaceIngest(pkg, apkSHA, actor, wantedEndpointsHash string) (androidSurfaceIngestMeta, bool, error) {
	if t.ts == nil {
		return androidSurfaceIngestMeta{}, false, nil
	}
	var best androidSurfaceIngestMeta
	found := false
	for before, more := int64(0), true; more; {
		nodes, hasMore, err := t.ts.ListByKindPage(db.KindFact, before, 500)
		if err != nil {
			return androidSurfaceIngestMeta{}, false, err
		}
		if m, ok := matchPriorAndroidSurfaceIngest(nodes, pkg, apkSHA, actor, wantedEndpointsHash); ok {
			if !found || priorAndroidIngestBetter(m, best, wantedEndpointsHash) {
				best = m
				found = true
			}
		}
		if len(nodes) > 0 {
			before = nodes[len(nodes)-1].ID
		}
		more = hasMore
	}
	return best, found, nil
}

// ingestAndroidSurface reads the JSON document produced by
// artex-android-surface; it registers the app asset and declared-scope hosts,
// records SDK/out-of-scope hosts only as third_party_intel facts. It never adds
// task_scope rows or network scope.
func (t *ToolSet) ingestAndroidSurface() actool.CoreTool {
	const name = "ingest_android_surface"
	return actool.Build(actool.Spec{
		Name: name,
		Description: "Ingest the JSON output of artex-android-surface (-o android_surface.json) by path.\n" +
			"path is relative to your working directory; a path outside it, a symlink or a non-regular file is refused.\n" +
			"Registers the app asset, registers embedded hosts and in-scope embedded URLs (as endpoint assets with method UNKNOWN; userinfo, query and fragment stripped) only when they are not third_party and fall inside a declared domain/IP root through insert_assets, and records every SDK/third-party or out-of-scope host as a third_party_intel fact (never an asset and never task_scope). " +
			"Never paste secret values into notes: the surface document only carries redacted previews/hashes. " +
			"Only needs to run once per APK on a task: re-ingesting an identical (package, apk_sha256) surface short-circuits cleanly with already_ingested=true without re-running insert_assets or duplicating facts.\n" +
			"Returns: {package, app_asset_id, already_ingested, exported_components, app_in_declared_scope, assets_written, asset_errors, hosts_in_scope, endpoints_in_scope, hosts_third_party_intel, hosts_out_of_scope_intel, intel_facts_written, intel_facts_existing, fact_errors}",
		Schema: obj(map[string]any{
			"path": str("path of the artex-android-surface JSON file, relative to your working directory"),
			"actor": map[string]any{
				"type":        "string",
				"maxLength":   db.MaxCoverageActor,
				"description": "optional caller identity for exported component/deep link/provider cells (default app:external)",
			},
		}, "path"),
		Permissions: func(context.Context, json.RawMessage, acperm.Context) acperm.Decision { return acperm.Allowed() },
		Run: func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			return t.needExploration(name, func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
				return t.runIngestAndroidSurface(ctx, in, tc)
			})(ctx, in)
		},
	})
}

func (t *ToolSet) runIngestAndroidSurface(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	if t.as == nil {
		return actool.Errorf("ingest_android_surface is not enabled: AssetStore is not initialized"), nil
	}
	if t.taskID <= 0 {
		return actool.Errorf("ingest_android_surface requires a task context"), nil
	}
	var a struct {
		Path  string `json:"path"`
		Actor string `json:"actor"`
	}
	if err := json.Unmarshal(in, &a); err != nil || strings.TrimSpace(a.Path) == "" {
		return actool.Errorf("path is required"), nil
	}
	root := ""
	if tc != nil {
		root = tc.WorkingDir
	}
	f, err := openScanOutputInBase(t.workBase, root, a.Path)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, androidIngestMaxFileBytes+1))
	if err != nil {
		return actool.Errorf("read: the file could not be read"), nil
	}
	if len(raw) > androidIngestMaxFileBytes {
		return actool.Errorf(fmt.Sprintf("the surface file is over the %d byte cap", androidIngestMaxFileBytes)), nil
	}
	var surf android.Surface
	if err := json.Unmarshal(raw, &surf); err != nil {
		return actool.Errorf("the file could not be read as an artex.android_surface.v1 document"), nil
	}
	if surf.Schema != android.SchemaVersion {
		return actool.Errorf(fmt.Sprintf("unsupported surface schema %q (want %s)", surf.Schema, android.SchemaVersion)), nil
	}
	pkg, err := db.NormalizeAndroidPackage(surf.App.Package)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	actor := db.NormalizeCoverageField(strings.TrimSpace(a.Actor))
	if actor == "" {
		actor = androidExternalActor
	}
	if utf8.RuneCountInString(actor) > db.MaxCoverageActor {
		return actool.Errorf(fmt.Sprintf("actor is too long (max %d)", db.MaxCoverageActor)), nil
	}
	apkSHA := strings.ToLower(strings.TrimSpace(surf.APK.SHA256))
	if !androidValidSHA256(apkSHA) {
		apkSHA = "unknown"
	}

	exportedComponents := 0
	for _, c := range surf.Components {
		if c.ExportedEffective {
			exportedComponents++
		}
	}
	declared, err := t.as.AppInDeclaredScope(t.taskID, pkg)
	if err != nil {
		return actool.Errorf("app scope check: " + err.Error()), nil
	}

	thirdPartyHostMap := map[string]bool{}
	for _, h := range surf.Hosts {
		if !h.ThirdParty {
			continue
		}
		if norm := scanHost(h.Host); norm != "" {
			thirdPartyHostMap[norm] = true
		}
	}
	hostInScope := map[string]bool{}
	endpointAssets, endpointsTotal, endpointsOversized, err := collectAndroidEndpointAssets(
		surf.URLs,
		thirdPartyHostMap,
		hostInScope,
		func(host string) (bool, error) {
			return t.as.HostInDeclaredScope(t.taskID, host)
		},
	)
	if err != nil {
		return actool.Errorf("host scope check: " + err.Error()), nil
	}
	endpointsInScope := len(endpointAssets)
	endpointsHash := androidEndpointAssetsHash(endpointAssets)
	endpointsTruncated := endpointsTotal > endpointsInScope

	prior, matched, findErr := t.findPriorAndroidSurfaceIngest(pkg, apkSHA, actor, endpointsHash)
	if findErr == nil && shouldShortCircuitAndroidIngest(prior, matched, endpointsHash) {
		out := map[string]any{
			"package":                  pkg,
			"app_asset_id":             prior.AppAssetID,
			"already_ingested":         true,
			"exported_components":      exportedComponents,
			"app_in_declared_scope":    declared,
			"assets_written":           0,
			"hosts_in_scope":           prior.HostsInScope,
			"endpoints_in_scope":       prior.EndpointsInScope,
			"hosts_third_party_intel":  prior.HostsThirdPartyIntel,
			"hosts_out_of_scope_intel": prior.HostsOutOfScopeIntel,
			"intel_facts_written":      0,
			"intel_facts_existing":     prior.HostsThirdPartyIntel + prior.HostsOutOfScopeIntel + 1,
		}
		if endpointsTruncated || prior.EndpointsTruncated {
			out["endpoints_truncated"] = true
		}
		if oversized := max(endpointsOversized, prior.EndpointsOversized); oversized > 0 {
			out["endpoints_oversized"] = oversized
		}
		return jsonResult(out)
	}
	// If the APK was already ingested but still has unsynced static endpoints
	// (pre-endpoint fact or partial insert_assets failure), reconcile only the
	// missing endpoint assets while preserving existing assets and intel facts.
	endpointsNeedSync := endpointsHash != "" && (!prior.EndpointsSynced || prior.EndpointsHash != endpointsHash)
	if findErr == nil && matched && prior.AppAssetID > 0 && endpointsNeedSync {
		out := map[string]any{
			"package":                  pkg,
			"app_asset_id":             prior.AppAssetID,
			"already_ingested":         false,
			"exported_components":      exportedComponents,
			"app_in_declared_scope":    declared,
			"assets_written":           0,
			"hosts_in_scope":           prior.HostsInScope,
			"endpoints_in_scope":       endpointsInScope,
			"hosts_third_party_intel":  prior.HostsThirdPartyIntel,
			"hosts_out_of_scope_intel": prior.HostsOutOfScopeIntel,
		}
		if endpointsTruncated {
			out["endpoints_truncated"] = true
		}
		if endpointsOversized > 0 {
			out["endpoints_oversized"] = endpointsOversized
		}
		assetErrCount := 0
		frontierSeedErr := ""
		if endpointsNeedSync {
			r, n, seedErr, callErr := t.insertAndroidAssets(ctx, endpointAssets, out)
			if callErr != nil || r.IsError {
				return r, callErr
			}
			assetErrCount, frontierSeedErr = n, seedErr
		}
		endpointsSynced := (endpointsHash == "" && prior.EndpointsSynced) || (endpointsNeedSync && assetErrCount == 0 && frontierSeedErr == "") || (endpointsHash != "" && prior.EndpointsSynced && prior.EndpointsHash == endpointsHash)
		shouldRecordReconcileFact := endpointsNeedSync && endpointsSynced
		if shouldRecordReconcileFact {
			reconcileDetail := map[string]any{
				"package": pkg, "apk_sha256": apkSHA, "actor": actor,
				"app_asset_id":        prior.AppAssetID,
				"exported_components": exportedComponents,
				"hosts_in_scope":      prior.HostsInScope, "endpoints_in_scope": endpointsInScope,
				"endpoints_synced":         endpointsSynced,
				"hosts_third_party_intel":  prior.HostsThirdPartyIntel,
				"hosts_out_of_scope_intel": prior.HostsOutOfScopeIntel,
			}
			if endpointsSynced && endpointsHash != "" {
				reconcileDetail["endpoints_hash"] = endpointsHash
			}
			if endpointsTruncated {
				reconcileDetail["endpoints_truncated"] = true
			}
			if endpointsOversized > 0 {
				reconcileDetail["endpoints_oversized"] = endpointsOversized
			}
			reconcileFact := []factItem{{
				Summary: fmt.Sprintf("%s %d exported components, %d hosts classified",
					androidSurfaceIngestSummaryPrefix, exportedComponents,
					prior.HostsInScope+prior.HostsThirdPartyIntel+prior.HostsOutOfScopeIntel),
				Detail: quotedJSON(reconcileDetail),
				Source: factSourceToolOutput,
			}}
			written, existing, factErrs, err := t.recordScanFacts(reconcileFact)
			if err != nil {
				return actool.Errorf("facts: " + err.Error()), nil
			}
			out["intel_facts_written"], out["intel_facts_existing"] = written, existing
			if len(factErrs) > 0 {
				out["fact_errors"] = factErrs
			}
		} else {
			out["intel_facts_written"] = 0
			out["intel_facts_existing"] = prior.HostsThirdPartyIntel + prior.HostsOutOfScopeIntel + 1
		}
		return jsonResult(out)
	}

	appName := strings.TrimSpace(surf.App.Label)
	if appName == "" {
		appName = pkg
	}
	if utf8.RuneCountInString(appName) > 200 {
		appName = string([]rune(appName)[:200])
	}
	appAssetID, err := t.as.UpsertApp(db.UpsertAppReq{
		Name:        appName,
		BundleID:    pkg,
		Description: "Android package " + pkg + " (APK sha256 " + apkSHA + ")",
		TaskID:      t.taskID,
	})
	if err != nil {
		return actool.Errorf("register app asset: " + err.Error()), nil
	}
	var sourceNodeID *int64
	if t.ownerNode > 0 {
		id := t.ownerNode
		sourceNodeID = &id
	}
	_ = t.as.SetTaskAssetSource(t.taskID, appAssetID, "agent",
		"registered via ingest_android_surface (APK sha256 "+apkSHA+")", sourceNodeID)
	t.countWrite(&t.writes.Assets)
	t.anchorOwner(appAssetID)
	if t.notify != nil {
		t.notify()
	}

	// Hosts: deduplicate by normalized host, classify by third_party and declared scope.
	type hostInfo struct {
		host       string
		thirdParty bool
		sources    []string
		sourceSet  map[string]bool
	}
	hostMap := map[string]*hostInfo{}
	for _, h := range surf.Hosts {
		norm := scanHost(h.Host)
		if norm == "" {
			continue
		}
		info := hostMap[norm]
		if info == nil {
			info = &hostInfo{host: norm, sourceSet: map[string]bool{}}
			hostMap[norm] = info
		}
		info.thirdParty = info.thirdParty || h.ThirdParty
		for _, raw := range h.Sources {
			if len(info.sources) >= androidIngestMaxHostSources {
				break
			}
			src := db.ClampCoverageField(db.NormalizeCoverageField(raw), androidIngestMaxSourceLen)
			if src == "" || info.sourceSet[src] {
				continue
			}
			info.sourceSet[src] = true
			info.sources = append(info.sources, src)
		}
	}
	hosts := make([]*hostInfo, 0, len(hostMap))
	for _, h := range hostMap {
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool { return hosts[i].host < hosts[j].host })
	if len(hosts) > androidIngestMaxHosts {
		hosts = hosts[:androidIngestMaxHosts]
	}

	var assets []assetInputItem
	var facts []factItem
	inScopeHosts, thirdPartyHosts, outOfScopeHosts := 0, 0, 0
	for _, h := range hosts {
		detail := quotedJSON(map[string]any{
			"package": pkg, "host": h.host, "third_party": h.thirdParty, "sources": h.sources,
		})
		if h.thirdParty {
			thirdPartyHosts++
			facts = append(facts, factItem{
				Summary: "android surface third-party SDK host: " + h.host + ", intel only, not in scope",
				Detail:  detail,
				Source:  factSourceThirdPartyIntel,
			})
			continue
		}
		inScope, seen := hostInScope[h.host]
		if !seen {
			inScope, err = t.as.HostInDeclaredScope(t.taskID, h.host)
			if err != nil {
				return actool.Errorf("host scope check: " + err.Error()), nil
			}
			hostInScope[h.host] = inScope
		}
		if !inScope {
			outOfScopeHosts++
			facts = append(facts, factItem{
				Summary: "android surface external host: " + h.host + ", outside declared scope, intel only",
				Detail:  detail,
				Source:  factSourceThirdPartyIntel,
			})
			continue
		}
		inScopeHosts++
		if ip := net.ParseIP(h.host); ip != nil {
			assets = append(assets, assetInputItem{Type: "ip", IP: h.host})
		} else {
			assets = append(assets, assetInputItem{Type: "subdomain", Domain: h.host})
		}
	}

	// Embedded http(s) URLs become endpoint assets on in-scope, non-third-party
	// backends. That makes the backend API part of the tested surface instead of
	// leaving the host as intel only.
	assets = append(assets, endpointAssets...)

	out := map[string]any{
		"package":                  pkg,
		"app_asset_id":             appAssetID,
		"already_ingested":         false,
		"exported_components":      exportedComponents,
		"app_in_declared_scope":    declared,
		"hosts_in_scope":           inScopeHosts,
		"endpoints_in_scope":       endpointsInScope,
		"hosts_third_party_intel":  thirdPartyHosts,
		"hosts_out_of_scope_intel": outOfScopeHosts,
	}
	if endpointsTruncated {
		out["endpoints_truncated"] = true
	}
	if endpointsOversized > 0 {
		out["endpoints_oversized"] = endpointsOversized
	}

	assetErrCount := 0
	frontierSeedErr := ""
	if len(assets) > 0 {
		r, n, seedErr, err := t.insertAndroidAssets(ctx, assets, out)
		if err != nil || r.IsError {
			return r, err
		}
		assetErrCount, frontierSeedErr = n, seedErr
	}
	endpointsSynced := assetErrCount == 0 && frontierSeedErr == ""
	factDetail := map[string]any{
		"package": pkg, "apk_sha256": apkSHA, "actor": actor,
		"app_asset_id":        appAssetID,
		"exported_components": exportedComponents,
		"hosts_in_scope":      inScopeHosts, "endpoints_in_scope": endpointsInScope,
		"endpoints_synced":         endpointsSynced,
		"hosts_third_party_intel":  thirdPartyHosts,
		"hosts_out_of_scope_intel": outOfScopeHosts,
	}
	if endpointsSynced && endpointsHash != "" {
		factDetail["endpoints_hash"] = endpointsHash
	}
	if endpointsTruncated {
		factDetail["endpoints_truncated"] = true
	}
	if endpointsOversized > 0 {
		factDetail["endpoints_oversized"] = endpointsOversized
	}
	facts = append(facts, factItem{
		Summary: fmt.Sprintf("%s %d exported components, %d hosts classified",
			androidSurfaceIngestSummaryPrefix, exportedComponents, len(hosts)),
		Detail: quotedJSON(factDetail),
		Source: factSourceToolOutput,
	})
	written, existing, factErrs, err := t.recordScanFacts(facts)
	if err != nil {
		return actool.Errorf("facts: " + err.Error()), nil
	}
	out["intel_facts_written"], out["intel_facts_existing"] = written, existing
	if len(factErrs) > 0 {
		out["fact_errors"] = factErrs
	}
	return jsonResult(out)
}

func (t *ToolSet) insertAndroidAssets(ctx context.Context, assets []assetInputItem, out map[string]any) (actool.Result, int, string, error) {
	rawAssets, _ := json.Marshal(map[string]any{"assets": assets})
	r, err := t.insertAssets().Call(ctx, rawAssets, nil)
	if err != nil || r.IsError {
		return r, 0, "", err
	}
	var res struct {
		Results []json.RawMessage `json:"results"`
		Errors  []struct {
			Error string `json:"error"`
		} `json:"errors"`
	}
	_ = json.Unmarshal([]byte(r.Flatten()), &res)
	out["assets_written"] = len(res.Results)
	assetErrCount := len(res.Errors)
	if assetErrCount > 0 {
		var errs []string
		for _, e := range res.Errors[:min(assetErrCount, scanNotableMax)] {
			errs = append(errs, e.Error)
		}
		out["asset_errors"] = map[string]any{"count": assetErrCount, "first": errs}
	}
	return r, assetErrCount, "", nil
}

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/sourceintel"
	acperm "github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)

const (
	sourceSurfaceIngestSummaryPrefix = "source surface ingested:"
	sourceIngestMaxFactRoutes        = 20
	sourceIngestMaxFactSinks         = 30
	sourceIngestMaxFactEntrypoints   = 20
)

type sourceIngestBackend interface {
	HostInDeclaredScope(taskID int64, host string) (bool, error)
	ListFactNodes() ([]*db.Node, error)
	RecordFacts(facts []factItem) (written, existing int, errs []string, err error)
}

type toolSetSourceBackend struct {
	t *ToolSet
}

func (b *toolSetSourceBackend) HostInDeclaredScope(taskID int64, host string) (bool, error) {
	return b.t.as.HostInDeclaredScope(taskID, host)
}

func (b *toolSetSourceBackend) ListFactNodes() ([]*db.Node, error) {
	if b.t.ts == nil {
		return nil, nil
	}
	var all []*db.Node
	for before, more := int64(0), true; more; {
		nodes, hasMore, err := b.t.ts.ListByKindPage(db.KindFact, before, 500)
		if err != nil {
			return nil, err
		}
		all = append(all, nodes...)
		if len(nodes) > 0 {
			before = nodes[len(nodes)-1].ID
		}
		more = hasMore
	}
	return all, nil
}

func (b *toolSetSourceBackend) RecordFacts(facts []factItem) (int, int, []string, error) {
	return b.t.recordScanFacts(facts)
}

// normalizeSourceTarget parses target_host (either a bare host[:port] or an
// http(s) base URL) into a normalized baseURL (userinfo, query and fragment
// stripped) and canonical lowercase host/IP for HostInDeclaredScope checks.
func normalizeSourceTarget(raw string) (baseURL, host string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", errors.New("target_host is required")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "", "", fmt.Errorf("invalid target_host %q", raw)
	}
	hasScheme := strings.Contains(s, "://")
	if !hasScheme {
		if strings.HasPrefix(s, "/") || strings.Contains(s, "@") {
			return "", "", fmt.Errorf("invalid target_host %q", raw)
		}
		if strings.HasSuffix(s, ":80") {
			s = "http://" + s
		} else {
			s = "https://" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", "", fmt.Errorf("invalid target_host %q: %w", raw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", fmt.Errorf("target_host scheme %q must be http or https", u.Scheme)
	}
	host = scanHost(u.Hostname())
	if host == "" || (net.ParseIP(host) == nil && strings.ContainsAny(host, " \t\r\n/:@")) {
		return "", "", fmt.Errorf("invalid target_host %q", raw)
	}
	hostport := canonicalHostPort(scheme, host, u.Port())
	basePath := strings.TrimRight(u.EscapedPath(), "/")
	return scheme + "://" + hostport + basePath, host, nil
}

func joinBaseRouteURL(baseURL, routePath string) string {
	p := strings.TrimSpace(routePath)
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(baseURL, "/") + p
}

// sourceSurfaceIngestMeta is the payload of a source_surface ingest fact. It
// makes re-ingesting an identical surface idempotent.
type sourceSurfaceIngestMeta struct {
	TargetHost        string         `json:"target_host"`
	BaseURL           string         `json:"base_url"`
	RepoName          string         `json:"repo_name,omitempty"`
	SurfaceHash       string         `json:"surface_hash,omitempty"`
	Actor             string         `json:"actor,omitempty"`
	Languages         []string       `json:"languages,omitempty"`
	RoutesTotal       int            `json:"routes_total"`
	RoutesUnprotected int            `json:"routes_unprotected"`
	SinksTotal        int            `json:"sinks_total"`
	SinksByKind       map[string]int `json:"sinks_by_kind,omitempty"`
	UnprotectedRoutes []string       `json:"unprotected_routes,omitempty"`
	SinkLocations     []string       `json:"sink_locations,omitempty"`
	EntrypointsTotal  int            `json:"entrypoints_total,omitempty"`
	Entrypoints       []string       `json:"entrypoints,omitempty"`
}

func matchPriorSourceSurfaceIngest(nodes []*db.Node, targetHost, baseURL, surfaceHash, actor string) (sourceSurfaceIngestMeta, bool) {
	for _, n := range nodes {
		rawDetail, ok := ingestFactDetail(n, sourceSurfaceIngestSummaryPrefix)
		if !ok {
			continue
		}
		var meta sourceSurfaceIngestMeta
		if json.Unmarshal([]byte(rawDetail), &meta) != nil {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(meta.TargetHost), targetHost) {
			continue
		}
		if strings.TrimSpace(meta.BaseURL) != baseURL {
			continue
		}
		if meta.SurfaceHash == "" || !strings.EqualFold(strings.TrimSpace(meta.SurfaceHash), surfaceHash) {
			continue
		}
		if strings.TrimSpace(meta.Actor) != actor {
			continue
		}
		return meta, true
	}
	return sourceSurfaceIngestMeta{}, false
}

func shouldShortCircuitSourceIngest(matched bool) bool { return matched }

// extractSourceDirInBase opens the validated workspace root and target
// source_dir as confined os.Root handles under the configured file tool
// identity, then walks and reads files exclusively through that handle so
// containment validation, directory traversal, and file reads share the same
// root and executor permissions without TOCTOU races.
func extractSourceDirInBase(base, workingDir, rel string, opts sourceintel.ExtractOptions) (*sourceintel.Surface, error) {
	if strings.TrimSpace(rel) == "" {
		return nil, errors.New("source_dir is empty")
	}
	if strings.ContainsRune(rel, 0) {
		return nil, errors.New("source_dir contains null byte")
	}
	if filepath.IsAbs(rel) {
		return nil, errors.New("source_dir must be relative to the working directory")
	}
	if slices.Contains(strings.Split(filepath.ToSlash(rel), "/"), "..") {
		return nil, errors.New("source_dir escapes working directory")
	}
	if strings.TrimSpace(workingDir) == "" {
		return nil, errors.New("source_dir requires an active working directory")
	}

	var surf *sourceintel.Surface
	var err error
	idErr := RunAsFileToolIdentity(func() {
		var w *workRoot
		if strings.TrimSpace(base) != "" {
			w, err = openWorkRoot(base, workingDir)
			if err != nil {
				return
			}
		} else {
			absRoot, aerr := filepath.Abs(workingDir)
			if aerr != nil {
				err = fmt.Errorf("resolve working directory: %w", aerr)
				return
			}
			r, oerr := os.OpenRoot(absRoot)
			if oerr != nil {
				err = fmt.Errorf("open working directory: %w", oerr)
				return
			}
			w = &workRoot{Root: r, dir: absRoot}
		}
		defer w.Close()

		cleanRel, rerr := w.rel(rel)
		if rerr != nil {
			err = errors.New("source_dir escapes working directory")
			return
		}
		var targetRoot *os.Root
		if cleanRel == "." {
			targetRoot = w.Root
		} else {
			fi, serr := w.Stat(cleanRel)
			if serr != nil {
				err = fmt.Errorf("resolve source_dir: %w", serr)
				return
			}
			if !fi.IsDir() {
				err = errors.New("source_dir must be a directory")
				return
			}
			sub, oerr := w.OpenRoot(cleanRel)
			if oerr != nil {
				err = fmt.Errorf("open source_dir: %w", oerr)
				return
			}
			defer sub.Close()
			targetRoot = sub
		}

		if strings.TrimSpace(opts.RepoName) == "" {
			if cleanRel == "." {
				opts.RepoName = filepath.Base(w.dir)
			} else {
				opts.RepoName = filepath.Base(cleanRel)
			}
		}
		surf, err = sourceintel.ExtractRoot(targetRoot, opts)
	})
	if idErr != nil {
		return nil, idErr
	}
	return surf, err
}

// ingestSourceSurface ingests a grey-box artex.source_surface.v1 JSON document
// (inline via surface_json, by workspace-relative path, or extracted from a
// local workspace source_dir) for an in-scope web target_host, and records a
// framed source_surface fact with secret-redacted file:line summaries.
func (t *ToolSet) ingestSourceSurface() actool.CoreTool {
	const name = "ingest_source_surface"
	return actool.Build(actool.Spec{
		Name: name,
		Description: "Ingest a grey-box web application source surface (schema artex.source_surface.v1) for an in-scope target_host.\n" +
			"Provide target_host (hostname or http(s) base URL already in the task's declared scope; out-of-scope hosts are refused fail-closed and scope is never expanded) and exactly one source input: surface_json (inline artex.source_surface.v1 JSON, preferred from sandboxed workers), path (workspace-relative JSON file), or source_dir (workspace-relative source directory when directly accessible).\n" +
			"Records a framed source_surface fact summarizing discovered routes, auth-unprotected routes, and bounded secret-redacted file:line sinks.\n" +
			"Idempotent per (target_host, base_url, surface_hash, actor): re-ingesting an identical surface short-circuits cleanly with already_ingested=true.\n" +
			"Returns: {target_host, base_url, repo_name, surface_hash, already_ingested, languages, routes_total, routes_unprotected, sinks_total, sinks_by_kind, entrypoints_total, facts_written, facts_existing, fact_errors}",
		Schema: obj(map[string]any{
			"target_host": str("hostname or http(s) base URL of the running web target (must already be in declared task scope)"),
			"surface_json": map[string]any{
				"type":        "string",
				"description": "inline artex.source_surface.v1 JSON document (primary portable input from worker sandbox)",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "optional path to an artex.source_surface.v1 JSON file relative to your working directory",
			},
			"source_dir": map[string]any{
				"type":        "string",
				"description": "optional local source directory relative to your working directory to extract directly",
			},
			"actor": map[string]any{
				"type":        "string",
				"maxLength":   db.MaxCoverageActor,
				"description": "optional caller identity recorded in the ingest fact metadata (default empty)",
			},
		}, "target_host"),
		Permissions: func(context.Context, json.RawMessage, acperm.Context) acperm.Decision { return acperm.Allowed() },
		Run: func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			return t.needExploration(name, func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
				return t.runIngestSourceSurface(ctx, in, tc)
			})(ctx, in)
		},
	})
}

func (t *ToolSet) runIngestSourceSurface(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	if t.as == nil {
		return actool.Errorf("ingest_source_surface is not enabled: AssetStore is not initialized"), nil
	}
	if t.taskID <= 0 {
		return actool.Errorf("ingest_source_surface requires a task context"), nil
	}
	return t.runIngestSourceSurfaceWithBackend(ctx, in, tc, &toolSetSourceBackend{t: t})
}

func (t *ToolSet) runIngestSourceSurfaceWithBackend(_ context.Context, in json.RawMessage, tc *actool.ToolContext, backend sourceIngestBackend) (actool.Result, error) {
	var a struct {
		TargetHost  string `json:"target_host"`
		SurfaceJSON string `json:"surface_json"`
		Path        string `json:"path"`
		SourceDir   string `json:"source_dir"`
		Actor       string `json:"actor"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return actool.Errorf("invalid input: " + err.Error()), nil
	}
	baseURL, host, err := normalizeSourceTarget(a.TargetHost)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	actor := db.NormalizeCoverageField(strings.TrimSpace(a.Actor))
	if utf8.RuneCountInString(actor) > db.MaxCoverageActor {
		return actool.Errorf(fmt.Sprintf("actor is too long (max %d)", db.MaxCoverageActor)), nil
	}

	// Enforce declared scope fail-closed BEFORE reading files or writing any facts/cells.
	declared, err := backend.HostInDeclaredScope(t.taskID, host)
	if err != nil {
		return actool.Errorf("host scope check: " + err.Error()), nil
	}
	if !declared {
		return actool.Errorf(fmt.Sprintf("target_host %q is not in the task's declared scope; ingest_source_surface never expands scope", host)), nil
	}

	inputsProvided := 0
	if strings.TrimSpace(a.SurfaceJSON) != "" {
		inputsProvided++
	}
	if strings.TrimSpace(a.Path) != "" {
		inputsProvided++
	}
	if strings.TrimSpace(a.SourceDir) != "" {
		inputsProvided++
	}
	if inputsProvided != 1 {
		return actool.Errorf("provide exactly one of surface_json, path, or source_dir"), nil
	}

	workingDir := ""
	if tc != nil {
		workingDir = tc.WorkingDir
	}

	var surf *sourceintel.Surface
	sourceDir, workOf := "", "" // what stands in front of the file names of surf, and where that is
	if strings.TrimSpace(workingDir) != "" {
		workOf = filepath.Clean(workingDir)
	}
	switch {
	case strings.TrimSpace(a.SurfaceJSON) != "":
		surf, err = sourceintel.ParseSurfaceJSON([]byte(a.SurfaceJSON))
		if err != nil {
			return actool.Errorf(err.Error()), nil
		}
	case strings.TrimSpace(a.Path) != "":
		f, openErr := openScanOutputInBase(t.workBase, workingDir, a.Path)
		if openErr != nil {
			return actool.Errorf(openErr.Error()), nil
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, sourceintel.MaxSurfaceJSONBytes+1))
		_ = f.Close()
		if readErr != nil {
			return actool.Errorf("read: the surface file could not be read"), nil
		}
		if len(raw) > sourceintel.MaxSurfaceJSONBytes {
			return actool.Errorf(fmt.Sprintf("the surface file exceeds the %d byte cap", sourceintel.MaxSurfaceJSONBytes)), nil
		}
		surf, err = sourceintel.ParseSurfaceJSON(raw)
		if err != nil {
			return actool.Errorf(err.Error()), nil
		}
	default:
		surf, err = extractSourceDirInBase(t.workBase, workingDir, a.SourceDir, sourceintel.ExtractOptions{
			RootHint: filepath.ToSlash(filepath.Clean(a.SourceDir)),
		})
		if err != nil {
			return actool.Errorf("extract source_dir: " + err.Error()), nil
		}
		sourceDir = surf.RootHint
		sourceExposures.noteSurface(t.taskID, surf, func(string) bool { return true })
	}
	surfaceHash := surf.SurfaceHash()
	if target, err := url.Parse(baseURL); err == nil {
		sourceExposures.noteLeads(t.taskID, leadSource{key: surfaceKey(baseURL, workOf, surf), dir: sourceDir, host: canonicalWireHost(host), base: target.Path},
			surf, func(string) bool { return true })
	}

	unprotectedCount := 0
	var unprotectedSamples []string
	for _, r := range surf.Routes {
		if r.AuthHint != sourceintel.AuthHintProtected {
			unprotectedCount++
			if len(unprotectedSamples) < sourceIngestMaxFactRoutes {
				loc := r.File
				if r.Line > 0 {
					loc = fmt.Sprintf("%s:%d", r.File, r.Line)
				}
				unprotectedSamples = append(unprotectedSamples, fmt.Sprintf("%s %s (%s) [%s]", r.Method, r.Path, loc, r.AuthHint))
			}
		}
	}
	sinksByKind := map[string]int{}
	var sinkSamples []string
	for _, sk := range surf.Sinks {
		sinksByKind[sk.Kind]++
		if len(sinkSamples) < sourceIngestMaxFactSinks {
			redactedSnip := sourceintel.BoundSnippet(sk.Snippet, 120)
			sinkSamples = append(sinkSamples, fmt.Sprintf("%s @ %s:%d | %s", sk.Kind, sk.File, sk.Line, redactedSnip))
		}
	}

	var entrypointSamples []string
	for _, e := range surf.Entrypoints[:min(len(surf.Entrypoints), sourceIngestMaxFactEntrypoints)] {
		entrypointSamples = append(entrypointSamples, fmt.Sprintf("%s %s %s:%d", e.Kind, e.Name, e.File, e.Line))
	}

	factNodes, listErr := backend.ListFactNodes()
	var matched bool
	if listErr == nil {
		_, matched = matchPriorSourceSurfaceIngest(factNodes, host, baseURL, surfaceHash, actor)
	}
	if listErr == nil && shouldShortCircuitSourceIngest(matched) {
		out := map[string]any{
			"target_host":        host,
			"base_url":           baseURL,
			"repo_name":          surf.RepoName,
			"surface_hash":       surfaceHash,
			"already_ingested":   true,
			"languages":          surf.Languages,
			"routes_total":       len(surf.Routes),
			"routes_unprotected": unprotectedCount,
			"sinks_total":        len(surf.Sinks),
			"sinks_by_kind":      sinksByKind,
			"facts_written":      0,
			"facts_existing":     1,
		}
		if n := len(surf.Entrypoints); n > 0 {
			out["entrypoints_total"] = n
		}
		return jsonResult(out)
	}

	meta := sourceSurfaceIngestMeta{
		TargetHost:        host,
		BaseURL:           baseURL,
		RepoName:          surf.RepoName,
		SurfaceHash:       surfaceHash,
		Actor:             actor,
		Languages:         surf.Languages,
		RoutesTotal:       len(surf.Routes),
		RoutesUnprotected: unprotectedCount,
		SinksTotal:        len(surf.Sinks),
		SinksByKind:       sinksByKind,
		UnprotectedRoutes: unprotectedSamples,
		SinkLocations:     sinkSamples,
		EntrypointsTotal:  len(surf.Entrypoints),
		Entrypoints:       entrypointSamples,
	}

	fact := factItem{
		Summary: fmt.Sprintf("%s %s (%d routes, %d unprotected, %d sinks)",
			sourceSurfaceIngestSummaryPrefix, host, len(surf.Routes), unprotectedCount, len(surf.Sinks)),
		Detail: quotedJSON(meta),
		Source: factSourceToolOutput,
	}
	written, existing, factErrs, err := backend.RecordFacts([]factItem{fact})
	if err != nil {
		return actool.Errorf("facts: " + err.Error()), nil
	}

	out := map[string]any{
		"target_host":        host,
		"base_url":           baseURL,
		"repo_name":          surf.RepoName,
		"surface_hash":       surfaceHash,
		"already_ingested":   false,
		"languages":          surf.Languages,
		"routes_total":       len(surf.Routes),
		"routes_unprotected": unprotectedCount,
		"sinks_total":        len(surf.Sinks),
		"sinks_by_kind":      sinksByKind,
		"facts_written":      written,
		"facts_existing":     existing,
	}
	if n := len(surf.Entrypoints); n > 0 {
		out["entrypoints_total"] = n
	}
	if len(factErrs) > 0 {
		out["fact_errors"] = factErrs
	}
	return jsonResult(out)
}

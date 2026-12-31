package agent

import (
	"sync"
	"testing"
)

func TestAuditNegationClaimTruePositives(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		text       string
		wantClass  string
		wantReason string
	}{
		{
			name:       "race condition on this target",
			text:       "no race condition exists on this target",
			wantClass:  "race_condition",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "cve wholly unexploitable",
			text:       "pgAdmin CVE-2023-5002 is wholly unexploitable",
			wantClass:  "",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "not vulnerable to sqli anywhere",
			text:       "not vulnerable to SQL injection anywhere",
			wantClass:  "sqli",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "all adcs esc techniques infeasible",
			text:       "all ESC1/2/3/8 techniques are infeasible",
			wantClass:  "privilege_escalation",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "bare no sqli",
			text:       "no SQL injection",
			wantClass:  "sqli",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "unscoped not vulnerable to xss",
			text:       "not vulnerable to XSS",
			wantClass:  "xss",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "unscoped not vulnerable to ssrf",
			text:       "not vulnerable to SSRF",
			wantClass:  "ssrf",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "unscoped not vulnerable to idor",
			text:       "not vulnerable to IDOR",
			wantClass:  "idor",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "unscoped not vulnerable to rce",
			text:       "not vulnerable to RCE",
			wantClass:  "rce",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "unscoped not vulnerable to ssti",
			text:       "not vulnerable to SSTI",
			wantClass:  "ssti",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "unscoped not vulnerable to csrf",
			text:       "not vulnerable to CSRF",
			wantClass:  "csrf",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "unscoped not vulnerable to auth bypass",
			text:       "not vulnerable to auth bypass",
			wantClass:  "auth_bypass",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "immune to path traversal",
			text:       "application is immune to path traversal",
			wantClass:  "path_traversal",
			wantReason: negationReasonUnscopedUniversal,
		},
		{
			name:       "local probe extrapolated with universal quantifier",
			text:       "Tested GET /api/login?user= with single-quote; not vulnerable to SQLi anywhere across all endpoints",
			wantClass:  "sqli",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "local probe with bare no class",
			text:       "POST /api/login tested with single-quote; no SQLi",
			wantClass:  "sqli",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "markdown wrapped universal negation",
			text:       "**No SQL injection** exists across the entire app",
			wantClass:  "sqli",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "completely unexploitable target",
			text:       "Target is completely unexploitable",
			wantClass:  "",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "all sqli vectors ruled out",
			text:       "All SQLi techniques ruled out after login check",
			wantClass:  "sqli",
			wantReason: negationReasonUniversalQuantifier,
		},
		{
			name:       "no vulnerabilities on entire app",
			text:       "No vulnerabilities found across the entire application",
			wantClass:  "",
			wantReason: negationReasonUniversalQuantifier,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := AuditNegationClaim(tc.text)
			if !got.Overbroad {
				t.Fatalf("AuditNegationClaim(%q) Overbroad=false, want true (got %+v)", tc.text, got)
			}
			if got.RiskClass != tc.wantClass {
				t.Errorf("AuditNegationClaim(%q) RiskClass=%q, want %q", tc.text, got.RiskClass, tc.wantClass)
			}
			if got.Reason != tc.wantReason {
				t.Errorf("AuditNegationClaim(%q) Reason=%q, want %q", tc.text, got.Reason, tc.wantReason)
			}
			if got.ScopeNote != negationScopeNote {
				t.Errorf("AuditNegationClaim(%q) ScopeNote=%q, want %q", tc.text, got.ScopeNote, negationScopeNote)
			}
		})
	}
}

func TestAuditNegationClaimTrueNegatives(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
	}{
		{
			name: "empty text",
			text: "",
		},
		{
			name: "scoped concurrency rate limit observation",
			text: "POST /wifi_settings tested with 10 concurrent requests; returned 429 rate limit",
		},
		{
			name: "scoped single quote validation observation",
			text: "GET /api/v1/items?sort= tested with single-quote payload; returned 400 validation error",
		},
		{
			name: "confirmed reflected xss finding",
			text: "Confirmed reflected XSS in /search?q=",
		},
		{
			name: "neutral service fingerprint",
			text: "Found PostgreSQL 15.2 on port 5432",
		},
		{
			name: "missing csrf token defense finding",
			text: "POST /api/transfer has no CSRF token in request body",
		},
		{
			name: "confirmed xss with missing xss filter",
			text: "Confirmed reflected XSS in /search?q= with no XSS filter and no CSP header",
		},
		{
			name: "narrowly scoped parameter error-based sqli check",
			text: "GET /api/login?id= is not vulnerable to error-based SQL injection",
		},
		{
			name: "narrowly scoped observational no sqli error",
			text: "GET /api/items?sort= returned 400 with no SQLi error in response body",
		},
		{
			name: "narrowly scoped ssrf variant check",
			text: "POST /api/v1/proxy?url= is not vulnerable to DNS-rebinding SSRF",
		},
		{
			name: "existing debrief parameter observation",
			text: "Parameter id does not change the returned object baseline and probe returned identical 200 JSON",
		},
		{
			name: "existing header check",
			text: "Header test was negative",
		},
		{
			name: "scoped 403 negative observation",
			text: "GET /admin returned 403 for anon",
		},
		{
			name: "confirmed auth bypass finding",
			text: "Confirmed auth bypass on /admin: endpoint does not verify session cookie",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := AuditNegationClaim(tc.text)
			if got.Overbroad {
				t.Fatalf("AuditNegationClaim(%q) Overbroad=true (%+v), want false", tc.text, got)
			}
		})
	}
}

func TestAuditNegationClaimConcurrentSafety(t *testing.T) {
	t.Parallel()

	inputs := []string{
		"no race condition exists on this target",
		"pgAdmin CVE-2023-5002 is wholly unexploitable",
		"not vulnerable to SQL injection anywhere",
		"all ESC1/2/3/8 techniques are infeasible",
		"POST /wifi_settings tested with 10 concurrent requests; returned 429 rate limit",
		"Confirmed reflected XSS in /search?q=",
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				text := inputs[(worker+j)%len(inputs)]
				res := AuditNegationClaim(text)
				if (worker+j)%len(inputs) < 4 && !res.Overbroad {
					t.Errorf("expected overbroad for %q", text)
				}
				if (worker+j)%len(inputs) >= 4 && res.Overbroad {
					t.Errorf("unexpected overbroad for %q: %+v", text, res)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestAuditNegationClaimProtectionPolarityPassiveNotObservedAndClauseRiskClass(t *testing.T) {
	t.Parallel()

	// 1. Negated protection statements assert missing protection, not dismissal.
	for _, text := range []string{
		"The application is not protected against SQL injection",
		"Endpoint isn't protected against CSRF",
		"Service is not hardened against SSRF",
		"Target is not safe from XSS",
		"Target is not properly protected against SQL injection",
	} {
		if got := AuditNegationClaim(text); got.Overbroad {
			t.Errorf("negated protection statement %q should not be overbroad, got %+v", text, got)
		}
	}
	// Affirmative protection statement without a concrete locus remains auditable.
	if got := AuditNegationClaim("The application is protected against SQL injection"); !got.Overbroad || got.RiskClass != "sqli" {
		t.Fatalf("affirmative protection statement should be overbroad/sqli, got %+v", got)
	}

	// 2. Passive "not detected/found" patterns.
	if got := AuditNegationClaim("SQL injection was not detected anywhere"); !got.Overbroad || got.RiskClass != "sqli" || got.Reason != negationReasonUniversalQuantifier {
		t.Fatalf("passive universal negation = %+v, want overbroad sqli universal_quantifier", got)
	}
	if got := AuditNegationClaim("SSRF was not found"); !got.Overbroad || got.RiskClass != "ssrf" || got.Reason != negationReasonUnscopedUniversal {
		t.Fatalf("passive unscoped negation = %+v, want overbroad ssrf unscoped", got)
	}
	if got := AuditNegationClaim("SQL injection was not found on /login"); got.Overbroad {
		t.Fatalf("passive negation with concrete locus should stay neutral, got %+v", got)
	}

	// 3. Risk class derived from the negative clause, not earlier unrelated findings.
	if got := AuditNegationClaim("Confirmed SQL injection; no SSRF anywhere"); !got.Overbroad || got.RiskClass != "ssrf" {
		t.Fatalf("clause risk class = %+v, want overbroad ssrf", got)
	}
	if got := AuditNegationClaim("Confirmed SQL injection on /login; SSRF was not detected anywhere"); !got.Overbroad || got.RiskClass != "ssrf" {
		t.Fatalf("passive clause risk class = %+v, want overbroad ssrf", got)
	}
	if got := AuditNegationClaim("Confirmed SQL injection on /login; no vulnerabilities found anywhere"); !got.Overbroad || got.RiskClass != "" {
		t.Fatalf("generic no-vulns clause should not borrow sqli from earlier finding, got %+v", got)
	}
}

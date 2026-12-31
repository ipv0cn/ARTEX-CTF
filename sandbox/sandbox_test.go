package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestEgressPolicyAllowDenyAndDNSPinning(t *testing.T) {
	// Policy 1: domain allowlist only (no private CIDRs) — verifies
	// metadata/RFC1918/IPv6/rebind denial.
	polStrict, err := NewEgressPolicy("task-7", []string{"allowed.example"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	polStrict.Resolver = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "rebind.allowed.example":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		case "ipv6-imds.allowed.example":
			return []netip.Addr{netip.MustParseAddr("fd00:ec2::254")}, nil
		case "ipv6.allowed.example":
			return []netip.Addr{netip.MustParseAddr("2606:2800:220:1:248:1893:25c8:1946")}, nil
		case "ok.allowed.example":
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		default:
			return nil, errors.New("nxdomain")
		}
	}

	deniedHosts := []string{
		"169.254.169.254",
		"fd00:ec2::254",
		"168.63.129.16",
		"100.100.100.200",
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"evil.example",
		"rebind.allowed.example",    // DNS rebinding to IMDS denied!
		"ipv6-imds.allowed.example", // IPv6 IMDS denied unless in ARTEX_SCOPE_CIDRS!
	}
	for _, h := range deniedHosts {
		if _, err := polStrict.ResolveAndCheck(context.Background(), h); err == nil {
			t.Errorf("host %q was unexpectedly allowed", h)
		}
	}
	if ip, err := polStrict.ResolveAndCheck(context.Background(), "ok.allowed.example"); err != nil || ip.String() != "93.184.216.34" {
		t.Fatalf("ok.allowed.example = %v %v, want 93.184.216.34", ip, err)
	}
	if ip, err := polStrict.ResolveAndCheck(context.Background(), "ipv6.allowed.example"); err != nil || ip.String() != "2606:2800:220:1:248:1893:25c8:1946" {
		t.Fatalf("ipv6.allowed.example = %v %v, want public global IPv6 allowed", ip, err)
	}
}

type composeProject struct {
	Networks map[string]struct {
		Internal bool `json:"internal"`
	} `json:"networks"`
	Services map[string]struct {
		Networks    map[string]any    `json:"networks"`
		Volumes     []map[string]any  `json:"volumes"`
		Environment map[string]string `json:"environment"`
		Image       string            `json:"image"`
	} `json:"services"`
}

// composeRendered renders docker-compose.yml with the fixture-owned variables
// removed from the caller's environment, then appends extra entries.
func composeRendered(t *testing.T, extra ...string) composeProject {
	t.Helper()
	return renderComposeFiles(t, []string{"../docker-compose.yml"}, extra...)
}

func renderComposeFiles(t *testing.T, files []string, extra ...string) composeProject {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker CLI not available")
	}
	env := make([]string, 0, len(os.Environ())+3)
	for _, kv := range os.Environ() {
		// The fixture decides these, never the caller's shell: a developer with
		// ARTEX_DOCKER_SOCK or COMPOSE_PROFILES exported must still see the
		// rendered single-container default.
		if strings.HasPrefix(kv, "ARTEX_DOCKER_SOCK=") || strings.HasPrefix(kv, "COMPOSE_PROFILES=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "POSTGRES_PASSWORD=test")
	env = append(env, extra...)
	// --env-file /dev/null: Compose would otherwise also read the checkout's
	// .env, which would make the rendered fixture depend on the developer's file.
	args := []string{"compose", "--env-file", os.DevNull}
	for _, file := range files {
		args = append(args, "-f", file)
	}
	cmd := exec.Command("docker", append(args, "config", "--format", "json")...)
	cmd.Env = env
	// Compose can emit warnings on stderr and sensitive values in the rendered JSON.
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config failed: %v", err)
	}
	var cfg composeProject
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("unmarshal compose json: %v", err)
	}
	return cfg
}

// assertNoEngineSocket pins the single-container boundary: no service may
// mount the host Docker API socket or carry the runner/capture wiring that
// used to require it.
func assertNoEngineSocket(t *testing.T, cfg composeProject) {
	t.Helper()
	for name, svc := range cfg.Services {
		for _, v := range svc.Volumes {
			src, _ := v["source"].(string)
			tgt, _ := v["target"].(string)
			if strings.Contains(src, "docker.sock") || strings.Contains(tgt, "docker.sock") {
				t.Fatalf("service %s must not mount an engine socket, got %s -> %s", name, src, tgt)
			}
		}
		for k := range svc.Environment {
			if strings.Contains(k, "DOCKER_SOCK") || strings.HasPrefix(k, "ARTEX_RUNNER_") ||
				strings.HasPrefix(k, "ARTEX_CAPTURE_") || strings.HasPrefix(k, "ARTEX_EGRESS_") ||
				k == "ARTEX_SANDBOX" || strings.HasPrefix(k, "ARTEX_SANDBOX_") {
				t.Fatalf("service %s must not carry sandbox/runner/capture env %q", name, k)
			}
		}
	}
}

func TestComposeSandboxConfigBoundary(t *testing.T) {
	cfg := composeRendered(t)
	// The single-container topology: only postgres and artex, no runner or
	// per-task worker/egress-proxy services.
	if len(cfg.Services) != 2 {
		t.Fatalf("compose services = %v, want only postgres and artex", cfg.Services)
	}
	for _, gone := range []string{"artex-runner", "artex-worker", "artex-egress-proxy"} {
		if _, ok := cfg.Services[gone]; ok {
			t.Fatalf("compose must not define %s", gone)
		}
	}
	// Networks: only default and the internal ghidra-internal network.
	if len(cfg.Networks) != 2 {
		t.Fatalf("compose networks = %+v, want only default and ghidra-internal", cfg.Networks)
	}
	for _, gone := range []string{"runner-net", "egress-net", "capture-net"} {
		if _, ok := cfg.Networks[gone]; ok {
			t.Fatalf("compose must not define network %s", gone)
		}
	}
	if _, ok := cfg.Networks["default"]; !ok {
		t.Fatalf("compose is missing the default network: %+v", cfg.Networks)
	}
	gi, ok := cfg.Networks["ghidra-internal"]
	if !ok || !gi.Internal {
		t.Fatalf("ghidra-internal must be internal: true, got %+v", cfg.Networks)
	}
	artexSvc := cfg.Services["artex"]
	if _, ok := artexSvc.Environment["ARTEX_SANDBOX"]; ok {
		t.Fatal("artex must no longer receive ARTEX_SANDBOX: the sandbox mode switch is removed")
	}
	for _, gone := range []string{"ARTEX_SANDBOX_INTERACTIVE_SHELL", "ARTEX_RUNNER_URL", "ARTEX_RUNNER_TOKEN"} {
		if _, ok := artexSvc.Environment[gone]; ok {
			t.Fatalf("artex must not receive %s", gone)
		}
	}
	_, hasDefault := artexSvc.Networks["default"]
	_, hasInternal := artexSvc.Networks["ghidra-internal"]
	if len(artexSvc.Networks) != 2 || !hasDefault || !hasInternal {
		t.Fatalf("artex must attach ONLY to default and ghidra-internal, got %+v", artexSvc.Networks)
	}
	assertNoEngineSocket(t, cfg)
}

// The single Compose file must render in both deployment modes, and the
// profile-gated Ghidra sidecar only when its profile is enabled.
func TestComposeDocumentedOverlaysRender(t *testing.T) {
	cases := []struct {
		name    string
		files   []string
		service string
		envs    []string
	}{
		{"base", []string{"../docker-compose.yml"}, "artex", nil},
		{"prebuilt", []string{"../docker-compose.yml"}, "artex", ghcrImageEnvs()},
		{"ghidra-profile", []string{"../docker-compose.yml"}, "ghidra", []string{"COMPOSE_PROFILES=ghidra"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := renderComposeFiles(t, tc.files, tc.envs...)
			if _, ok := cfg.Services[tc.service]; !ok {
				t.Fatalf("rendered compose has no %q service", tc.service)
			}
		})
	}
}

// The GHCR mode of docker-compose.yml: ARTEX_IMAGE switches artex from the
// local build to the published image.
func ghcrImageEnvs() []string {
	return []string{
		"ARTEX_IMAGE=ghcr.io/baarai/artex:0.0.0-test",
	}
}

// With ARTEX_IMAGE set, artex must render the published image and no runner,
// worker or egress-proxy service may reappear.
func TestComposePrebuiltImageMode(t *testing.T) {
	cfg := renderComposeFiles(t, []string{"../docker-compose.yml"}, ghcrImageEnvs()...)
	svc, ok := cfg.Services["artex"]
	if !ok {
		t.Fatalf("rendered compose has no artex service")
	}
	if !strings.HasPrefix(svc.Image, "ghcr.io/baarai/artex:") {
		t.Errorf("artex image = %q, want a ghcr.io/baarai/artex image", svc.Image)
	}
	for _, gone := range []string{"artex-runner", "artex-worker", "artex-egress-proxy"} {
		if _, ok := cfg.Services[gone]; ok {
			t.Fatalf("rendered compose must not define %s", gone)
		}
	}
}

// Without the variables, the same file must still render the local images.
func TestComposeLocalImageMode(t *testing.T) {
	cfg := renderComposeFiles(t, []string{"../docker-compose.yml"})
	if got, want := cfg.Services["artex"].Image, "artex:local"; got != want {
		t.Errorf("service artex image = %q, want %q", got, want)
	}
}

// A stale ARTEX_DOCKER_SOCK in .env must not bring the host socket mount back:
// the single-container deployment never mounts the engine socket.
func TestComposeIgnoresDockerSockOverride(t *testing.T) {
	const sock = "/run/user/1000/podman/podman.sock"
	cfg := composeRendered(t, "ARTEX_DOCKER_SOCK="+sock)
	assertNoEngineSocket(t, cfg)
	for name, svc := range cfg.Services {
		for k, v := range svc.Environment {
			if strings.Contains(k, "DOCKER_SOCK") || strings.Contains(v, sock) {
				t.Fatalf("service %s carries engine socket setting %s=%s", name, k, v)
			}
		}
	}
}

func TestComposeCostBudgetEnvForwarding(t *testing.T) {
	wantVars := []string{
		"ARTEX_TASK_BUDGET_COST",
		"ARTEX_TASK_BUDGET_USD",
		"ARTEX_INTENT_BUDGET_COST",
		"ARTEX_INTENT_BUDGET_USD",
		"ARTEX_BUDGET_CACHE_FACTOR",
	}
	for _, file := range []string{"docker-compose.yml"} {
		raw, err := os.ReadFile("../" + file)
		if err != nil {
			t.Fatal(err)
		}
		var project struct {
			Services map[string]struct{ Environment map[string]string }
		}
		if err := yaml.Unmarshal(raw, &project); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		env := project.Services["artex"].Environment
		for _, k := range wantVars {
			want := "${" + k + ":-}"
			if got := env[k]; got != want {
				t.Errorf("%s: artex environment %s = %q, want %q", file, k, got, want)
			}
		}
	}
}

func TestComposeCDPHarvestEnvForwarding(t *testing.T) {
	for _, file := range []string{"docker-compose.yml"} {
		raw, err := os.ReadFile("../" + file)
		if err != nil {
			t.Fatal(err)
		}
		var project struct {
			Services map[string]struct{ Environment map[string]string }
		}
		if err := yaml.Unmarshal(raw, &project); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if got, want := project.Services["artex"].Environment["ARTEX_CDP_HARVEST"], "${ARTEX_CDP_HARVEST:-}"; got != want {
			t.Errorf("%s: artex environment ARTEX_CDP_HARVEST = %q, want %q", file, got, want)
		}
	}
}

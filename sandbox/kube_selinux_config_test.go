package sandbox

import (
	"os"
	"strings"
	"testing"
)

// badSELinuxLevels are ARTEX_KUBE_SELINUX_LEVEL values the runner must refuse.
var badSELinuxLevels = []string{
	"s0:c900,c900", "s0:c0,c0", "s0:c1023,c1023", // the same category twice
	"s0:c1024,c1", "s0:c1,c1024", "s0:c9999,c1", // beyond c1023
	"s0:c01,c2", "s0:c1,c007", // leading zeros
	"s0", "s0:", "s0:c1", "s0:c1,", "s0:,c1", "s0:c1,c2,c3", "s0:c1.c5", "s0:c-1,c2",
	"s1:c1,c2", "s0-s0:c1,c2", "S0:C1,C2", "s0:c1;c2", "s0: c1,c2", "s0:c1, c2",
	" s0:c1,c2", "s0:c1,c2 ", "s0:c1,c2\n", "\ns0:c1,c2",
	// Values that break quoting in policy templates.
	"s0:c1,c2' || true || '", "s0:c1,c2'", `s0:c1,c2\`, "s0:c1,c2\" || true || \"",
}

// goodSELinuxLevels are the nearest values the runner must accept.
var goodSELinuxLevels = []string{"s0:c0,c1", "s0:c1023,c0", "s0:c900,c901", "s0:c99,c100"}

// TestKubeConfigSELinuxLevel checks that the runner accepts only valid MCS
// levels. It trims the environment like every ARTEX_KUBE_ variable, so
// surrounding whitespace alone is not an error there.
func TestKubeConfigSELinuxLevel(t *testing.T) {
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "ARTEX_") {
			t.Setenv(k, "")
		}
	}
	for _, level := range badSELinuxLevels {
		t.Setenv("ARTEX_KUBE_SELINUX_LEVEL", level)
		cfg, err := KubeConfigFromEnv()
		if trimmed := strings.TrimSpace(level); trimmed != level {
			t.Setenv("ARTEX_KUBE_SELINUX_LEVEL", trimmed)
			want, wantErr := KubeConfigFromEnv()
			if (err == nil) != (wantErr == nil) || cfg.SELinuxLevel != want.SELinuxLevel {
				t.Errorf("%q: level %q, error %v; trimmed: level %q, error %v", level, cfg.SELinuxLevel, err, want.SELinuxLevel, wantErr)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "ARTEX_KUBE_SELINUX_LEVEL") {
			t.Errorf("%q: error %v, want one about ARTEX_KUBE_SELINUX_LEVEL", level, err)
		}
	}
	for _, level := range append([]string{""}, goodSELinuxLevels...) {
		t.Setenv("ARTEX_KUBE_SELINUX_LEVEL", level)
		if cfg, err := KubeConfigFromEnv(); err != nil || cfg.SELinuxLevel != level {
			t.Errorf("%q: level %q, error %v", level, cfg.SELinuxLevel, err)
		}
	}
}

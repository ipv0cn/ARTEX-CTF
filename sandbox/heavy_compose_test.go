package sandbox

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestComposeHeavyMemoryAndConcurrencyWiring(t *testing.T) {
	for _, file := range []string{"docker-compose.yml"} {
		t.Run(file, func(t *testing.T) {
			raw, err := os.ReadFile("../" + file)
			if err != nil {
				t.Fatal(err)
			}
			var project struct {
				Services map[string]struct {
					Environment map[string]string `yaml:"environment"`
				}
			}
			if err := yaml.Unmarshal(raw, &project); err != nil {
				t.Fatal(err)
			}
			// Worker-container memory limits belong to the removed runner and
			// must not linger on any service in single-container mode.
			for name, svc := range project.Services {
				for _, k := range []string{"ARTEX_WORKER_HEAVY_MEMORY_MIB", "ARTEX_MCP_MEMORY_BUDGET_MIB"} {
					if got, present := svc.Environment[k]; present {
						t.Errorf("service %s unexpectedly receives runner setting %s = %q", name, k, got)
					}
				}
			}
			if got := project.Services["artex"].Environment["ARTEX_HEAVY_TASK_CONCURRENCY"]; got != "${ARTEX_HEAVY_TASK_CONCURRENCY:-}" {
				t.Errorf("panel ARTEX_HEAVY_TASK_CONCURRENCY = %q", got)
			}
		})
	}
}

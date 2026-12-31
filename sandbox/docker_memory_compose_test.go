package sandbox

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestComposeDockerMemoryObserveEnv(t *testing.T) {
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
			for name, svc := range project.Services {
				if got, present := svc.Environment[EnvDockerMemoryObserve]; present {
					t.Errorf("service %s unexpectedly receives %s = %q in single-container mode", name, EnvDockerMemoryObserve, got)
				}
			}
		})
	}
}

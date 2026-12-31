package agent

import (
	"strings"
	"testing"
)

func TestArtifactSpecKeepsHostPath(t *testing.T) {
	got := artifactSpec("/app/data/tasks/t1/main")
	if !strings.Contains(got, "/app/data/tasks/t1/main") {
		t.Fatalf("artifactSpec = %q, want the host work dir", got)
	}
	if strings.Contains(got, "container path") {
		t.Fatalf("artifactSpec claims a container path in local mode: %q", got)
	}
}

func TestWorkerArtifactSpecKeepsHostPath(t *testing.T) {
	got := workerArtifactSpec("/app/data/tasks/t1/i10")
	if !strings.Contains(got, "/app/data/tasks/t1/i10") {
		t.Fatalf("workerArtifactSpec = %q, want the host work dir", got)
	}
	if strings.Contains(got, "container path") {
		t.Fatalf("workerArtifactSpec claims a container path in local mode: %q", got)
	}
}

package agent

import (
	"testing"

	"github.com/Autumn-27/artex/db"
)

// findingNodes returns the task's finding nodes with their findings-table ids
// populated, as report_finding duplicate handling needs them.
func findingNodes(t *testing.T, ts *ToolSet) []*db.Node {
	t.Helper()
	nodes, err := ts.ts.ListByKindWithSources(db.KindFinding, 50)
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.ts.PopulateFindingTrafficIDs(nodes); err != nil {
		t.Fatal(err)
	}
	return nodes
}

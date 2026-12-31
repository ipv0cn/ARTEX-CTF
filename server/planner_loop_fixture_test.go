package server

import (
	"context"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// runPlannerLoop starts the planner loop of task and stops it when the test ends.
func (f *targetScopeFixture) runPlannerLoop(t *testing.T, task *Task) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.e.plannerLoop(ctx, task)
	}()
	t.Cleanup(func() {
		stop()
		<-done
	})
}

// newTaskWithMetGoal creates a task whose only goal is already met, the state
// prove_goal leaves behind when it closes the last goal of a task.
func (f *targetScopeFixture) newTaskWithMetGoal(t *testing.T, opts db.TaskCreateOptions) *Task {
	t.Helper()
	created, err := f.m.CreateTaskWithOptions("planner loop probe", "probe goal", opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.m.DeleteTask(created.ID, DeleteTaskOptions{}) })
	task, ok := f.m.Task(created.ID)
	if !ok {
		t.Fatal("task not found after creation")
	}
	goal, err := task.Store.AddGoal(map[string]any{"summary": "probe goal"}, "seed")
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Store.SetNodeState(goal, "met"); err != nil {
		t.Fatal(err)
	}
	return task
}

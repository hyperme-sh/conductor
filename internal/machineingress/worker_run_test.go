package machineingress

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestWorkerRunReconciliation(t *testing.T) {
	for _, kind := range []string{"browser", "coding"} {
		t.Run(kind, func(t *testing.T) {
			r := WorkerRun{Kind: kind, WorkerScope: WorkerScope{Binding: submission().Binding, Project: "project", Grant: uuid.NewString(), Task: uuid.NewString(), Delivery: uuid.NewString(), Generation: 1}}
			if kind == "coding" {
				r.Repository = "fixture/repo"
				r.Issue = 7
				r.Base = strings.Repeat("a", 40)
			} else {
				r.SessionID = uuid.NewString()
				r.Origin = "https://fixture.example"
			}
			source := uuid.NewString()
			view := WorkerGrantView{WorkerScope: r.WorkerScope, State: "active", SourceTask: source, Workspace: "/fixture", Expires: time.Now().Add(8 * time.Second).UnixMilli(), Coding: &CodingGrant{Issue: 7, MaxTokens: 100}}
			check := func(ctx context.Context, q WorkerGrantRequest) (WorkerGrantView, error) { return view, nil }
			commits := map[string]WorkerProgress{}
			writes := 0
			broker := func(ctx context.Context, cmd string, s workerStep) (WorkerProgress, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("missing deadline")
				}
				if cmd == "lookup" {
					if got, ok := commits[s.Key]; ok {
						return got, nil
					}
					return WorkerProgress{Key: s.Key, Task: source, State: "absent"}, nil
				}
				writes++
				p := WorkerProgress{Key: s.Key, Task: source, State: "committed", Checkpoint: uuid.NewString()}
				if kind == "coding" {
					p.Revision = r.Base
					if s.Repository.Action != "checkout" {
						p.Revision = strings.Repeat("b", 40)
					}
					if s.Repository.Action == "create_draft_pr" || s.Repository.Action == "read_ci" {
						p.Draft = 17
						p.CI = "pending"
					}
				} else if s.Browser.Action == "read_text" {
					p.Artifact = uuid.NewString()
				}
				commits[s.Key] = p
				if writes == 2 {
					return WorkerProgress{}, refused
				}
				return p, nil
			}
			ctx := context.Background()
			if prior, err := r.run(ctx, check, broker); err == nil || prior.Checkpoint == "" {
				t.Fatal("lost progress on uncertain submission")
			}
			got, err := r.run(ctx, check, broker)
			if err != nil || writes != len(r.steps()) || got.Task != source {
				t.Fatalf("reconciliation failed %v %d", err, writes)
			}
			if again, err := r.run(ctx, check, broker); err != nil || again != got || writes != len(r.steps()) {
				t.Fatal("duplicate submission")
			}
			for _, change := range []func(){func() { view.State = "paused" }, func() { view.Generation++ }, func() { view.Project = "other" }, func() { view.Expires = 0 }} {
				saved := view
				change()
				if _, err := r.run(ctx, check, broker); err == nil {
					t.Fatal("stale scope admitted")
				}
				view = saved
			}
		})
	}
}

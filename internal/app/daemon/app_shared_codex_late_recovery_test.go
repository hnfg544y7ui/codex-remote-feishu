package daemon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kxn/codex-remote-feishu/internal/app/sharedcodex"
)

type checkingOwner struct {
	*ownerStub
	check  func(int)
	probes int
}

func (o *checkingOwner) Status(ctx context.Context) (sharedcodex.Status, error) {
	o.probes++
	o.check(o.probes)
	return o.ownerStub.Status(ctx)
}

func TestSharedCodexLateRecoveryRevalidatesHostAndOriginalBinding(t *testing.T) {
	for _, scenario := range []string{"late", "busy", "generation", "version", "retarget", "unloaded", "unhealthy", "deadline"} {
		t.Run(scenario, func(t *testing.T) {
			a, owner, tx := sharedRecoveryFixture(t)
			owner.status.Generation++
			owner.status.Version = tx.TargetVersion
			expected := owner.status
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			probe := &checkingOwner{ownerStub: owner}
			probe.check = func(n int) {
				if a.codexUpgradeRuntime.Active != tx {
					t.Fatal("transaction released before confirmation")
				}
				if n == 1 {
					if scenario == "deadline" {
						cancel()
						return
					}
					replaceSharedClient(a, true)
					return
				}
				switch scenario {
				case "busy":
					owner.status.Busy = true
				case "generation":
					owner.status.Generation++
				case "version":
					owner.status.Version = tx.CurrentVersion
				case "unhealthy":
					owner.status.State = "failed"
				case "retarget":
					a.service.Surface("surface-1").SelectedThreadID = "other"
				case "unloaded":
					a.service.Instance("new-wrapper").Threads["thread-1"].Loaded = false
				}
			}
			err := a.waitForSharedCodexRebind(ctx, probe, tx, expected, true, 15*time.Millisecond)
			if scenario == "deadline" {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("lost cancellation: %v", err)
				}
				return
			}
			if probe.probes != 2 || (err == nil) != (scenario == "late") {
				t.Fatalf("probes=%d result=%v", probe.probes, err)
			}
		})
	}
}

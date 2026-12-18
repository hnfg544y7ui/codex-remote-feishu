package daemon

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/kxn/codex-remote-feishu/internal/app/daemon/codexupgraderuntime"
	"github.com/kxn/codex-remote-feishu/internal/app/sharedcodex"
)

func (a *App) sharedCodexRecoveryTargetsLocked() map[string]codexupgraderuntime.SharedClientTarget {
	targets := map[string]codexupgraderuntime.SharedClientTarget{}
	for _, surface := range a.service.Surfaces() {
		if surface == nil {
			continue
		}
		inst := a.service.Instance(surface.AttachedInstanceID)
		if inst == nil || !inst.Online || !a.codexUpgradeAffectsInstanceLocked(inst) {
			continue
		}
		target := codexupgraderuntime.SharedClientTarget{
			InstanceID: inst.InstanceID, ThreadID: surface.SelectedThreadID, WorkspaceKey: inst.WorkspaceKey,
		}
		if inst.CodexConnectionContract != nil {
			target.ContractID = inst.CodexConnectionContract.ConnectionContractID
		}
		targets[surface.SurfaceSessionID] = target
	}
	return targets
}

// Headless retries can outlive the first client wait. Only a healthy, unchanged
// owner can extend it. Never repeat the upgrade or restart an old wrapper.
func (a *App) waitForSharedCodexRebind(ctx context.Context, owner sharedcodex.Maintenance, tx *codexupgraderuntime.Transaction, expected sharedcodex.Status, replaced bool, interval time.Duration) error {
	for attempt := 1; ; attempt++ {
		window, cancel := context.WithTimeout(ctx, interval)
		err := a.waitSharedCodexClients(window, tx, replaced)
		cancel()
		if ctx.Err() != nil {
			return fmt.Errorf("等待原会话的新共享客户端恢复超时：%w", ctx.Err())
		}
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if err == nil && attempt == 1 {
			return nil
		}
		// Probe outside the daemon lock. A late client may have reattached
		// to a different backend since the maintenance response.
		status, probeErr := owner.Status(ctx)
		if probeErr != nil {
			return fmt.Errorf("复核共享后端状态失败：%w", probeErr)
		}
		if status.State != "running" || status.Busy || status.Problem != "" ||
			status.Generation != expected.Generation || status.Version != expected.Version || status.Endpoint != expected.Endpoint {
			return fmt.Errorf("等待原会话期间共享后端状态或运行代次发生变化")
		}
		if err == nil {
			a.mu.Lock()
			ready, checkErr := a.sharedCodexClientsReadyLocked(tx, replaced)
			a.mu.Unlock()
			if checkErr != nil {
				return checkErr
			}
			if !ready {
				return fmt.Errorf("复核共享后端期间原会话连接已变化")
			}
			return nil
		}
		log.Printf("shared Codex recovery waiting for client: tx=%s generation=%d window=%d", tx.ID, expected.Generation, attempt)
	}
}

func (a *App) waitSharedCodexClients(ctx context.Context, tx *codexupgraderuntime.Transaction, replaced bool) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		a.mu.Lock()
		ready, err := a.sharedCodexClientsReadyLocked(tx, replaced)
		a.mu.Unlock()
		if err != nil || ready {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("等待原会话的新共享客户端恢复超时：%w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func (a *App) sharedCodexClientsReadyLocked(tx *codexupgraderuntime.Transaction, replaced bool) (bool, error) {
	for surfaceID, target := range tx.SharedTargets {
		surface := a.service.Surface(surfaceID)
		if surface == nil {
			return false, fmt.Errorf("共享客户端恢复时原会话记录已消失：%s", surfaceID)
		}
		// ApplyInstanceDisconnected clears selection and claims before the
		// existing resume pipeline installs PendingHeadless and the replacement
		// binding. An empty route is neither a retarget nor proof of recovery.
		if surface.PendingHeadless != nil {
			pending := surface.PendingHeadless
			if pending.ThreadID != "" && pending.ThreadID != target.ThreadID {
				return false, fmt.Errorf("共享客户端正在恢复不同的会话：%s", surfaceID)
			}
			return false, nil
		}
		if surface.SelectedThreadID == "" && target.ThreadID != "" {
			return false, nil
		}
		if surface.SelectedThreadID != target.ThreadID {
			return false, fmt.Errorf("共享客户端恢复时会话绑定发生变化：%s", surfaceID)
		}
		inst := a.service.Instance(surface.AttachedInstanceID)
		if inst == nil || !inst.Online || (replaced && inst.InstanceID == target.InstanceID) {
			return false, nil
		}
		if !a.codexUpgradeAffectsInstanceLocked(inst) || strings.TrimSpace(inst.WorkspaceKey) != strings.TrimSpace(target.WorkspaceKey) {
			return false, fmt.Errorf("共享客户端恢复到了不同的工作区或后端：%s", surfaceID)
		}
		if target.ContractID != "" && inst.CodexConnectionContract == nil {
			return false, nil
		}
		if target.ContractID != "" && inst.CodexConnectionContract.ConnectionContractID != target.ContractID {
			return false, fmt.Errorf("共享客户端恢复时连接配置不匹配：%s", surfaceID)
		}
		if target.ThreadID != "" {
			thread := inst.Threads[target.ThreadID]
			if thread == nil || !thread.Loaded {
				return false, nil
			}
		}
	}
	return true, nil
}

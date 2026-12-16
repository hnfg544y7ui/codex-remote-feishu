package orchestrator

import (
	"testing"
	"time"

	"github.com/kxn/codex-remote-feishu/internal/core/agentproto"
	"github.com/kxn/codex-remote-feishu/internal/core/control"
)

func TestAutoOutputThroughQueue(t *testing.T) {
	now := time.Now().UTC()
	s := newServiceForTest(&now)
	surf := setupQueuedSurface(t, s, "feishu:bot:user:ou_test")
	result := s.ApplySurfaceAction(control.Action{Kind: control.ActionTextMessage, SurfaceSessionID: surf.SurfaceSessionID, ChatID: surf.ChatID, ActorUserID: surf.ActorUserID, MessageID: "om_1", Text: "编译最新版本的 APK"})
	cmd := findPromptSendCommand(result)
	if cmd == nil || len(cmd.Prompt.Inputs) != 2 || cmd.Prompt.Inputs[1].Text != control.FeishuAutoOutputPrompt {
		for _, e := range result {
			t.Logf("%v %+v", e.Kind, e.Notice)
		}
		t.Fatalf("missing delivery instruction: %+v", cmd)
	}
	s.ApplyAgentEvent("inst-1", agentproto.Event{Kind: agentproto.EventTurnStarted, ThreadID: "thread-1", TurnID: "turn-1", Initiator: agentproto.Initiator{Kind: agentproto.InitiatorUnknown}})
	start := now
	now = now.Add(time.Minute)
	events := completeRemoteTurnWithFinalText(t, s, "turn-1", "completed", "", "发附件：[test.apk](/data/dl/droid/outputs/test.apk)", nil)
	for _, e := range events {
		if e.Block != nil && e.Block.Final {
			if !e.OutputTurnStartedAt.Equal(start) || e.SourceMessageID != "om_1" {
				t.Fatalf("lost origin %q or start %v", e.SourceMessageID, e.OutputTurnStartedAt)
			}
			return
		}
	}
	t.Fatal("missing final block")
}

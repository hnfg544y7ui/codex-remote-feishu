package daemon

import (
	"context"
	"github.com/kxn/codex-remote-feishu/internal/adapter/feishu"
	"github.com/kxn/codex-remote-feishu/internal/core/state"
	"os"
	"path/filepath"
	"testing"
	"time"

	previewpkg "github.com/kxn/codex-remote-feishu/internal/adapter/feishu/preview"
	"github.com/kxn/codex-remote-feishu/internal/core/control"
	"github.com/kxn/codex-remote-feishu/internal/core/eventcontract"
	"github.com/kxn/codex-remote-feishu/internal/core/render"
)

func TestRequestedOutputFileModeRequiresOriginAndFinalTurn(t *testing.T) {
	event := eventcontract.Event{SurfaceSessionID: "feishu:bot:topic:oc_chat~om_root",
		SourceMessageID: "om_source", SourceMessagePreview: "发附件：生成测试文件",
		Block: &render.Block{Final: true, TurnID: "turn-1"}}
	if got := requestedOutputFileMode(event); got != control.FeishuOutputAttachment {
		t.Fatalf("explicit user request was ignored: %v", got)
	}
	event.SourceMessagePreview = "编译最新版本"
	if requestedOutputFileMode(event) != 0 {
		t.Fatal("unbound reply should not send attachments")
	}
	event.OutputTurnStartedAt = time.Now()
	if requestedOutputFileMode(event) != control.FeishuOutputAutomatic {
		t.Fatal("ordinary user turn did not enable automatic delivery")
	}
	event.SurfaceSessionID = "feishu:bot:chat:oc_chat"
	if requestedOutputFileMode(event) != 0 {
		t.Fatal("automatic delivery enabled at room level")
	}
	event.SurfaceSessionID = "feishu:bot:user:ou_user"
	if requestedOutputFileMode(event) != control.FeishuOutputAutomatic {
		t.Fatal("missing DM delivery")
	}
	event.Block.Final = false
	if requestedOutputFileMode(event) != 0 {
		t.Fatal("intermediate reply enabled attachments")
	}
	event.Block.Final = true
	event.SourceMessageID = ""
	if got := requestedOutputFileMode(event); got != 0 {
		t.Fatalf("output without a source message enabled attachment delivery: %v", got)
	}
}

func TestAutoOutputTopicDelivery(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "outputs"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "outputs", "sample.apk")
	if err := os.WriteFile(file, []byte("checked bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	app := newRestoreHintTestApp(t.TempDir())
	id, _ := topicAppCreatedEvents(t, app, "om_root")
	if err := app.recordTopicDeliveryLocked(id, []feishu.Operation{{SurfaceSessionID: id, MessageID: "om_welcome", FeishuTopicID: "omt_native", FeishuTopicRootMessageID: "om_root"}}); err != nil {
		t.Fatal(err)
	}
	app.service.UpsertInstance(&state.InstanceRecord{InstanceID: "inst", Online: true, WorkspaceRoot: root, Threads: map[string]*state.ThreadRecord{"thread": {ThreadID: "thread", CWD: root}}})
	g := newMessageIDAssigningFileGateway()
	app.gateway = g
	app.SetFinalBlockPreviewer(previewpkg.NewDriveMarkdownPreviewer(nil, previewpkg.MarkdownPreviewConfig{ProcessCWD: root, CacheDir: t.TempDir()}))
	g.sendFn = func(_ context.Context, req feishu.IMFileSendRequest) (feishu.IMFileSendResult, error) {
		data, err := os.ReadFile(req.Path)
		if err != nil || string(data) != "checked bytes" || req.SurfaceSessionID != id || req.GatewayID != "app-1" || req.ChatID != "oc_room" || req.DeliveryID == "" {
			t.Errorf("wrong file or route: %+v %v", req, err)
		}
		return feishu.IMFileSendResult{MessageID: "om_file"}, nil
	}
	event := eventcontract.Event{Kind: eventcontract.KindBlockCommitted, SurfaceSessionID: id, SourceMessageID: "om_input", SourceMessagePreview: "编译最新 APK", OutputTurnStartedAt: time.Now().Add(-time.Minute), Block: &render.Block{Kind: render.BlockAssistantMarkdown, InstanceID: "inst", ThreadID: "thread", TurnID: "turn", ItemID: "item", Text: "发附件：[sample.apk](" + filepath.ToSlash(file) + ")", Final: true}}
	for range 2 {
		if err := app.deliverUIEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	if len(g.snapshotSendCalls()) != 1 || app.lookupTopicMessageSurface("app-1", "om_file", "oc_room") != id {
		t.Fatal("missing, duplicate or misrouted file receipt")
	}
}

func TestOutputRetryPageOpensPicker(t *testing.T) {
	e := outputRetryPage("feishu:bot:topic:oc_chat~om_root", "demo.zip").Normalized()
	if e.PageView == nil || !e.PageView.Interactive || len(e.PageView.RelatedButtons) != 1 {
		t.Fatalf("missing retry action: %+v", e.PageView)
	}
	b := e.PageView.RelatedButtons[0]
	if b.CommandText != "/sendfile" || b.Disabled || len(b.CallbackValue) == 0 {
		t.Fatalf("invalid retry button: %+v", b)
	}
}

func TestOutputAttachmentDeliveryIDIsStablePerVersionAndScope(t *testing.T) {
	event := eventcontract.Event{SurfaceSessionID: "feishu:bot:topic:oc_chat~om_root",
		SourceMessageID: "om_source", Block: &render.Block{Final: true, TurnID: "turn-1"}}
	file := previewpkg.OutputAttachment{Path: "/workspace/outputs/报告.md", Data: []byte("first")}
	first := outputAttachmentDeliveryID(event, file)
	var history outputDeliveryHistory
	if !history.reserve(first) || history.reserve(first) {
		t.Fatal("duplicate final block attempted a second upload")
	}
	if first != outputAttachmentDeliveryID(event, file) || len(first) > 50 {
		t.Fatalf("delivery id was not safe for replay: %q", first)
	}
	file.Data = []byte("second")
	second := outputAttachmentDeliveryID(event, file)
	event.SurfaceSessionID = "feishu:bot:topic:oc_chat~om_other"
	if first == second || second == outputAttachmentDeliveryID(event, file) {
		t.Fatal("delivery id conflated different file versions or topics")
	}
}

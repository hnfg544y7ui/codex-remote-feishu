package daemon

import (
	"testing"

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
	event.SourceMessageID = ""
	if got := requestedOutputFileMode(event); got != 0 {
		t.Fatalf("output without a source message enabled attachment delivery: %v", got)
	}
}

func TestOutputAttachmentDeliveryIDIsStablePerVersionAndScope(t *testing.T) {
	event := eventcontract.Event{SurfaceSessionID: "feishu:bot:topic:oc_chat~om_root",
		SourceMessageID: "om_source", Block: &render.Block{Final: true, TurnID: "turn-1"}}
	file := previewpkg.OutputAttachment{Path: "/workspace/outputs/报告.md", Data: []byte("first")}
	first := outputAttachmentDeliveryID(event, file)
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

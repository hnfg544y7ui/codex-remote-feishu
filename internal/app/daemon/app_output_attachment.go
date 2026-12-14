package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/kxn/codex-remote-feishu/internal/adapter/feishu"
	previewpkg "github.com/kxn/codex-remote-feishu/internal/adapter/feishu/preview"
	"github.com/kxn/codex-remote-feishu/internal/core/control"
	"github.com/kxn/codex-remote-feishu/internal/core/eventcontract"
	"github.com/kxn/codex-remote-feishu/internal/feishuidentity"
)

func requestedOutputFileMode(event eventcontract.Event) control.FeishuOutputDelivery {
	source, ok := feishuidentity.ParseSurfaceRef(event.SurfaceSessionID)
	if !ok || source.Platform != feishuidentity.PlatformFeishu || event.SourceMessageID == "" ||
		event.Block == nil || !event.Block.Final || event.Block.TurnID == "" {
		return 0
	}
	return control.FeishuOutputDeliveryForText(event.SourceMessagePreview)
}

func (a *App) sendOutputAttachmentsLocked(ctx context.Context, event eventcontract.Event, gatewayID, chatID, actorID string, files []previewpkg.OutputAttachment, appLocked bool) {
	sender, available := a.gateway.(feishu.IMFileSender)
	for _, file := range files {
		if appLocked {
			a.mu.Unlock()
		}
		name := filepath.Base(file.Path)
		var err error
		if available {
			request := feishu.IMFileSendRequest{
				GatewayID: gatewayID, SurfaceSessionID: event.SurfaceSessionID, ChatID: chatID, ActorUserID: actorID,
				DeliveryID: outputAttachmentDeliveryID(event, file),
			}
			err = a.sendOutputAttachment(ctx, sender, request, file)
		} else {
			err = fmt.Errorf("Feishu file sender unavailable")
		}
		if appLocked {
			a.mu.Lock()
		}
		if err == nil {
			continue
		}
		log.Printf("output attachment failed: surface=%s turn=%s err=%v", event.SurfaceSessionID, event.Block.TurnID, err)
		failure := eventcontract.Event{
			Kind: eventcontract.KindNotice, GatewayID: gatewayID, SurfaceSessionID: event.SurfaceSessionID,
			Notice: &control.Notice{Code: "output_attachment_failed", Title: "文件发送未确认",
				Text: fmt.Sprintf("飞书未确认收到 %s。请先查看当前话题，再用 /sendfile 补发。", name), ThemeKey: "error"},
		}
		if notifyErr := a.deliverUIEventWithContextMode(ctx, failure, appLocked); notifyErr != nil {
			log.Printf("output attachment failure notice failed: surface=%s err=%v", event.SurfaceSessionID, notifyErr)
		}
	}
}

func (a *App) sendOutputAttachment(ctx context.Context, sender feishu.IMFileSender, request feishu.IMFileSendRequest, file previewpkg.OutputAttachment) error {
	a.mu.Lock()
	ref, valid := feishuidentity.ParseSurfaceRef(request.SurfaceSessionID)
	topic := a.topicSurfaceLocked(request.SurfaceSessionID)
	allowed := valid && !a.shuttingDown && (!ref.IsTopic() || topic != nil && !topic.FeishuTopicClosed && topic.FeishuTopicID != "")
	a.mu.Unlock()
	if !allowed {
		return fmt.Errorf("Feishu topic is closed or unavailable")
	}
	directory, err := os.MkdirTemp("", "codex-remote-output-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(directory)
	request.Path = filepath.Join(directory, filepath.Base(file.Path))
	if err := os.WriteFile(request.Path, file.Data, 0o600); err != nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, sendIMFileCommandTimeout)
	defer cancel()
	result, err := sender.SendIMFile(sendCtx, request)
	if err != nil {
		return err
	}
	if strings.TrimSpace(result.MessageID) == "" {
		return fmt.Errorf("Feishu did not return a file message receipt")
	}
	if err := a.recordTopicMediaDelivery(request.SurfaceSessionID, result.MessageID); err != nil {
		return err
	}
	log.Printf("output attachment sent: surface=%s message=%s bytes=%d", request.SurfaceSessionID, result.MessageID, len(file.Data))
	return nil
}

func outputAttachmentDeliveryID(event eventcontract.Event, file previewpkg.OutputAttachment) string {
	hash := sha256.New()
	_, _ = fmt.Fprintf(hash, "output-file\x00%s\x00%s\x00%s\x00%s\x00", event.SurfaceSessionID, event.SourceMessageID, event.Block.TurnID, file.Path)
	_, _ = hash.Write(file.Data)
	return hex.EncodeToString(hash.Sum(nil)[:16])
}

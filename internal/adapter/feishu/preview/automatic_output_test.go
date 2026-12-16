package preview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kxn/codex-remote-feishu/internal/core/control"
)

func TestAutoOutputFinalDelivery(t *testing.T) {
	root := t.TempDir()
	start := time.Now().Add(-time.Minute)
	file := writePreviewFile(t, filepath.Join(root, "outputs", "door ble", "door-ble-1.1.5.apk"), "sample APK")
	link := "[door-ble-1.1.5.apk](" + filepath.ToSlash(file) + ")"
	cite := outputFileCitation(file)
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"normal", "已经完成。", 0},
		{"reference", "参考 " + link, 0},
		{"literal", "~~~\n发附件：" + link + "\n~~~", 0},
		{"inline", "\x60" + cite + "\x60", 0},
		{"quoted", "> 发附件：" + link, 0},
		{"marked", "最新版已生成。\n\n发附件：" + link, 1},
		{"citation", cite, 1},
		{"duplicate", "发附件：" + link + "\n" + cite, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := citationPreviewRequest(root, tc.body)
			req.OutputFileMode = control.FeishuOutputAutomatic
			req.OutputTurnStartedAt = start
			p := NewDriveMarkdownPreviewer(nil, MarkdownPreviewConfig{ProcessCWD: root, CacheDir: t.TempDir()})
			web := &fakeWebPreviewPublisher{baseURL: "https://preview.example/g/demo/"}
			p.SetWebPreviewPublisher(web)
			result, err := p.RewriteFinalBlock(t.Context(), req)
			if err != nil || len(result.OutputFiles) != tc.want || strings.Contains(result.Block.Text, "未识别到") {
				t.Fatalf("attachments=%d body=%q err=%v", len(result.OutputFiles), result.Block.Text, err)
			}
			if tc.want > 0 && (len(web.issuedFor) != 0 || string(result.OutputFiles[0].Data) != "sample APK" || strings.Contains(result.Block.Text, filepath.ToSlash(root))) {
				t.Fatal("attachment used link publisher or wrong contents")
			}
		})
	}
}
func TestAutoOutputFreshRegularFilesOnly(t *testing.T) {
	root := t.TempDir()
	p := NewDriveMarkdownPreviewer(nil, MarkdownPreviewConfig{ProcessCWD: root, CacheDir: t.TempDir(), MaxFileBytes: 10})
	for _, name := range []string{"outputs/.key.txt", "outputs/.tmp/report.md", "outputs/secret.pem", "outputs/main.go", "outputs/old.apk", "outputs/large.zip", "outputs/empty.txt", "report.pdf", "outputs/link.pdf"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(root, name)
			data := "report"
			switch name {
			case "outputs/large.zip":
				data = strings.Repeat("b", 11)
			case "outputs/empty.txt":
				data = ""
			}
			writePreviewFile(t, path, data)
			if name == "outputs/link.pdf" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(writePreviewFile(t, filepath.Join(root, "outside.pdf"), "secret"), path); err != nil {
					t.Skip(err)
				}
			}
			req := citationPreviewRequest(root, outputFileCitation(path))
			req.OutputFileMode = control.FeishuOutputAutomatic
			req.OutputTurnStartedAt = time.Now().Add(-time.Minute)
			if name == "outputs/old.apk" {
				req.OutputTurnStartedAt = time.Now().Add(time.Hour)
			}
			result, err := p.RewriteFinalBlock(t.Context(), req)
			if err == nil || len(result.OutputFiles) != 0 || !strings.Contains(result.Block.Text, "/sendfile") {
				t.Fatalf("unsafe attachment %q: %v", result.Block.Text, err)
			}
		})
	}
}

package preview

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kxn/codex-remote-feishu/internal/core/control"
)

const (
	outputLinkTimeout = 5 * time.Second
	maxOutputFiles    = 3
)

// Older Codex clients sometimes express an output as "发附件：[name](path)".
// Never infer a delivery from a bare path, a normal link, or a quoted example.
func markedAttachmentLink(text string, start int, target string) bool {
	if !filepath.IsAbs(target) {
		return false
	}
	line := text[strings.LastIndexByte(text[:start], '\n')+1 : start]
	switch strings.TrimSpace(line) {
	case "发附件：", "发附件:", "附件：", "附件:":
		return true
	}
	return false
}

func sameOutputPath(a, b string) bool {
	rel, err := filepath.Rel(a, b)
	return err == nil && rel == "."
}

func automaticOutputAllowed(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if strings.HasPrefix(part, ".") || strings.Contains(part, ":") {
			return false
		}
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".apk", ".aab", ".ipa", ".zip", ".7z", ".tar", ".gz", ".pdf", ".doc", ".docx",
		".xls", ".xlsx", ".ppt", ".pptx", ".md", ".csv", ".txt", ".png", ".jpg", ".jpeg",
		".webp", ".svg", ".gif", ".mp3", ".wav", ".mp4", ".mov", ".webm", ".bin", ".hex", ".uf2":
		return true
	}
	return false
}

func (p *DriveMarkdownPreviewer) deliverRequestedOutput(
	ctx context.Context, req FinalBlockPreviewRequest, principals []previewPrincipal,
	runtime *previewRewriteRuntime, scopeKey string, rewrittenTargets map[string]string,
	citation codexOutputFileCitation, baseOffset int,
) (string, bool, []string) {
	runtime.outputReferenced = true
	name := filepath.Base(filepath.FromSlash(strings.ReplaceAll(citation.path, "\\", "/")))
	file, err := p.readOutputAttachment(citation.path, req)
	if err != nil {
		return fmt.Sprintf("文件 %s 未发送，可用 /sendfile 选择文件。", name), true, []string{err.Error()}
	}
	if req.OutputFileMode == control.FeishuOutputLinkOrAttachment {
		linkCtx, cancel := context.WithTimeout(ctx, outputLinkTimeout)
		link, changed, _ := p.rewritePreviewReferenceTarget(linkCtx, req, principals, runtime, scopeKey,
			rewrittenTargets, file.Path, baseOffset+citation.pathStart, baseOffset+citation.pathEnd)
		cancel()
		if changed {
			return "[" + strings.NewReplacer("[", "\\[", "]", "\\]").Replace(name) + "](" + link + ")", true, nil
		}
	}
	for _, queued := range runtime.outputFiles {
		if queued.Path == file.Path {
			return "", true, nil
		}
	}
	if len(runtime.outputFiles) >= maxOutputFiles {
		return fmt.Sprintf("文件 %s 未发送，超出单次附件数量，可用 /sendfile 单独发送。", name), true, nil
	}
	runtime.outputFiles = append(runtime.outputFiles, file)
	return fmt.Sprintf("文件 %s 将以飞书附件发送。", name), true, nil
}

func (p *DriveMarkdownPreviewer) readOutputAttachment(target string, req FinalBlockPreviewRequest) (OutputAttachment, error) {
	automatic := req.OutputFileMode == control.FeishuOutputAutomatic
	if automatic && (req.OutputTurnStartedAt.IsZero() || !filepath.IsAbs(target) || strings.HasPrefix(filepath.ToSlash(target), "//")) {
		return OutputAttachment{}, fmt.Errorf("missing local output or turn identity")
	}
	path, err := previewCanonicalPath(target)
	if err != nil {
		return OutputAttachment{}, fmt.Errorf("resolve requested output: %w", err)
	}
	for _, root := range previewAllowedRoots(req.ThreadCWD, req.WorkspaceRoot, "") {
		outputs, err := previewCanonicalPath(filepath.Join(root, "outputs"))
		if err != nil || !previewPathWithinRoot(outputs, root) || !previewPathWithinRoot(path, outputs) {
			continue
		}
		relative, err := filepath.Rel(outputs, path)
		if err != nil {
			return OutputAttachment{}, err
		}
		if automatic {
			// Do not turn a symlinked outputs directory into a publication root.
			if !automaticOutputAllowed(relative) || !sameOutputPath(outputs, filepath.Join(root, "outputs")) || !sameOutputPath(path, target) {
				return OutputAttachment{}, fmt.Errorf("ineligible automatic attachment")
			}
		}
		folder, err := os.OpenRoot(outputs)
		if err != nil {
			return OutputAttachment{}, err
		}
		defer folder.Close()
		before, err := folder.Stat(relative)
		if err != nil || !before.Mode().IsRegular() {
			return OutputAttachment{}, fmt.Errorf("not a regular output")
		}
		f, err := folder.Open(relative)
		if err != nil {
			return OutputAttachment{}, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > p.config.MaxFileBytes {
			return OutputAttachment{}, fmt.Errorf("requested output is not a supported regular file within the size limit")
		}
		if automatic && info.ModTime().Before(req.OutputTurnStartedAt) {
			return OutputAttachment{}, fmt.Errorf("output predates this turn")
		}
		data, err := io.ReadAll(io.LimitReader(f, p.config.MaxFileBytes+1))
		if err != nil {
			return OutputAttachment{}, err
		}
		if len(data) == 0 || int64(len(data)) > p.config.MaxFileBytes {
			return OutputAttachment{}, fmt.Errorf("requested output exceeds the size limit or is empty")
		}
		after, err := f.Stat()
		if err != nil || after.Size() != int64(len(data)) || !after.ModTime().Equal(info.ModTime()) {
			return OutputAttachment{}, fmt.Errorf("output changed during delivery")
		}
		return OutputAttachment{Path: path, Data: data}, nil
	}
	return OutputAttachment{}, fmt.Errorf("requested output is outside the workspace outputs directory")
}

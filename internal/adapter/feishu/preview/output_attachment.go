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
		folder, err := os.OpenRoot(outputs)
		if err != nil {
			return OutputAttachment{}, err
		}
		defer folder.Close()
		f, err := folder.Open(relative)
		if err != nil {
			return OutputAttachment{}, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > p.config.MaxFileBytes {
			return OutputAttachment{}, fmt.Errorf("requested output is not a supported regular file within the size limit")
		}
		data, err := io.ReadAll(io.LimitReader(f, p.config.MaxFileBytes+1))
		if err != nil {
			return OutputAttachment{}, err
		}
		if len(data) == 0 || int64(len(data)) > p.config.MaxFileBytes {
			return OutputAttachment{}, fmt.Errorf("requested output exceeds the size limit or is empty")
		}
		return OutputAttachment{Path: path, Data: data}, nil
	}
	return OutputAttachment{}, fmt.Errorf("requested output is outside the workspace outputs directory")
}

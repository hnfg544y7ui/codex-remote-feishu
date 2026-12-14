package control

import "strings"

type FeishuOutputDelivery uint8

const (
	FeishuOutputLinkOrAttachment FeishuOutputDelivery = iota + 1
	FeishuOutputAttachment
)

// FeishuOutputDeliveryForText reads the user's delivery choice, never model output.
func FeishuOutputDeliveryForText(text string) FeishuOutputDelivery {
	text = strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(text, "发附件："), strings.HasPrefix(text, "发附件:"):
		return FeishuOutputAttachment
	case strings.HasPrefix(text, "交付文件："), strings.HasPrefix(text, "交付文件:"):
		return FeishuOutputLinkOrAttachment
	default:
		return 0
	}
}

const FeishuOutputDeliveryPrompt = `

飞书文件交付：将本次要交付的文件写入工作区的 outputs/，然后在最终回复中用单独一行 :codex-file-citation{path="绝对路径" purpose="output"} 标明每份文件。路径用 JSON 字符串转义，每行一个文件，标记写在代码块和链接之外。若文件已经生成，将该文件复制到 outputs/ 后再标记。飞书 Remote 会处理实际发送及回执。`

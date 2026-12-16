package control

import "strings"

type FeishuOutputDelivery uint8

const (
	FeishuOutputLinkOrAttachment FeishuOutputDelivery = iota + 1
	FeishuOutputAttachment
	FeishuOutputAutomatic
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

const FeishuAutoOutputPrompt = "飞书交付规则（仅适用于本轮需要交付成品文件时）：将本轮新生成或更新且适合发给当前聊天的成品放在工作区 outputs/ 下，最终回答用单独一行 :codex-file-citation{path=\"绝对路径\" purpose=\"output\"} 标记每个成品，路径使用 JSON 转义。Remote 会发送附件。不要标记源码、凭据、临时文件、参考资料或用户不希望发送的文件。普通问答忽略此规则。"

const FeishuOutputDeliveryPrompt = `

飞书文件交付：将本次要交付的文件写入工作区的 outputs/，然后在最终回复中用单独一行 :codex-file-citation{path="绝对路径" purpose="output"} 标明每份文件。路径用 JSON 字符串转义，每行一个文件，标记写在代码块和链接之外。若文件已经生成，将该文件复制到 outputs/ 后再标记。飞书 Remote 会处理实际发送及回执。`

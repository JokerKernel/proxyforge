package system

import (
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
)

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

const (
	ansiReset       = "\x1b[0m"
	ansiBold        = "\x1b[1m"
	ansiBoldOrange  = "\x1b[1;38;5;208m"
	ansiOrange      = "\x1b[38;5;208m"
	ansiBoldGreen   = "\x1b[1;32m"
	ansiBoldYellow  = "\x1b[1;33m"
	ansiBoldRed     = "\x1b[1;31m"
	ansiDim         = "\x1b[2m"
	ansiYellow      = "\x1b[33m"
	ansiBlue        = "\x1b[34m"
	ansiBoldBlue    = "\x1b[1;34m"
	ansiWhite       = "\x1b[37m"
	ansiMagenta     = "\x1b[35m"
	ansiBrightBlack = "\x1b[90m"
)

// Exported style values let interactive screens render text matching the
// shared terminal palette without duplicating escape sequences.
const (
	StyleBold       = ansiBold
	StyleDim        = ansiDim
	StyleGray       = ansiBrightBlack
	StyleYellow     = ansiYellow
	StyleBoldOrange = ansiBoldOrange
	StyleOrange     = ansiOrange
	StyleBoldBlue   = ansiBoldBlue
	StyleBoldYellow = ansiBoldYellow
	StyleBoldGreen  = ansiBoldGreen
	StyleBoldRed    = ansiBoldRed
)

type colorEnabledReporter interface {
	ColorEnabled() bool
}

// ColorEnabledFor reports whether output will render ANSI styles.
func ColorEnabledFor(output io.Writer) bool {
	if reporter, ok := output.(colorEnabledReporter); ok {
		return reporter.ColorEnabled()
	}
	return false
}

// Style wraps text with style when output renders colors; otherwise it returns
// plain text. Callers can therefore keep one rendering path for terminals and
// redirected output.
func Style(output io.Writer, style, text string) string {
	if text == "" || !ColorEnabledFor(output) {
		return text
	}
	return style + text + ansiReset
}

type colorWriter struct {
	mu          sync.Mutex
	output      io.Writer
	enabled     bool
	atLineStart bool
}

// NewTerminalColorWriter adds semantic colors only when output is a terminal.
// PROXYFORGE_COLOR=always/never overrides automatic color detection, while
// NO_COLOR always disables colors unless PROXYFORGE_COLOR=always is explicit.
func NewTerminalColorWriter(output io.Writer) io.Writer {
	return NewColorWriter(output, TerminalColorEnabled(output))
}

// NewColorWriter is primarily useful when the caller already knows whether
// colors should be enabled. Disabled writers are returned unchanged.
func NewColorWriter(output io.Writer, enabled bool) io.Writer {
	if output == nil {
		output = io.Discard
	}
	if !enabled {
		return output
	}
	if existing, ok := output.(*colorWriter); ok {
		return existing
	}
	return &colorWriter{output: output, enabled: true, atLineStart: true}
}

// TerminalColorEnabled reports whether to use ANSI colors for output.
func TerminalColorEnabled(output io.Writer) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("PROXYFORGE_COLOR"))) {
	case "always", "1", "true", "yes":
		return true
	case "never", "0", "false", "no":
		return false
	}
	if _, disabled := os.LookupEnv("NO_COLOR"); disabled {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
		return false
	}
	return WriterInteractive(output)
}

// WriterInteractive reports whether a writer ultimately targets a character
// device, including when it is wrapped by the terminal color writer.
func WriterInteractive(output io.Writer) bool {
	if reporter, ok := output.(interface{ IsTerminal() bool }); ok {
		return reporter.IsTerminal()
	}
	file, ok := output.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

func (w *colorWriter) IsTerminal() bool {
	return WriterInteractive(w.output)
}

func (w *colorWriter) ColorEnabled() bool {
	return w.enabled
}

func (w *colorWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.enabled || len(p) == 0 {
		return w.output.Write(p)
	}

	text := string(p)
	var decorated strings.Builder
	for len(text) > 0 {
		end := strings.IndexByte(text, '\n')
		if end < 0 {
			decorated.WriteString(decorateOutputFragment(text, w.atLineStart))
			w.atLineStart = outputPromptEndsLine(text)
			break
		}
		fragment := text[:end+1]
		decorated.WriteString(decorateOutputFragment(fragment, w.atLineStart))
		w.atLineStart = true
		text = text[end+1:]
	}
	if strings.Contains(string(p), "\x1b[2J") {
		w.atLineStart = true
	}
	decoratedText := decorated.String()
	written, err := io.WriteString(w.output, decoratedText)
	if err != nil {
		return 0, err
	}
	if written != len(decoratedText) {
		return 0, io.ErrShortWrite
	}
	return len(p), nil
}

func decorateOutputFragment(fragment string, atLineStart bool) string {
	lineEnding := ""
	body := fragment
	if strings.HasSuffix(body, "\n") {
		lineEnding = "\n"
		body = strings.TrimSuffix(body, "\n")
		if strings.HasSuffix(body, "\r") {
			body = strings.TrimSuffix(body, "\r")
			lineEnding = "\r\n"
		}
	}

	if atLineStart {
		// Explicitly styled fragments are already complete; keep them intact.
		if strings.Contains(body, "\x1b[") {
			return fragment
		}
		trimmed := strings.TrimSpace(body)
		switch {
		case isDetailRow(body):
			body = decorateDetailRow(body)
		case strings.HasPrefix(trimmed, "╭─ "), strings.HasPrefix(trimmed, "╰─"):
			body = wrapANSI(ansiBoldOrange, body)
		case strings.HasPrefix(trimmed, "│ "):
			if strings.Contains(trimmed, "[版本 ") {
				body = decorateHomeSubtitle(body)
			} else {
				body = decorateConfigCardLine(body)
			}
		case isRepeated(trimmed, '='):
			body = wrapANSI(ansiBoldOrange, body)
		case isRepeated(trimmed, '-'):
			body = wrapANSI(ansiOrange, body)
		case strings.HasPrefix(trimmed, "错误:") || strings.HasPrefix(trimmed, "错误："):
			body = wrapANSI(ansiBoldRed, body)
		case strings.HasPrefix(trimmed, "警告："):
			body = wrapANSI(ansiBoldYellow, body)
		case strings.HasPrefix(trimmed, "提示："):
			body = wrapANSI(ansiBlue, body)
		case isConfirmationPrompt(trimmed):
			body = wrapANSI(ansiBoldYellow, body)
		case isDisplayHeading(trimmed):
			body = wrapANSI(ansiBoldOrange, body)
		case isInputPrompt(trimmed):
			body = wrapANSI(ansiBlue, body)
		case strings.HasPrefix(trimmed, "- "):
			indent := strings.Index(body, "-")
			body = body[:indent] + wrapANSI(ansiOrange, "-") + body[indent+1:]
		default:
			body = decorateNumberedChoice(body)
		}
	}
	body = decorateMenuDescription(body)
	body = decorateMenuBadges(body)
	return body + lineEnding
}

func decorateConfigCardLine(value string) string {
	const prefix = "│ "
	start := strings.Index(value, prefix)
	if start < 0 {
		return value
	}
	labels := []string{
		"当前内核版本", "升级内核版本",
		"HTTP Host", "DNS 设置", "SNI 防护", "严格模式", "服务状态", "日志级别", "运行用户", "出站 IP", "回落 IP",
		"客户端用户", "线路名称", "落地地址", "落地协议", "出站 tag", "接入名称", "接入用户", "接入方式",
		"监听端口", "中转协议", "回落端口", "回落目标", "连接地址", "节点协议", "用户名称", "入站标签",
		"配置模式", "内核版本", "开机启动", "证书验证", "TLS 名称", "说明", "端口", "SNI", "中转", "落地", "状态",
	}
	rest := value[start+len(prefix):]
	for _, label := range labels {
		if !strings.HasPrefix(rest, label) {
			continue
		}
		after := rest[len(label):]
		valueStart := 0
		for valueStart < len(after) && after[valueStart] == ' ' {
			valueStart++
		}
		if valueStart == 0 {
			return value
		}
		spaces := after[:valueStart]
		field := after[valueStart:]
		return value[:start] + wrapANSI(ansiOrange, "│") + " " + label + spaces + decorateConfigCardValue(label, field)
	}
	return value
}

func decorateConfigCardValue(label, value string) string {
	switch label {
	case "当前内核版本":
		return wrapANSI(ansiWhite, value)
	case "升级内核版本":
		return wrapANSI(ansiOrange, value)
	}
	switch value {
	case "运行中", "已开启", "已启用":
		return wrapANSI(ansiOrange, value)
	case "已停止":
		return wrapANSI(ansiBoldYellow, value)
	case "已失败", "无法读取":
		return wrapANSI(ansiBoldRed, value)
	case "未开启", "未生成", "不限制", "未使用", "已停用":
		return wrapANSI(ansiBrightBlack, value)
	}
	if status, extra, ok := strings.Cut(value, "  -- "); ok {
		if colored := decorateConfigCardValue(label, status); colored != status {
			return colored + "  -- " + extra
		}
	}
	if label == "SNI" || label == "端口" || label == "监听端口" || label == "落地地址" || label == "连接地址" || label == "回落目标" || label == "回落端口" || label == "TLS 名称" {
		return wrapANSI(ansiBoldOrange, value)
	}
	if label == "运行用户" && (value == "xray" || value == "sing-box") {
		return wrapANSI(ansiOrange, value)
	}
	return value
}

func decorateHomeSubtitle(value string) string {
	badgeStart := strings.Index(value, "[版本 ")
	if badgeStart < 0 {
		return wrapANSI(ansiOrange, value)
	}
	return wrapANSI(ansiOrange, value[:badgeStart]) + wrapANSI(ansiBoldGreen, value[badgeStart:])
}

func isDetailRow(value string) bool {
	left, _, ok := strings.Cut(value, " │ ")
	return ok && DisplayWidth(left) >= detailLabelWidth && !strings.ContainsAny(left, "\"{}[]:")
}

func decorateDetailRow(value string) string {
	left, right, _ := strings.Cut(value, " │ ")
	label := strings.TrimRight(left, " ")
	if label == "" {
		return left + " " + wrapANSI(ansiBrightBlack, "│") + " " + right
	}
	color := ansiBlue
	switch {
	case strings.Contains(label, "失败") || strings.Contains(right, "：执行失败"):
		color = ansiBoldRed
	case strings.Contains(label, "警告") || strings.Contains(label, "风险") || strings.HasSuffix(right, "：已停止"):
		color = ansiBoldYellow
	case strings.Contains(label, "结果") || strings.Contains(label, "完成") || strings.HasSuffix(right, "，格式通过") || strings.HasSuffix(right, "，范围通过"):
		color = ansiBoldGreen
	case strings.HasPrefix(label, "服务日志"):
		color = ansiMagenta
	}
	return wrapANSI(color, label) + left[len(label):] + " " + wrapANSI(ansiBrightBlack, "│") + " " + right
}

func decorateMenuBadges(value string) string {
	labels := []struct {
		text  string
		color string
	}{
		{"[默认]", ansiBoldYellow},
		{"[已安装]", ansiOrange},
		{"[运行中]", ansiOrange},
		{"[已停止]", ansiOrange},
		{"[已移除·数据保留]", ansiOrange},
		{"[稳定版]", ansiOrange},
		{"[开发版]", ansiOrange},
		{"[未安装]", ansiBrightBlack},
		{"[待配置]", ansiBrightBlack},
		{"[当前]", ansiOrange},
	}
	for _, label := range labels {
		value = colorizeLabel(value, label.text, label.color)
	}
	return value
}

func colorizeLabel(value, label, color string) string {
	return strings.ReplaceAll(value, label, wrapANSI(color, label))
}

func decorateNumberedChoice(value string) string {
	trimmedLeft := strings.TrimLeft(value, " \t")
	indent := len(value) - len(trimmedLeft)
	digitEnd := 0
	for digitEnd < len(trimmedLeft) && trimmedLeft[digitEnd] >= '0' && trimmedLeft[digitEnd] <= '9' {
		digitEnd++
	}
	if digitEnd == 0 {
		return decorateLetterShortcut(value)
	}
	prefixEnd := digitEnd
	if strings.HasPrefix(strings.ToLower(trimmedLeft[prefixEnd:]), "/q") {
		prefixEnd += len("/q")
	}
	remainderStart := prefixEnd
	if remainderStart < len(trimmedLeft) && trimmedLeft[remainderStart] == ')' {
		remainderStart++
	}
	if remainderStart >= len(trimmedLeft) || (trimmedLeft[remainderStart] != ' ' && trimmedLeft[remainderStart] != '\t') {
		return value
	}
	prefix := trimmedLeft[:prefixEnd]
	remainder := trimmedLeft[remainderStart:]
	trimmedRemainder := strings.TrimLeft(remainder, " \t")
	spacing := remainder[:len(remainder)-len(trimmedRemainder)]
	if isExitChoice(trimmedRemainder) {
		return value[:indent] + wrapANSI(ansiBoldYellow, prefix) + spacing + wrapANSI(ansiDim, trimmedRemainder)
	}
	if isDangerousChoice(trimmedRemainder) {
		return value[:indent] + wrapANSI(ansiYellow, prefix) + spacing + decorateMenuDescription(trimmedRemainder)
	}
	if isReturnChoice(trimmedRemainder) {
		return value[:indent] + wrapANSI(ansiBoldYellow, prefix) + spacing + wrapANSI(ansiDim, trimmedRemainder)
	}
	if fields := strings.Fields(trimmedRemainder); len(fields) > 0 && strings.Contains(fields[0], ".") && !strings.ContainsAny(fields[0], "/:") {
		domain := fields[0]
		trimmedRemainder = wrapANSI(ansiBoldOrange, domain) + trimmedRemainder[len(domain):]
	}
	return value[:indent] + wrapANSI(ansiBoldBlue, prefix) + spacing + decorateMenuDescription(trimmedRemainder)
}

func decorateLetterShortcut(value string) string {
	trimmedLeft := strings.TrimLeft(value, " \t")
	indent := len(value) - len(trimmedLeft)
	tokenEnd := 0
	for tokenEnd < len(trimmedLeft) && trimmedLeft[tokenEnd] != ' ' && trimmedLeft[tokenEnd] != '\t' {
		tokenEnd++
	}
	if tokenEnd == 0 || tokenEnd > 4 {
		return value
	}
	key := trimmedLeft[:tokenEnd]
	hasLetter := false
	for i := 0; i < len(key); i++ {
		ch := key[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
			hasLetter = true
			continue
		}
		if ch < '0' || ch > '9' {
			return value
		}
	}
	if !hasLetter {
		return value
	}
	remainder := trimmedLeft[tokenEnd:]
	if remainder == "" || (remainder[0] != ' ' && remainder[0] != '\t') {
		return value
	}
	trimmedRemainder := strings.TrimLeft(remainder, " \t")
	spacing := remainder[:len(remainder)-len(trimmedRemainder)]
	if trimmedRemainder == "" {
		return value
	}
	return value[:indent] + wrapANSI(ansiBoldOrange, key) + spacing + decorateMenuDescription(trimmedRemainder)
}

func decorateMenuDescription(value string) string {
	separator := "  -- "
	start := strings.Index(value, separator)
	if start < 0 {
		return value
	}
	return value[:start] + "  " + wrapANSI(ansiBrightBlack, value[start+2:])
}

func isExitChoice(value string) bool {
	return strings.HasPrefix(value, "退出")
}

func isReturnChoice(value string) bool {
	return value == "返回" || strings.HasPrefix(value, "返回") || strings.Contains(value, "返回主菜单")
}

func isDangerousChoice(value string) bool {
	return strings.Contains(value, "卸载") || strings.Contains(value, "删除") || strings.Contains(value, "清理数据")
}

func isRepeated(value string, expected byte) bool {
	if len(value) < 3 {
		return false
	}
	for index := range value {
		if value[index] != expected {
			return false
		}
	}
	return true
}

func isDisplayHeading(value string) bool {
	if value == "请选择要管理的内核" || value == "REALITY SNI 候选检测" || value == "公网地址获取方式" || value == "配置模式" {
		return true
	}
	for _, marker := range []string{"管理菜单", "服务管理：", "服务端配置管理：", "DNS 设置：", "查看客户端配置：", "生成服务端配置：", "安装/升级内核：", "实时日志：", "设置日志级别：", "操作确认：", "危险操作确认：", "配置确认："} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return strings.HasSuffix(value, "：") && !strings.HasPrefix(value, "[")
}

func isConfirmationPrompt(value string) bool {
	return strings.HasPrefix(value, "请输入 yes/y") || strings.HasPrefix(value, "确认") || strings.Contains(value, "确认？")
}

func isInputPrompt(value string) bool {
	return !strings.Contains(value, "\x1b[") && (strings.HasSuffix(value, ":") || strings.HasSuffix(value, ": ") || strings.HasSuffix(value, "：") || strings.HasSuffix(value, "： "))
}

func outputPromptEndsLine(value string) bool {
	trimmed := strings.TrimRight(ansiPattern.ReplaceAllString(value, ""), " \t")
	return strings.HasSuffix(trimmed, ":") || strings.HasSuffix(trimmed, "：") || strings.HasSuffix(trimmed, "……")
}

func wrapANSI(color, value string) string {
	return color + value + ansiReset
}

package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"proxyforge/internal/system"
)

type confirmationSection struct {
	title string
	items []string
}

// isReturnChoice matches ServerTool's shared navigation input: 0, q, exit and
// 返回 all return to the previous page or menu (case-insensitive, trimmed).
func isReturnChoice(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "0", "q", "exit", "返回":
		return true
	default:
		return false
	}
}

func (c *commandSet) printPrompt(prompt string) {
	prompt = strings.TrimSpace(prompt)
	if strings.HasSuffix(prompt, ":") {
		prompt = strings.TrimSuffix(prompt, ":") + "："
	} else if !strings.HasSuffix(prompt, "：") {
		prompt += "："
	}
	fmt.Fprint(c.out, system.Style(c.out, system.StyleBoldOrange, "❯ ")+system.Style(c.out, system.StyleBold, prompt)+" ")
}

func (c *commandSet) chooseNumber(label string, min, max, def int) (int, error) {
	return c.chooseNumberInput(label, min, max, def, false, nil)
}

func (c *commandSet) chooseNumberCancelable(label string, min, max, def int) (int, error) {
	return c.chooseNumberInput(label, min, max, def, true, nil)
}

// chooseMenuNumber redraws the owning page when an interactive menu receives
// invalid input, matching the shared ServerTool interaction model.
func (c *commandSet) chooseMenuNumber(label string, min, max, def int, draw func()) (int, error) {
	return c.chooseNumberInput(label, min, max, def, false, draw)
}

func (c *commandSet) chooseNumberInput(label string, min, max, def int, cancelable bool, draw func()) (int, error) {
	invalidShown := false
	prompt := strings.TrimSpace(label)
	for {
		display := prompt
		if def >= min && def <= max {
			display = fmt.Sprintf("%s [%d]", prompt, def)
		}
		c.printPrompt(display)
		line, err := c.reader.ReadString('\n')
		if err != nil && len(line) == 0 {
			return 0, err
		}
		pasted := c.discardBufferedInput()
		value := strings.TrimSpace(line)
		if isReturnChoice(value) {
			if min == 0 {
				return 0, nil
			}
			if cancelable {
				return 0, errReturnToMenu
			}
		}
		if value == "" && def >= min && def <= max {
			return def, nil
		}
		choice, parseErr := strconv.Atoi(value)
		if parseErr == nil && choice >= min && choice <= max {
			return choice, nil
		}
		if c.interactiveUI() && draw != nil {
			draw()
			message := "无效选项，请重新输入"
			if pasted {
				message = "检测到粘贴了多行内容，已忽略多余输入。"
			}
			fmt.Fprintln(c.out, system.Style(c.out, system.StyleYellow, message))
			continue
		}
		if pasted {
			if !invalidShown {
				fmt.Fprintln(c.out, "检测到粘贴了多行内容，已忽略多余输入。")
				invalidShown = true
			}
			continue
		}
		if value == "" || invalidShown {
			continue
		}
		if c.interactiveUI() {
			eraseChoiceRetry(c.out)
		}
		fmt.Fprintln(c.out, "无效选项，请重新输入")
		invalidShown = true
	}
}

func eraseChoiceRetry(w io.Writer) {
	fmt.Fprint(w, "\033[1A\r\033[2K")
}

// chooseMenuKey reads a menu choice that may mix numbered primary actions and
// letter shortcuts. Empty input is accepted only when a default key is given;
// 0/q/exit/返回 returns an empty key to the caller.
func (c *commandSet) chooseMenuKey(label string, keys []string, def string, draw func()) (string, error) {
	allowed := make(map[string]string, len(keys))
	for _, key := range keys {
		normalized := strings.ToLower(strings.TrimSpace(key))
		if normalized != "" {
			allowed[normalized] = normalized
		}
	}
	def = strings.ToLower(strings.TrimSpace(def))
	if _, ok := allowed[def]; !ok {
		def = ""
	}
	invalidShown := false
	for {
		display := strings.TrimSpace(label)
		if def != "" {
			display = fmt.Sprintf("%s [%s]", display, def)
		}
		c.printPrompt(display)
		line, err := c.reader.ReadString('\n')
		if err != nil && len(line) == 0 {
			return "", err
		}
		pasted := c.discardBufferedInput()
		value := strings.TrimSpace(line)
		if isReturnChoice(value) {
			return "", nil
		}
		if value == "" {
			if def != "" {
				return def, nil
			}
			if pasted && !invalidShown {
				fmt.Fprintln(c.out, "检测到粘贴了多行内容，已忽略多余输入。")
				invalidShown = true
			}
			continue
		}
		if key, ok := allowed[strings.ToLower(value)]; ok {
			return key, nil
		}
		if c.interactiveUI() && draw != nil {
			draw()
			message := "无效选项，请重新输入"
			if pasted {
				message = "检测到粘贴了多行内容，已忽略多余输入。"
			}
			fmt.Fprintln(c.out, system.Style(c.out, system.StyleYellow, message))
			continue
		}
		if pasted {
			if !invalidShown {
				fmt.Fprintln(c.out, "检测到粘贴了多行内容，已忽略多余输入。")
				invalidShown = true
			}
			continue
		}
		if invalidShown {
			continue
		}
		if c.interactiveUI() {
			eraseChoiceRetry(c.out)
		}
		fmt.Fprintln(c.out, "无效选项，请重新输入")
		invalidShown = true
	}
}

func (c *commandSet) printMenuError(err error) {
	system.WriteDetail(c.errOut, "操作失败", "%v", err)
}

func (c *commandSet) askDefaultCancelable(label, def string) (string, error) {
	display := strings.TrimSpace(label)
	if def != "" {
		display += " [" + def + "]"
	}
	c.printPrompt(display)
	line, err := c.reader.ReadString('\n')
	c.discardBufferedInput()
	if err != nil && len(line) == 0 {
		return "", err
	}
	v := strings.TrimSpace(line)
	if isReturnChoice(v) {
		return "", errReturnToMenu
	}
	if v != "" {
		return v, nil
	}
	return def, nil
}

func (c *commandSet) confirm(message string) (bool, error) {
	return c.confirmInput(message, false)
}

func (c *commandSet) confirmCancelable(message string) (bool, error) {
	return c.confirmInput(message, false)
}

func (c *commandSet) confirmCancelableDefaultYes(message string) (bool, error) {
	return c.confirmInput(message, true)
}

func (c *commandSet) printConfirmationPanel(title string, details []string, sections ...confirmationSection) {
	c.clearScreen()
	c.printPageHeader(title)
	for _, detail := range details {
		fmt.Fprintln(c.out, detail)
	}
	for _, section := range sections {
		if section.title == "" || len(section.items) == 0 {
			continue
		}
		fmt.Fprintf(c.out, "\n%s：\n", section.title)
		for _, item := range section.items {
			fmt.Fprintf(c.out, "  - %s\n", item)
		}
	}
	fmt.Fprintln(c.out, "----------------------------------------")
}

func (c *commandSet) confirmInput(message string, defaultYes bool) (bool, error) {
	fmt.Fprintln(c.out, strings.TrimSpace(message))
	prompt := "确认操作？(y/N，0/q 返回)"
	if defaultYes {
		prompt = "确认操作？(Y/n，0/q 返回)"
	}
	invalidShown := false
	for {
		c.printPrompt(prompt)
		line, err := c.reader.ReadString('\n')
		if err != nil && len(line) == 0 {
			return false, err
		}
		pasted := c.discardBufferedInput()
		value := strings.TrimSpace(line)
		if isReturnChoice(value) {
			return false, errReturnToMenu
		}
		switch strings.ToLower(value) {
		case "yes", "y":
			return true, nil
		case "", "n", "no":
			if defaultYes && value == "" {
				return true, nil
			}
			return false, nil
		}
		if c.interactiveUI() {
			eraseChoiceRetry(c.out)
		}
		if pasted {
			if !invalidShown {
				fmt.Fprintln(c.out, "检测到粘贴了多行内容，已忽略多余输入。")
				invalidShown = true
			}
			continue
		}
		if invalidShown {
			continue
		}
		fmt.Fprintln(c.out, "请输入 y 或 n，或输入 0/q 返回")
		invalidShown = true
	}
}

func readerInteractive(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

func writerInteractive(w io.Writer) bool {
	return system.WriterInteractive(w)
}

func (c *commandSet) interactiveUI() bool {
	return !c.yes && os.Getenv("TERM") != "dumb" && readerInteractive(c.in) && writerInteractive(c.out)
}

func (c *commandSet) clearScreen() {
	if c.interactiveUI() {
		clearTerminal(c.out)
	}
}

func clearTerminal(w io.Writer) {
	// CSI 2 J clears the visible screen; CSI 3 J also clears saved scrollback.
	// Both are needed for terminal frontends that otherwise retain every menu
	// redraw and make one configuration appear several times.
	fmt.Fprint(w, "\033[2J\033[H\033[3J")
}

func (c *commandSet) pauseForMenu() {
	if !c.interactiveUI() {
		return
	}
	fmt.Fprintln(c.out)
	fmt.Fprint(c.out, system.Style(c.out, system.StyleDim, "按回车返回菜单…")+" ")
	_, _ = c.reader.ReadString('\n')
	c.discardBufferedInput()
	fmt.Fprintln(c.out)
}

func (c *commandSet) discardBufferedInput() bool {
	if c.reader == nil || !(c.interactiveUI() || c.discardBurst) {
		return false
	}
	discarded := false
	for n := c.reader.Buffered(); n > 0; n = c.reader.Buffered() {
		buf := make([]byte, n)
		if _, err := io.ReadFull(c.reader, buf); err != nil {
			return discarded
		}
		discarded = true
	}
	return discarded
}

func netJoinHostPort(host, port string) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}

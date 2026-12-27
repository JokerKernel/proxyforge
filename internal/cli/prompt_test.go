package cli

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func TestConfirmAcceptsGlobalAffirmativeForms(t *testing.T) {
	for _, input := range []string{"yes\n", "y\n", "Y\n", "YES\n"} {
		t.Run(strings.TrimSpace(input), func(t *testing.T) {
			var out bytes.Buffer
			c := &commandSet{reader: bufio.NewReader(strings.NewReader(input)), out: &out}
			ok, err := c.confirm("confirm")
			if err != nil || !ok {
				t.Fatalf("input=%q confirmed=%v error=%v", input, ok, err)
			}
		})
	}
	for _, input := range []string{"n\n", "no\n", "\n"} {
		t.Run("decline/"+strings.TrimSpace(input), func(t *testing.T) {
			var out bytes.Buffer
			c := &commandSet{reader: bufio.NewReader(strings.NewReader(input)), out: &out}
			ok, err := c.confirm("confirm")
			if err != nil || ok {
				t.Fatalf("input=%q confirmed=%v error=%v", input, ok, err)
			}
		})
	}
	t.Run("pasted lines are discarded", func(t *testing.T) {
		var out bytes.Buffer
		c := &commandSet{
			reader:       bufio.NewReader(strings.NewReader("nope\nyes\n1\n")),
			out:          &out,
			discardBurst: true,
		}
		_, err := c.confirm("confirm")
		if !errors.Is(err, io.EOF) {
			t.Fatalf("error=%v, want EOF after discarding the rest of the paste", err)
		}
		if !strings.Contains(out.String(), "检测到粘贴了多行内容，已忽略多余输入。") {
			t.Fatalf("paste hint missing: %q", out.String())
		}
	})
	t.Run("invalid input retries", func(t *testing.T) {
		var out bytes.Buffer
		c := &commandSet{reader: bufio.NewReader(strings.NewReader("x\ny\n")), out: &out}
		ok, err := c.confirm("confirm")
		if err != nil || !ok || !strings.Contains(out.String(), "请输入 y 或 n，或输入 0/q 返回") {
			t.Fatalf("confirmed=%v error=%v output=%q", ok, err, out.String())
		}
		if count := strings.Count(out.String(), "请输入 y 或 n"); count != 1 {
			t.Fatalf("invalid message count=%d output=%q", count, out.String())
		}
	})
	for _, back := range []string{"q", "0", "Q", "exit", "返回"} {
		t.Run("return/"+back, func(t *testing.T) {
			c := &commandSet{reader: bufio.NewReader(strings.NewReader(back + "\n")), out: io.Discard}
			ok, err := c.confirm("confirm")
			if !errors.Is(err, errReturnToMenu) || ok {
				t.Fatalf("input=%q confirmed=%v error=%v", back, ok, err)
			}
		})
	}
}

func TestCancelableGenerateInputsRecognizeReturnChoices(t *testing.T) {
	for _, back := range []string{"0", "q", "Q", "exit", "EXIT", "返回"} {
		t.Run("text/"+back, func(t *testing.T) {
			c := &commandSet{reader: bufio.NewReader(strings.NewReader(back + "\n")), out: io.Discard}
			if _, err := c.askDefaultCancelable("value", "default"); !errors.Is(err, errReturnToMenu) {
				t.Fatalf("error=%v", err)
			}
		})
		t.Run("number/"+back, func(t *testing.T) {
			c := &commandSet{reader: bufio.NewReader(strings.NewReader(back + "\n")), out: io.Discard}
			if _, err := c.chooseNumberCancelable("choice", 1, 3, 1); !errors.Is(err, errReturnToMenu) {
				t.Fatalf("error=%v", err)
			}
		})
	}
	t.Run("confirmation", func(t *testing.T) {
		c := &commandSet{reader: bufio.NewReader(strings.NewReader("q\n")), out: io.Discard}
		if _, err := c.confirmCancelable("confirm"); !errors.Is(err, errReturnToMenu) {
			t.Fatalf("error=%v", err)
		}
	})
}

func TestSNIConfirmationDefaultsToYes(t *testing.T) {
	var out bytes.Buffer
	c := &commandSet{reader: bufio.NewReader(strings.NewReader("\n")), out: &out}
	ok, err := c.confirmCancelableDefaultYes("确认 SNI 和 REALITY target？")
	if err != nil || !ok {
		t.Fatalf("confirmed=%v error=%v", ok, err)
	}
	if !strings.Contains(out.String(), "(Y/n，0/q 返回)") || !strings.Contains(out.String(), "❯ 确认操作？") {
		t.Fatalf("default confirmation prompt=%q", out.String())
	}
}
func TestChooseNumberDiscardsPastedLines(t *testing.T) {
	var out bytes.Buffer
	c := &commandSet{
		reader:       bufio.NewReader(strings.NewReader("copied text\n2\n3\n4\n")),
		out:          &out,
		discardBurst: true,
	}
	_, err := c.chooseNumber("请选择", 0, 5, 0)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("error=%v, want EOF after discarding the rest of the paste", err)
	}
	if count := strings.Count(out.String(), "❯ 请选择"); count != 2 {
		t.Fatalf("prompt count=%d, want 2 (original + one retry): %q", count, out.String())
	}
	if !strings.Contains(out.String(), "检测到粘贴了多行内容，已忽略多余输入。") {
		t.Fatalf("paste hint missing: %q", out.String())
	}
}

func TestChooseNumberKeepsFirstValidPastedChoice(t *testing.T) {
	var out bytes.Buffer
	c := &commandSet{
		reader:       bufio.NewReader(strings.NewReader("2\nleftover\n3\n")),
		out:          &out,
		discardBurst: true,
	}
	choice, err := c.chooseNumber("请选择", 0, 5, 0)
	if err != nil {
		t.Fatal(err)
	}
	if choice != 2 {
		t.Fatalf("choice=%d, want first pasted line", choice)
	}
	if strings.Contains(out.String(), "检测到粘贴") {
		t.Fatalf("valid first line should not warn about paste: %q", out.String())
	}
}

func TestChooseNumberRetriesInvalidInput(t *testing.T) {
	var out bytes.Buffer
	c := &commandSet{reader: bufio.NewReader(strings.NewReader("abc\n9\n2\n")), out: &out}
	choice, err := c.chooseNumber("请选择", 0, 5, 0)
	if err != nil {
		t.Fatal(err)
	}
	if choice != 2 {
		t.Fatalf("choice = %d, want 2", choice)
	}
	if count := strings.Count(out.String(), "无效选项，请重新输入"); count != 1 {
		t.Fatalf("invalid message count = %d, output=%q", count, out.String())
	}
	if strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("redirected choice output contains ANSI controls: %q", out.String())
	}
}

func TestEraseChoiceRetryReplacesPrompt(t *testing.T) {
	const eraseLine = "\x1b[1A\r\x1b[2K"
	var out bytes.Buffer
	eraseChoiceRetry(&out)
	if out.String() != eraseLine {
		t.Fatalf("invalid prompt clear=%q", out.String())
	}
}

func TestScreenControlsAreDisabledForRedirectedIO(t *testing.T) {
	input := strings.NewReader("kept\n")
	var out bytes.Buffer
	c := &commandSet{in: input, reader: bufio.NewReader(input), out: &out}
	c.clearScreen()
	c.pauseForMenu()
	if out.Len() != 0 {
		t.Fatalf("redirected output=%q", out.String())
	}
	line, err := c.reader.ReadString('\n')
	if err != nil || line != "kept\n" {
		t.Fatalf("redirected input was consumed: line=%q err=%v", line, err)
	}
}

func TestClearTerminalClearsVisibleScreenAndScrollback(t *testing.T) {
	var out bytes.Buffer
	clearTerminal(&out)
	if out.String() != "\x1b[2J\x1b[H\x1b[3J" {
		t.Fatalf("clear sequence=%q", out.String())
	}
}

func TestChooseMenuNumberRedrawsPageOnInteractiveInvalidChoice(t *testing.T) {
	t.Setenv("TERM", "xterm")
	input, err := os.Open("/dev/null")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	var out menuTerminalBuffer
	draws := 0
	c := &commandSet{
		in: input, out: &out,
		reader: bufio.NewReader(menuByteReader{strings.NewReader("x\n1\n")}),
	}
	if !c.interactiveUI() {
		t.Fatal("test must exercise interactive redraw")
	}
	draw := func() {
		draws++
		(&commandSet{out: &out}).printMenuSection("当前页面")
		(&commandSet{out: &out}).printMenuChoice("1", "继续")
	}
	draw()
	choice, err := c.chooseMenuNumber("请选择", 0, 1, -1, draw)
	if err != nil || choice != 1 {
		t.Fatalf("choice=%d error=%v", choice, err)
	}
	if draws != 2 {
		t.Fatalf("draw count=%d, want 2 (initial + redraw)", draws)
	}
	if strings.Count(out.String(), "无效选项，请重新输入") != 1 || strings.Count(out.String(), "当前页面") < 2 {
		t.Fatalf("redraw output=%q", out.String())
	}
}

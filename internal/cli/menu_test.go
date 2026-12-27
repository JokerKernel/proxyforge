package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"proxyforge/internal/app"
	"proxyforge/internal/domain"
	"proxyforge/internal/provider"
	"proxyforge/internal/provider/singbox"
	"proxyforge/internal/provider/xray"
	"proxyforge/internal/system"
)

func TestServerConfigMenuShowsCurrentConfig(t *testing.T) {
	layout := system.Layout{Root: t.TempDir()}
	want := []byte("{\"private_key\":\"server-secret\"}\n")
	if err := system.AtomicWrite(layout.Resolve(singbox.New().ConfigPath()), want, 0600); err != nil {
		t.Fatal(err)
	}
	a := &app.App{
		Registry: provider.NewRegistry(singbox.New(), xray.New()), Layout: layout,
		RootCheck: func() error { return nil },
	}
	var out, errOut bytes.Buffer
	c := &commandSet{
		app: a, reader: bufio.NewReader(strings.NewReader("v\n0\n")), out: &out, errOut: &errOut,
	}
	if err := c.serverConfigMenu(context.Background(), domain.CoreSingBox); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"服务端配置", "完整覆盖现有配置，不合并原配置", "查看配置", "编辑配置", "修改配置", "REALITY 私钥", "server-secret"} {
		if !strings.Contains(out.String(), text) {
			t.Fatalf("server config menu missing %q: %q", text, out.String())
		}
	}
	if count := strings.Count(out.String(), "警告：当前服务端配置可能包含"); count != 1 {
		t.Fatalf("sensitive warning count=%d output=%q", count, out.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("server config menu error output=%q", errOut.String())
	}
}

func TestServerConfigMenuShowsStatusCard(t *testing.T) {
	layout := system.Layout{Root: t.TempDir()}
	store := system.StateStore{Layout: layout}
	p := xray.New()
	node := domain.NodeSpec{
		ManagedBy: "proxyforge", Core: domain.CoreXray, InboundTag: "xray-one", UserName: "one",
		Server: "203.0.113.10", Port: 443, SNI: "www.example.com", Target: "www.example.com:443",
		UUID: "123e4567-e89b-42d3-a456-426614174000", PrivateKey: "private", PublicKey: "public", ShortID: "abcd",
		XrayFallbackGuard: true, XrayFallbackPort: 61431,
	}
	config, err := p.RenderServer(node)
	if err != nil {
		t.Fatal(err)
	}
	if err := system.AtomicWrite(layout.Resolve(p.ConfigPath()), config, 0600); err != nil {
		t.Fatal(err)
	}
	node.RelayLinks = []domain.RelayLink{{Name: "us", Enabled: true}}
	node.LandingAccesses = []domain.LandingAccess{{Name: "relay-1", Enabled: true}}
	if err := store.Save(node); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	c := &commandSet{
		app: &app.App{
			Registry: provider.NewRegistry(p), Layout: layout, Store: store,
			Services: system.ServiceManager{Runner: installedUnitRunner{}},
		},
		reader: bufio.NewReader(strings.NewReader("0\n")),
		out:    &out,
	}
	if err := c.serverConfigMenu(context.Background(), domain.CoreXray); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if userAt, dnsAt := strings.Index(got, "运行用户"), strings.Index(got, "DNS 设置"); userAt < 0 || dnsAt < 0 || userAt > dnsAt {
		t.Fatalf("running user should be the first config row: %q", got)
	}
	for _, text := range []string{
		"服务端配置", "╭─ 当前配置",
		"DNS 设置", "系统 DNS",
		"出站 IP", "默认（先 IPv4，300ms 后竞速 IPv6）",
		"回落 IP", "运行用户", "xray", "SNI", "www.example.com",
		"日志级别", "warning  -- 警告及错误（默认）", "服务状态", "运行中",
		"中转", "已开启  -- 1 条规则",
		"落地", "已开启  -- 1 条规则",
		"SNI 防护", "已开启", "严格模式", "未开启", "HTTP Host", "不限制",
		"端口", "443",
	} {
		if !strings.Contains(got, text) {
			t.Fatalf("server config card missing %q: %q", text, got)
		}
	}
}

func TestRelayCardDisplay(t *testing.T) {
	for _, tc := range []struct {
		name           string
		hasNode, known bool
		total, enabled int
		want           string
	}{
		{name: "not generated", want: "未生成"},
		{name: "unknown", hasNode: true, want: "无法读取"},
		{name: "none", hasNode: true, known: true, want: "未开启  -- 0 条规则"},
		{name: "all enabled", hasNode: true, known: true, total: 1, enabled: 1, want: "已开启  -- 1 条规则"},
		{name: "all disabled", hasNode: true, known: true, total: 2, want: "未开启  -- 0 条启用 · 2 条已停用"},
		{name: "mixed", hasNode: true, known: true, total: 3, enabled: 2, want: "已开启  -- 2 条规则 · 1 条已停用"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := relayCardDisplay(tc.hasNode, tc.known, tc.total, tc.enabled); got != tc.want {
				t.Fatalf("relay card=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestXrayServerConfigMenuOffersDedicatedServiceUser(t *testing.T) {
	var xrayOut, singBoxOut bytes.Buffer
	xrayMenu := &commandSet{reader: bufio.NewReader(strings.NewReader("2\n0\n0\n")), out: &xrayOut}
	if err := xrayMenu.serverConfigMenu(context.Background(), domain.CoreXray); err != nil {
		t.Fatal(err)
	}
	singBoxMenu := &commandSet{reader: bufio.NewReader(strings.NewReader("2\n0\n0\n")), out: &singBoxOut}
	if err := singBoxMenu.serverConfigMenu(context.Background(), domain.CoreSingBox); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(xrayOut.String(), "专用运行用户") || !strings.Contains(xrayOut.String(), "nobody 安全警告") {
		t.Fatalf("xray menu output=%q", xrayOut.String())
	}
	for _, text := range []string{"╭─ 当前配置", "运行用户", "中转", "落地", "DNS 设置", "出站 IP", "SNI"} {
		if !strings.Contains(xrayOut.String(), text) || !strings.Contains(singBoxOut.String(), text) {
			t.Fatalf("server config card missing %q: xray=%q sing-box=%q", text, xrayOut.String(), singBoxOut.String())
		}
	}
	if !strings.Contains(xrayOut.String(), "REALITY SNI 候选检测") || !strings.Contains(singBoxOut.String(), "REALITY SNI 候选检测") {
		t.Fatalf("SNI retest option missing: xray=%q sing-box=%q", xrayOut.String(), singBoxOut.String())
	}
	if strings.Contains(singBoxOut.String(), "专用运行用户") {
		t.Fatalf("sing-box menu unexpectedly contains Xray option: %q", singBoxOut.String())
	}
}

func TestServerConfigGenerationQReturnsWithoutApplying(t *testing.T) {
	a := &app.App{
		Registry:  provider.NewRegistry(singbox.New(), xray.New()),
		Layout:    system.Layout{Root: t.TempDir()},
		RootCheck: func() error { return nil },
	}
	markCoreInstalled(a)
	var out, errOut bytes.Buffer
	c := &commandSet{
		app:    a,
		reader: bufio.NewReader(strings.NewReader("1\nq\n0\n")),
		out:    &out,
		errOut: &errOut,
	}
	if err := c.serverConfigMenu(context.Background(), domain.CoreSingBox); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "已取消生成服务端配置") || !strings.Contains(out.String(), "输入 q") {
		t.Fatalf("cancel output=%q", out.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("cancel was reported as an error: %q", errOut.String())
	}
}

func TestServerConfigGenerationRejectsMissingCoreBeforePrompts(t *testing.T) {
	a := &app.App{
		Registry:  provider.NewRegistry(singbox.New(), xray.New()),
		RootCheck: func() error { return nil },
		LookPath:  func(string) (string, error) { return "", errors.New("missing") },
	}
	var out, errOut bytes.Buffer
	c := &commandSet{
		app: a, reader: bufio.NewReader(strings.NewReader("1\n0\n")), out: &out, errOut: &errOut,
	}
	if err := c.serverConfigMenu(context.Background(), domain.CoreSingBox); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "尚未安装 sing-box") || !strings.Contains(errOut.String(), "请先执行安装/升级") {
		t.Fatalf("missing-core error=%q", errOut.String())
	}
	if strings.Contains(out.String(), "生成服务端配置：sing-box") || strings.Contains(out.String(), "确认覆盖") {
		t.Fatalf("generation prompts were shown before install check: %q", out.String())
	}
}

func TestCoreMenuAddsCategorySections(t *testing.T) {
	var out bytes.Buffer
	(&commandSet{out: &out}).printCoreMenu(context.Background(), domain.CoreXray)
	got := out.String()
	commonAt, maintenanceAt := strings.Index(got, "常用"), strings.Index(got, "维护")
	uninstallAt := strings.Index(got, "4   卸载并清理")
	if commonAt < 0 || maintenanceAt < 0 || commonAt >= uninstallAt || maintenanceAt >= uninstallAt {
		t.Fatalf("core menu categories are missing or misplaced: %q", got)
	}
	if !strings.Contains(got, "4   卸载并清理            --") || !strings.Contains(got, "  0/q 返回") {
		t.Fatalf("core menu layout=%q", got)
	}
}

func TestServerConfigMenuUsesCategoriesAndShortcutKeys(t *testing.T) {
	var out bytes.Buffer
	c := &commandSet{reader: bufio.NewReader(strings.NewReader("0\n")), out: &out}
	if err := c.serverConfigMenu(context.Background(), domain.CoreXray); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"配置管理", "运行维护", "线路与账号", "快捷操作",
		"1   生成/更新配置", "2   修改配置", "3   服务管理", "4   日志级别",
		"5   中转与落地配置", "6   专用运行用户",
		"v   查看配置", "e   编辑配置", "0/q 返回",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("server config menu missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "2   查看配置") || strings.Contains(got, "4   编辑配置") {
		t.Fatalf("view/edit were not converted to letter shortcuts: %q", got)
	}
}

func TestChooseMenuKeyAcceptsShortcutsAndReturnChoices(t *testing.T) {
	for _, input := range []string{"E\n", "e\n"} {
		var out bytes.Buffer
		c := &commandSet{reader: bufio.NewReader(strings.NewReader(input)), out: &out}
		key, err := c.chooseMenuKey("请选择", []string{"1", "e", "v"}, "", nil)
		if err != nil || key != "e" {
			t.Fatalf("input=%q key=%q error=%v", input, key, err)
		}
	}
	for _, back := range []string{"0", "q", "Q", "exit", "EXIT", "返回"} {
		var out bytes.Buffer
		c := &commandSet{reader: bufio.NewReader(strings.NewReader(back + "\n")), out: &out}
		key, err := c.chooseMenuKey("请选择", []string{"1", "e"}, "", nil)
		if err != nil || key != "" {
			t.Fatalf("input=%q key=%q error=%v", back, key, err)
		}
	}
	var out bytes.Buffer
	c := &commandSet{reader: bufio.NewReader(strings.NewReader("x\ne\n")), out: &out}
	key, err := c.chooseMenuKey("请选择", []string{"1", "e"}, "", nil)
	if err != nil || key != "e" {
		t.Fatalf("key=%q error=%v", key, err)
	}
	if count := strings.Count(out.String(), "无效选项，请重新输入"); count != 1 {
		t.Fatalf("invalid hint count=%d output=%q", count, out.String())
	}
}

func TestCoreMenuMergesUninstallAndCleanup(t *testing.T) {
	var out bytes.Buffer
	c := &commandSet{out: &out}
	c.printCoreMenu(context.Background(), domain.CoreXray)
	if !strings.Contains(out.String(), "╭─ 当前内核") ||
		!strings.Contains(out.String(), "Xray-core") ||
		!strings.Contains(out.String(), "[未安装]") ||
		!strings.Contains(out.String(), "4   卸载并清理            -- 删除内核和数据，已卸载时仍会清理") ||
		strings.Contains(out.String(), "5   ") {
		t.Fatalf("menu did not merge uninstall and cleanup: %q", out.String())
	}
}

func TestServiceManagementIsNestedUnderServerConfig(t *testing.T) {
	var coreOut bytes.Buffer
	(&commandSet{out: &coreOut}).printCoreMenu(context.Background(), domain.CoreXray)
	if strings.Contains(coreOut.String(), "4   服务管理") ||
		!strings.Contains(coreOut.String(), "服务端配置") ||
		!strings.Contains(coreOut.String(), "生成、修改、查看与服务管理") {
		t.Fatalf("core menu output=%q", coreOut.String())
	}

	var serverOut bytes.Buffer
	c := &commandSet{
		reader: bufio.NewReader(strings.NewReader("3\n0\n0\n")),
		out:    &serverOut,
	}
	if err := c.serverConfigMenu(context.Background(), domain.CoreXray); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"4   日志级别", "显示当前 JSON", "调整内核日志详细程度",
		"3   服务管理", "5   中转与落地配置", "6   专用运行用户",
		"ProxyForge  ›  xray  ›  服务端配置  ›  服务管理",
	} {
		if !strings.Contains(serverOut.String(), want) {
			t.Fatalf("nested service menu missing %q: %q", want, serverOut.String())
		}
	}
}

func TestLinkManagementIsDirectlyUnderServerConfig(t *testing.T) {
	store := system.StateStore{Layout: system.Layout{Root: t.TempDir()}}
	if err := store.Save(domain.NodeSpec{ManagedBy: "proxyforge", Core: domain.CoreXray}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	c := &commandSet{
		app:    &app.App{Store: store},
		reader: bufio.NewReader(strings.NewReader("5\n0\n0\n")),
		out:    &out,
	}
	if err := c.serverConfigMenu(context.Background(), domain.CoreXray); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "5   中转与落地配置") || !strings.Contains(got, "ProxyForge  ›  xray  ›  中转与落地线路") {
		t.Fatalf("direct link management entry missing: %q", got)
	}

	var modifyOut bytes.Buffer
	modify := &commandSet{reader: bufio.NewReader(strings.NewReader("0\n")), out: &modifyOut}
	if err := modify.modifyConfigMenu(context.Background(), domain.CoreXray); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(modifyOut.String(), "中转与落地") {
		t.Fatalf("link management still appears in modify menu: %q", modifyOut.String())
	}
}

func TestCoreMenuShowsInstalledCoreVersion(t *testing.T) {
	a := &app.App{
		Registry: provider.NewRegistry(singbox.New(), xray.New()),
		Runner:   installedVersionRunner{},
	}
	var out bytes.Buffer
	c := &commandSet{app: a, out: &out}
	c.printCoreMenu(context.Background(), domain.CoreXray)
	if !strings.Contains(out.String(), "╭─ 当前内核") ||
		!strings.Contains(out.String(), "Xray-core") ||
		!strings.Contains(out.String(), "[已安装]") ||
		!strings.Contains(out.String(), "Xray 25.1.1") {
		t.Fatalf("core menu missing version card: %q", out.String())
	}
}

func TestCoreMenuDisplaysSavedUpdateChannel(t *testing.T) {
	for _, core := range []string{domain.CoreSingBox, domain.CoreXray} {
		for _, tt := range []struct{ name, saved, label string }{
			{"default", "", "稳定版"},
			{"stable", system.InstallChannelStable, "稳定版"},
			{"development", system.InstallChannelBeta, "开发版"},
			{"invalid preference", "invalid", "无法读取"},
		} {
			t.Run(core+"/"+tt.name, func(t *testing.T) {
				layout := system.Layout{Root: t.TempDir()}
				if tt.saved == "invalid" {
					if err := system.AtomicWrite(layout.InstallPreferencesPath(core), []byte("{"), 0600); err != nil {
						t.Fatal(err)
					}
				} else if tt.saved != "" {
					if err := (system.InstallPreferencesStore{Layout: layout}).SaveChannel(core, tt.saved); err != nil {
						t.Fatal(err)
					}
				}
				var out bytes.Buffer
				c := &commandSet{app: &app.App{
					Registry: provider.NewRegistry(singbox.New(), xray.New()),
					Runner:   installedVersionRunner{}, Layout: layout,
				}, out: &out}
				c.printCoreMenu(context.Background(), core)
				if !strings.Contains(out.String(), "│ 更新渠道  ["+tt.label+"]") {
					t.Fatalf("saved update channel not displayed: %q", out.String())
				}
				if tt.saved != "invalid" {
					out.Reset()
					c.out = system.NewColorWriter(&out, true)
					c.printCoreMenu(context.Background(), core)
					if !strings.Contains(out.String(), "\x1b[38;5;208m["+tt.label+"]\x1b[0m") {
						t.Fatalf("update channel not colored orange: %q", out.String())
					}
				}
			})
		}
	}
}

func TestCoreMenuAlignsAndDimsDescriptions(t *testing.T) {
	var plain bytes.Buffer
	(&commandSet{out: &plain}).printCoreMenu(context.Background(), domain.CoreSingBox)
	wantColumn := -1
	for _, line := range strings.Split(plain.String(), "\n") {
		separator := strings.Index(line, "-- ")
		if separator < 0 {
			continue
		}
		column := menuDisplayWidth(line[:separator])
		if wantColumn < 0 {
			wantColumn = column
		} else if column != wantColumn {
			t.Fatalf("description column=%d, want %d: %q", column, wantColumn, line)
		}
	}
	if wantColumn < 0 {
		t.Fatalf("menu has no descriptions: %q", plain.String())
	}

	var colored bytes.Buffer
	(&commandSet{out: system.NewColorWriter(&colored, true)}).printCoreMenu(context.Background(), domain.CoreSingBox)
	if !strings.Contains(colored.String(), "\x1b[90m-- 安装内核或升级版本\x1b[0m") {
		t.Fatalf("menu description is not gray: %q", colored.String())
	}
}

func TestSplitMenuChoiceLabelKeepsNestedDescriptionParens(t *testing.T) {
	title, description := splitMenuChoiceLabel("warning（警告及错误（默认））")
	if title != "warning" || description != "警告及错误（默认）" {
		t.Fatalf("title=%q description=%q", title, description)
	}
}

func TestMenuChoicesAlignAndSeparateDescriptions(t *testing.T) {
	var out bytes.Buffer
	c := &commandSet{out: &out}
	c.printMenuChoice("1", "生成/更新配置（完整覆盖现有配置，不合并原配置）")
	c.printMenuChoice("2", "查看配置")
	c.printMenuChoice("0/q", "返回")
	want := "  1   生成/更新配置         -- 完整覆盖现有配置，不合并原配置\n" +
		"  2   查看配置\n" +
		"  0/q 返回\n"
	if got := out.String(); got != want {
		t.Fatalf("menu output=%q, want %q", got, want)
	}
}

func TestCoreMenusUseGlobalPageHeader(t *testing.T) {
	for _, core := range []string{domain.CoreXray, domain.CoreSingBox} {
		var out bytes.Buffer
		c := &commandSet{out: &out, currentVersion: "v1.2.3"}
		c.printCoreMenu(context.Background(), core)
		for _, want := range []string{
			"╭─ ProxyForge  ›  " + core,
			proxyForgeHeaderRule,
		} {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("core=%s menu output=%q, missing %q", core, out.String(), want)
			}
		}
	}
}

type menuTerminalBuffer struct{ bytes.Buffer }

func (*menuTerminalBuffer) IsTerminal() bool { return true }

// Limit reads so simulated terminal input is not treated as a multiline paste.
type menuByteReader struct{ io.Reader }

func (r menuByteReader) Read(p []byte) (int, error) { return r.Reader.Read(p[:1]) }

func TestCoreMenuReturnsDirectlyFromInstallPage(t *testing.T) {
	t.Setenv("TERM", "xterm")
	input, err := os.Open("/dev/null")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	for _, core := range []string{domain.CoreSingBox, domain.CoreXray} {
		for _, back := range []string{"0", "q", "Q"} {
			t.Run(core+"/"+back, func(t *testing.T) {
				var out menuTerminalBuffer
				c := &commandSet{
					in: input, out: &out,
					reader: bufio.NewReader(menuByteReader{strings.NewReader("1\n" + back + "\n0\n")}),
				}
				if !c.interactiveUI() {
					t.Fatal("test must exercise terminal pause behavior")
				}
				if err := c.coreMenu(context.Background(), core); err != nil {
					t.Fatalf("return consumed input intended for the parent menu: %v", err)
				}
				if strings.Contains(out.String(), "按回车返回菜单") || strings.Contains(out.String(), "已取消安装/升级") {
					t.Fatalf("return unexpectedly paused or reported a cancellation: %q", out.String())
				}
				if strings.Count(out.String(), "安装/升级") != 2 {
					t.Fatalf("parent menu was not shown again: %q", out.String())
				}
			})
		}
	}
}

func TestSelectCoreUsesNumericChoice(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "xray", input: "1\n", want: "xray"},
		{name: "xray default", input: "\n", want: "xray"},
		{name: "sing-box", input: "2\n", want: "sing-box"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			c := &commandSet{reader: bufio.NewReader(strings.NewReader(tt.input)), out: &out}
			got, selected, err := c.selectCore(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !selected || got != tt.want {
				t.Fatalf("core=%q selected=%v, want %q", got, selected, tt.want)
			}
		})
	}
}

func TestSelectCoreAcceptsQToExit(t *testing.T) {
	var out bytes.Buffer
	c := &commandSet{
		reader:         bufio.NewReader(strings.NewReader("q\n")),
		out:            &out,
		currentVersion: "v1.2.6",
	}
	core, selected, err := c.selectCore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if selected || core != "" {
		t.Fatalf("core=%q selected=%v, want exit", core, selected)
	}
	if !strings.Contains(out.String(), "  1   Xray-core         [未安装]") ||
		!strings.Contains(out.String(), "  2   sing-box          [未安装]") ||
		!strings.Contains(out.String(), "  3   清理全部卸载残留") ||
		!strings.Contains(out.String(), "  0/q 退出") ||
		!strings.Contains(out.String(), "❯ 请选择 [1]：") {
		t.Fatalf("menu style output=%q", out.String())
	}
}

func TestSelectCoreShowsInstallStatus(t *testing.T) {
	a := &app.App{
		Registry:  provider.NewRegistry(singbox.New(), xray.New()),
		RootCheck: func() error { return nil },
		LookPath: func(name string) (string, error) {
			if name == "xray" {
				return "/usr/bin/xray", nil
			}
			return "", exec.ErrNotFound
		},
		Services: system.ServiceManager{Runner: installedUnitRunner{}},
	}
	var out bytes.Buffer
	c := &commandSet{
		app:    a,
		reader: bufio.NewReader(strings.NewReader("q\n")),
		out:    &out,
	}
	if _, _, err := c.selectCore(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  1   Xray-core         [已安装]") {
		t.Fatalf("installed xray status missing: %q", out.String())
	}
	if !strings.Contains(out.String(), "  2   sing-box          [未安装]") {
		t.Fatalf("missing sing-box status: %q", out.String())
	}
	if strings.Contains(out.String(), "Xray（Docker）") {
		t.Fatalf("native menu retained the Docker entry: %q", out.String())
	}
}

func TestSelectCoreColorsInstallStatus(t *testing.T) {
	a := &app.App{
		Registry:  provider.NewRegistry(singbox.New(), xray.New()),
		RootCheck: func() error { return nil },
		LookPath: func(name string) (string, error) {
			if name == "xray" {
				return "/usr/bin/xray", nil
			}
			return "", exec.ErrNotFound
		},
		Services: system.ServiceManager{Runner: installedUnitRunner{}},
	}
	var out bytes.Buffer
	c := &commandSet{
		app:    a,
		reader: bufio.NewReader(strings.NewReader("q\n")),
		out:    system.NewColorWriter(&out, true),
	}
	if _, _, err := c.selectCore(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "\x1b[38;5;208m[已安装]\x1b[0m") {
		t.Fatalf("installed status should use theme orange: %q", got)
	}
	if !strings.Contains(got, "\x1b[90m[未安装]\x1b[0m") {
		t.Fatalf("missing status should be gray: %q", got)
	}
}

func TestMenuCanReturnFromCoreSelection(t *testing.T) {
	var out, errOut bytes.Buffer
	c := &commandSet{
		reader:         bufio.NewReader(strings.NewReader("1\n0\n0\n")),
		out:            &out,
		errOut:         &errOut,
		currentVersion: "v1.2.3",
	}
	if err := c.menu(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "│ 双内核代理管理器  [版本 v1.2.3]") != 2 {
		t.Fatalf("core selector was not shown twice: %q", out.String())
	}
	if strings.Count(out.String(), proxyForgeHeaderRule) != 4 {
		t.Fatalf("global page header rule count is incorrect: %q", out.String())
	}
	if !strings.Contains(out.String(), "ProxyForge  ›  xray") || !strings.Contains(out.String(), "安装/升级") || !strings.Contains(out.String(), "服务端配置") {
		t.Fatalf("core menu missing: %q", out.String())
	}
	if !strings.Contains(out.String(), "已退出 ProxyForge") {
		t.Fatalf("missing exit message: %q", out.String())
	}
	if strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("redirected menu output contains ANSI controls: %q", out.String())
	}
}

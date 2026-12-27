package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"proxyforge/internal/app"
	"proxyforge/internal/domain"
	"proxyforge/internal/install"
	"proxyforge/internal/provider"
	"proxyforge/internal/system"
)

const proxyForgeHeaderRule = "╰──────────────────────────────────────────────"

const menuDescriptionColumn = 22

const menuStatusColumn = 18

func (c *commandSet) menu(ctx context.Context) error {
	for {
		core, selected, err := c.selectCore(ctx)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if !selected {
			system.WriteDetail(c.out, "退出程序", "已退出 ProxyForge。")
			return nil
		}
		if err := c.coreMenu(ctx, core); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (c *commandSet) coreMenu(ctx context.Context, core string) error {
	draw := func() {
		c.clearScreen()
		c.printCoreMenu(ctx, core)
	}
	for {
		draw()
		choice, err := c.chooseMenuKey("请选择", []string{"1", "2", "3", "u"}, "", draw)
		if err != nil {
			return err
		}
		if choice == "" {
			return nil
		}

		c.clearScreen()
		shouldPause := true
		switch choice {
		case "1":
			shouldPause = false
			err = c.installMenu(ctx, core)
		case "2":
			shouldPause = false
			err = c.serverConfigMenu(ctx, core)
		case "3":
			shouldPause = false
			err = c.clientMenu(ctx, core)
		case "u":
			var confirmed bool
			confirmed, err = c.confirmUninstall(core)
			if err == nil && confirmed {
				err = c.app.Uninstall(ctx, core, install.Options{Confirm: c.confirm})
			} else if err == nil {
				system.WriteDetail(c.out, "取消操作", "%s", "已取消卸载。")
			}
		}
		if errors.Is(err, errReturnToMenu) {
			continue
		}
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			return err
		}
		if err != nil {
			c.printMenuError(err)
		}
		if shouldPause {
			c.pauseForMenu()
		}
	}
}

func (c *commandSet) serverConfigMenu(ctx context.Context, core string) error {
	draw := func() {
		c.clearScreen()
		c.printPageHeader(core, "服务端配置")
		c.printModifyConfigCard(ctx, core)
		c.printMenuSection("配置管理")
		c.printMenuChoice("1", "生成/更新配置（完整覆盖现有配置，不合并原配置）")
		c.printMenuChoice("2", "修改配置（DNS、出站 IP、重置节点与 SNI 检测）")
		fmt.Fprintln(c.out)
		c.printMenuSection("运行维护")
		c.printMenuChoice("3", "服务管理（启动、停止、状态与日志）")
		c.printMenuChoice("4", "日志级别（调整内核日志详细程度）")
		fmt.Fprintln(c.out)
		c.printMenuSection("线路与账号")
		c.printMenuChoice("5", "中转与落地配置（同端口按用户分流）")
		if core == domain.CoreXray {
			c.printMenuChoice("6", "专用运行用户（修复 systemd 的 nobody 安全警告）")
		}
		fmt.Fprintln(c.out)
		c.printMenuSection("快捷操作")
		c.printMenuShortcut("v", "查看配置（显示当前 JSON，含敏感凭据）")
		c.printMenuShortcut("e", "编辑配置（vim / nano / vi）")
		c.printMenuExit("返回")
	}
	keys := []string{"1", "2", "3", "4", "5", "v", "e"}
	if core == domain.CoreXray {
		keys = append(keys, "6")
	}
	for {
		draw()
		choice, err := c.chooseMenuKey("请选择", keys, "", draw)
		if err != nil {
			return err
		}
		if choice == "" {
			return nil
		}

		c.clearScreen()
		shouldPause := true
		switch choice {
		case "1":
			o := domain.GenerateOptions{}
			err = c.app.CheckCoreInstalled(ctx, core)
			if err == nil {
				err = c.confirmServerConfigOverwrite(core, true)
			}
			if errors.Is(err, errReturnToMenu) {
				system.WriteDetail(c.out, "取消操作", "%s", "已取消生成服务端配置，返回服务端配置菜单。")
				continue
			}
			if err == nil {
				err = c.fillGenerate(ctx, core, &o)
			}
			if err == nil {
				err = c.runGenerate(ctx, core, o)
			}
			if errors.Is(err, errReturnToMenu) {
				system.WriteDetail(c.out, "取消操作", "%s", "已取消生成服务端配置。")
				continue
			}
		case "v":
			var b []byte
			b, err = c.app.ServerConfig(core)
			if err == nil {
				// ServerConfig may emit progress on stderr. Clear once more after the
				// read so merged terminal streams cannot split the displayed JSON.
				c.clearScreen()
				c.printPageHeader(core, "查看服务端配置")
				fmt.Fprintln(c.out, "警告：当前服务端配置可能包含 UUID、REALITY 私钥等敏感信息，请勿泄露。")
				fmt.Fprintln(c.out, "----------------------------------------")
				_, err = c.out.Write(b)
				if err == nil && len(b) > 0 && b[len(b)-1] != '\n' {
					fmt.Fprintln(c.out)
				}
			}
		case "2":
			shouldPause = false
			err = c.modifyConfigMenu(ctx, core)
		case "e":
			err = c.editServerConfig(ctx, core)
		case "4":
			err = c.logLevelMenu(ctx, core)
			if errors.Is(err, errReturnToMenu) {
				continue
			}
		case "3":
			shouldPause = false
			err = c.serviceMenu(ctx, core)
		case "5":
			shouldPause = false
			err = c.linkMenu(ctx, core)
		case "6":
			err = c.dedicatedXrayServiceUser(ctx)
			if errors.Is(err, errReturnToMenu) {
				continue
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			return err
		}
		if err != nil {
			c.printMenuError(err)
		}
		if shouldPause {
			c.pauseForMenu()
		}
	}
}
func (c *commandSet) modifyConfigMenu(ctx context.Context, core string) error {
	for {
		tlsMode := false
		hasFallback := c.coreHasFallback(core)
		if c.app != nil {
			if node, err := c.app.Store.Load(core); err == nil {
				tlsMode = node.IsTLS()
			}
		}
		dnsChoice := 5
		if hasFallback {
			dnsChoice = 6
		}
		guardChoice := 0
		if hasFallback && !tlsMode {
			guardChoice = dnsChoice + 1
		}
		keys := []string{"1", "2", "3", "4"}
		if hasFallback {
			keys = append(keys, "5")
		}
		keys = append(keys, strconv.Itoa(dnsChoice))
		if guardChoice > 0 {
			keys = append(keys, strconv.Itoa(guardChoice))
		}
		if !tlsMode {
			keys = append(keys, "t")
		}
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "修改配置")
			c.printModifyConfigCard(ctx, core)
			c.printMenuSection("访问与凭据")
			c.printMenuChoice("1", "访问控制（白名单、黑名单与仅允许白名单）")
			if tlsMode {
				c.printMenuChoice("2", "重置 UUID（保留 TLS 证书）")
				c.printMenuChoice("3", "重新生成 TLS 证书（保留 UUID）")
			} else {
				c.printMenuChoice("2", "重置节点凭证（UUID、REALITY 密钥和 short ID；保留 SNI/target）")
				c.printMenuChoice("3", "重置 SNI/target（保留节点凭证）")
			}
			fmt.Fprintln(c.out)
			c.printMenuSection("网络设置")
			c.printMenuChoice("4", "出站 IP（优先或仅使用 IPv4 / IPv6）")
			if hasFallback {
				c.printMenuChoice("5", "回落 IP（回落访问目标站的 IPv4 / IPv6）")
			}
			c.printMenuChoice(strconv.Itoa(dnsChoice), "DNS 设置（系统 DNS、明文 DNS 或 DoH）")
			if guardChoice > 0 {
				fmt.Fprintln(c.out)
				c.printMenuSection("回落防护")
				c.printMenuChoice(strconv.Itoa(guardChoice), "回落防护设置（严格模式、HTTP Host 限制）")
			}
			if !tlsMode {
				fmt.Fprintln(c.out)
				c.printMenuSection("快捷操作")
				c.printMenuShortcut("t", "REALITY SNI 候选检测（重新测试，不修改配置）")
			}
			c.printMenuExit("返回")
		}
		draw()
		choice, err := c.chooseMenuKey("请选择", keys, "", draw)
		if err != nil {
			return err
		}
		if choice == "" {
			return nil
		}

		c.clearScreen()
		shouldPause := true
		switch {
		case choice == "1":
			shouldPause = false
			err = c.accessPolicyMenu(ctx, core)
		case choice == "2":
			err = c.resetChoice(ctx, core, 2)
		case choice == "3":
			err = c.resetChoice(ctx, core, 1)
		case choice == "4":
			err = c.outboundIPMenu(ctx, core)
		case hasFallback && choice == "5":
			err = c.fallbackIPMenu(ctx, core)
		case choice == strconv.Itoa(guardChoice) && guardChoice > 0:
			shouldPause = false
			err = c.fallbackGuardMenu(ctx, core)
		case choice == strconv.Itoa(dnsChoice):
			err = c.dnsSettingsMenu(ctx, core)
		case choice == "t":
			shouldPause = false
			err = c.retestSNICandidates(ctx, core)
		}
		if errors.Is(err, errReturnToMenu) {
			continue
		}
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			return err
		}
		if err != nil {
			c.printMenuError(err)
		}
		if shouldPause || err != nil {
			c.pauseForMenu()
		}
	}
}
func (c *commandSet) selectCore(ctx context.Context) (string, bool, error) {
	draw := func() {
		c.clearScreen()
		c.printProxyForgeHeader()
		c.printMenuSection("选择内核")
		c.printMenuStatusChoice("1", "Xray-core", c.coreInstalled(ctx, domain.CoreXray))
		c.printMenuStatusChoice("2", "sing-box", c.coreInstalled(ctx, domain.CoreSingBox))
		fmt.Fprintln(c.out)
		c.printMenuSection("快捷操作")
		c.printMenuShortcut("c", "清理全部卸载残留（两个原生内核均已卸载后使用）")
		c.printMenuExit("退出（Ctrl+C）")
	}
	for {
		draw()
		choice, err := c.chooseMenuKey("请选择", []string{"1", "2", "c"}, "1", draw)
		if err != nil {
			return "", false, err
		}
		switch choice {
		case "1":
			return domain.CoreXray, true, nil
		case "2":
			return domain.CoreSingBox, true, nil
		case "c":
			confirmed, err := c.confirmCleanup("all")
			if errors.Is(err, errReturnToMenu) || (err == nil && !confirmed) {
				continue
			}
			if err != nil {
				return "", false, err
			}
			if err := c.app.Cleanup(ctx, "all"); err != nil {
				c.printMenuError(err)
			}
			c.pauseForMenu()
		default:
			return "", false, nil
		}
	}
}

func (c *commandSet) coreInstalled(ctx context.Context, core string) bool {
	if c.app == nil {
		return false
	}
	return c.app.CheckCoreInstalled(ctx, core) == nil
}

func (c *commandSet) printCoreMenu(ctx context.Context, core string) {
	c.printPageHeader(core)
	c.printCoreStatusCard(ctx, core)
	c.printMenuSection("常用")
	c.printMenuChoice("1", "安装/升级（安装内核或升级版本）")
	c.printMenuChoice("2", "服务端配置（生成、修改、查看与服务管理）")
	c.printMenuChoice("3", "客户端配置（显示普通节点或中转节点配置）")
	fmt.Fprintln(c.out)
	c.printMenuSection("快捷操作")
	c.printMenuShortcut("u", "卸载并清理（删除内核和数据，已卸载时仍会清理）")
	c.printMenuExit("返回")
}

func (c *commandSet) printModifyConfigCard(ctx context.Context, core string) {
	var status app.ModifyConfigStatus
	if c.app != nil {
		status = c.app.ModifyConfigStatus(ctx, core)
	}
	var rows [][2]string
	serviceUser := strings.TrimSpace(status.ServiceUser)
	if serviceUser == "" {
		serviceUser = "无法读取"
	}
	rows = append(rows, [2]string{"运行用户", serviceUser})
	rows = append(rows,
		[2]string{"日志级别", modifyConfigValue(status.HasConfig, status.LogLevel, func() string { return logLevelCardDisplay(core, status.LogLevel) })},
		[2]string{"服务状态", serviceStatusCardDisplay(status)},
		[2]string{"中转", relayCardDisplay(status.HasConfig || status.SNI != "", status.RelayKnown, status.RelayTotal, status.RelayEnabled)},
		[2]string{"落地", relayCardDisplay(status.HasConfig || status.SNI != "", status.LandingKnown, status.LandingTotal, status.LandingEnabled)},
		[2]string{"DNS 设置", modifyConfigValue(status.HasConfig, status.DNS, func() string { return dnsCardDisplay(core, status.DNS, status.DNSServers) })},
		[2]string{"出站 IP", modifyConfigValue(status.HasConfig, status.OutboundIP, func() string { return outboundIPCardDisplay(core, status.OutboundIP) })},
	)
	if status.HasFallback {
		rows = append(rows, [2]string{
			"回落 IP", modifyConfigValue(status.HasConfig, status.FallbackIP, func() string { return outboundIPCardDisplay(core, status.FallbackIP) }),
		})
	}
	hasNode := status.HasConfig || status.SNI != ""
	if status.Security != domain.LandingSecurityTLS {
		rows = append(rows,
			[2]string{"SNI 防护", sniGuardCardDisplay(hasNode, status.HasFallback)},
			[2]string{"严格模式", strictModeCardDisplay(hasNode, status.HasFallback, status.StrictMatch)},
			[2]string{"HTTP Host", httpHostCardDisplay(hasNode, status.HasFallback, status.HTTPHostRestrict)},
		)
	} else {
		rows = append(rows, [2]string{"节点协议", landingProtocolLabel(status.Security)}, [2]string{"证书验证", "固定指纹"})
	}
	sni := strings.TrimSpace(status.SNI)
	if sni == "" {
		sni = "未生成"
	}
	if status.Security != "" {
		rows = append(rows, [2]string{"访问模式", accessModeLabel(status.AccessMode)}, [2]string{"访问名单", fmt.Sprintf("白名单 %d 条 · 黑名单 %d 条", status.WhiteEntries, status.BlackEntries)})
	}
	rows = append(rows, [2]string{"端口", portCardDisplay(status)})
	rows = append(rows, [2]string{"SNI", sni})
	c.printLabeledCard("当前配置", rows)
}

func (c *commandSet) printLabeledCard(title string, rows [][2]string) {
	system.WriteLabeledCard(c.out, title, rows)
}

func modifyConfigValue(hasConfig bool, raw string, display func() string) string {
	if raw == "" {
		if hasConfig {
			return "无法读取"
		}
		return "未生成"
	}
	return display()
}

func logLevelCardDisplay(core, level string) string {
	title, description := splitMenuChoiceLabel(logLevelDisplay(core, level))
	if description == "" {
		return title
	}
	return title + "  -- " + description
}

func enabledCardDisplay(hasNode bool, enabled bool) string {
	if !hasNode {
		return "未生成"
	}
	if enabled {
		return "已开启"
	}
	return "未开启"
}

func sniGuardCardDisplay(hasNode, enabled bool) string {
	status := enabledCardDisplay(hasNode, enabled)
	if !hasNode {
		return status
	}
	if enabled {
		return status + "  -- 按 SNI 域名规则限制回落"
	}
	return status + "  -- 不检查回落 SNI 域名"
}

func strictModeCardDisplay(hasNode, hasFallback, strict bool) string {
	status := enabledCardDisplay(hasNode, hasFallback && strict)
	if !hasNode {
		return status
	}
	if !hasFallback {
		return status + "  -- 未启用 SNI 防护"
	}
	if strict {
		return status + "  -- 仅允许完整 SNI 域名"
	}
	return status + "  -- 允许 SNI 域名及其子域名"
}

func relayCardDisplay(hasNode, known bool, total, enabled int) string {
	if !hasNode {
		return "未生成"
	}
	if !known {
		return "无法读取"
	}
	if total < 0 {
		total = 0
	}
	if enabled < 0 {
		enabled = 0
	}
	if enabled > total {
		enabled = total
	}
	if enabled == 0 {
		if total == 0 {
			return "未开启  -- 0 条规则"
		}
		return fmt.Sprintf("未开启  -- 0 条启用 · %d 条已停用", total)
	}
	if enabled == total {
		return fmt.Sprintf("已开启  -- %d 条规则", enabled)
	}
	return fmt.Sprintf("已开启  -- %d 条规则 · %d 条已停用", enabled, total-enabled)
}

func portCardDisplay(status app.ModifyConfigStatus) string {
	if status.Port < 1 || status.Port > 65535 {
		if status.HasConfig || status.SNI != "" {
			return "无法读取"
		}
		return "未生成"
	}
	return strconv.Itoa(status.Port)
}

func httpHostCardDisplay(hasNode, hasFallback, restrict bool) string {
	if !hasNode {
		return "未生成"
	}
	if !hasFallback {
		return "未开启  -- 未启用 SNI 防护"
	}
	if restrict {
		return "已开启  -- 按 SNI 域名规则检查明文 Host"
	}
	return "不限制  -- 不检查明文 HTTP Host"
}

func serviceStatusCardDisplay(status app.ModifyConfigStatus) string {
	if !status.ServiceKnown {
		return "无法读取"
	}
	if status.ServiceActive {
		return "运行中"
	}
	if status.ServiceDetail == "failed" {
		return "已失败"
	}
	return "已停止"
}

func dnsCardDisplay(core, profile string, servers []string) string {
	label := dnsCardProfile(core, profile)
	if len(servers) == 0 {
		return label
	}
	return label + " · " + strings.Join(servers, ", ")
}

func dnsCardProfile(core, profile string) string {
	switch profile {
	case provider.DNSProfileSystem:
		return "系统 DNS（推荐）"
	case provider.DNSProfilePublicCloudflare, provider.DNSProfileCloudflare:
		return "Cloudflare DNS"
	case provider.DNSProfilePublicGoogle, provider.DNSProfileGoogle:
		return "Google DNS"
	case provider.DNSProfileDoHCloudflare:
		return "Cloudflare DoH"
	case provider.DNSProfileDoHGoogle:
		return "Google DoH"
	case "none":
		return "未配置内核 DNS"
	case "implicit-system":
		return "隐式系统 DNS"
	case "custom":
		return "自定义 DNS"
	default:
		return dnsProfileDisplay(core, profile)
	}
}

func outboundIPCardDisplay(core, strategy string) string {
	if strategy == provider.OutboundIPUnset {
		return outboundIPChoiceLabel(core, strategy)
	}
	return outboundIPDisplay(strategy)
}

func (c *commandSet) printCoreStatusCard(ctx context.Context, core string) {
	version := c.coreVersionLabel(ctx, core)
	installed := version != "未安装"
	name := coreDisplayName(core)
	padding := menuStatusColumn - menuDisplayWidth(name)
	if padding < 2 {
		padding = 2
	}
	status := "[未安装]"
	if installed {
		status = "[已安装]"
	}
	fmt.Fprintln(c.out, "╭─ 当前内核")
	fmt.Fprintf(c.out, "│ %s%s%s\n", name, strings.Repeat(" ", padding), status)
	if installed {
		fmt.Fprintf(c.out, "│ %s\n", version)
	}
	channel, err := c.app.PreferredInstallChannel(core)
	channelLabel := "稳定版"
	if err != nil {
		channelLabel = "无法读取"
	} else if channel == system.InstallChannelBeta {
		channelLabel = "开发版"
	}
	fmt.Fprintf(c.out, "│ 更新渠道  [%s]\n", channelLabel)
	fmt.Fprintln(c.out, proxyForgeHeaderRule)
	fmt.Fprintln(c.out)
}

func (c *commandSet) coreVersionLabel(ctx context.Context, core string) string {
	if c.app == nil {
		return "未安装"
	}
	if version := c.app.CoreVersion(ctx, core); version != "" {
		return version
	}
	return "未安装"
}

func coreDisplayName(core string) string {
	switch core {
	case domain.CoreXray:
		return "Xray-core"
	case domain.CoreSingBox:
		return "sing-box"
	default:
		return core
	}
}

func (c *commandSet) printProxyForgeHeader() {
	fmt.Fprintln(c.out, "╭─ ProxyForge")
	fmt.Fprintf(c.out, "│ 双内核代理管理器  [版本 %s]\n", displayCurrentVersion(c.currentVersion))
	fmt.Fprintln(c.out, proxyForgeHeaderRule)
	fmt.Fprintln(c.out)
}

func (c *commandSet) printPageHeader(parts ...string) {
	clean := make([]string, 0, len(parts)+1)
	clean = append(clean, "ProxyForge")
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			clean = append(clean, part)
		}
	}
	fmt.Fprintf(c.out, "╭─ %s\n", strings.Join(clean, "  ›  "))
	fmt.Fprintln(c.out, proxyForgeHeaderRule)
	fmt.Fprintln(c.out)
}

func (c *commandSet) printMenuSection(label string) {
	label = strings.TrimSpace(label)
	if label == "" {
		return
	}
	fmt.Fprintln(c.out, system.Style(c.out, system.StyleBoldOrange, label))
	fmt.Fprintln(c.out)
}

func (c *commandSet) printMenuChoice(key, label string) {
	title, description := splitMenuChoiceLabel(label)
	var line strings.Builder
	fmt.Fprintf(&line, "  %-3s %s", key, title)
	if description != "" {
		padding := menuDescriptionColumn - menuDisplayWidth(title)
		if padding < 2 {
			padding = 2
		}
		fmt.Fprintf(&line, "%s-- %s", strings.Repeat(" ", padding), description)
	}
	fmt.Fprintln(c.out, line.String())
}

func (c *commandSet) printMenuShortcut(key, label string) {
	c.printMenuChoice(key, label)
}

func (c *commandSet) printMenuExit(label string) {
	fmt.Fprintf(c.out, "\n  %-3s %s\n\n", "0/q", strings.TrimSpace(label))
}

func (c *commandSet) printMenuStatusChoice(key, title string, installed bool) {
	status := "[未安装]"
	if installed {
		status = "[已安装]"
	}
	c.printMenuBadgeChoice(key, title, status)
}

func (c *commandSet) printMenuBadgeChoice(key, title, badge string) {
	padding := menuStatusColumn - menuDisplayWidth(title)
	if padding < 2 {
		padding = 2
	}
	fmt.Fprintf(c.out, "  %-3s %s%s%s\n", key, title, strings.Repeat(" ", padding), badge)
}

func menuDisplayWidth(value string) int { return system.DisplayWidth(value) }

func isWideMenuRune(r rune) bool { return system.IsWideRune(r) }

func splitMenuChoiceLabel(label string) (string, string) {
	label = strings.TrimSpace(label)
	if !strings.HasSuffix(label, "）") {
		return label, ""
	}
	start := strings.Index(label, "（")
	if start <= 0 {
		return label, ""
	}
	title := strings.TrimSpace(label[:start])
	description := strings.TrimSpace(strings.TrimSuffix(label[start+len("（"):], "）"))
	if title == "" || description == "" {
		return label, ""
	}
	return title, description
}

func displayCurrentVersion(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return "unknown"
	}
	return version
}

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"proxyforge/internal/app"
	"proxyforge/internal/domain"
	"proxyforge/internal/system"
)

func (c *commandSet) landingCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "landing", Short: "管理供中转机连接的落地接入"}
	cmd.AddCommand(c.landingAddCommand(), c.landingListCommand(), c.landingExportCommand(),
		c.landingToggleCommand("enable", true), c.landingToggleCommand("disable", false),
		c.landingRotateCommand(), c.landingRemoveCommand())
	return cmd
}

func (c *commandSet) landingAddCommand() *cobra.Command {
	var output string
	var force bool
	var security string
	cmd := &cobra.Command{Use: "add <sing-box|xray> <name>", Short: "创建落地接入并输出可复制的连接文本", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		opts := app.LandingAddOptions{Security: security}
		if _, err := c.app.AddLandingAccessWithOptions(cmd.Context(), args[0], args[1], opts); err != nil {
			return err
		}
		b, err := c.app.ExportLandingBundle(args[0], args[1], output, force)
		if err != nil {
			return fmt.Errorf("落地接入已创建，但生成连接文本失败（可稍后执行 landing export）：%w", err)
		}
		if output == "" {
			_, err = c.out.Write(b)
		} else {
			system.WriteDetail(c.out, "导出结果", "落地连接文件已安全写入 %s（0600）", output)
		}
		return err
	}}
	cmd.Flags().StringVarP(&output, "output", "o", "", "兼容选项：将连接文本写入文件（默认输出到终端）")
	cmd.Flags().BoolVar(&force, "force", false, "覆盖已有输出文件")
	cmd.Flags().StringVar(&security, "security", domain.LandingSecurityCurrent, "落地接入：current 复用当前主入站，reality 复用 REALITY 主入站，tls 创建独立 TLS 入站")
	return cmd
}

func (c *commandSet) landingListCommand() *cobra.Command {
	return &cobra.Command{Use: "list <sing-box|xray>", Short: "列出落地接入", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		items, err := c.app.LandingAccesses(args[0])
		if err != nil {
			return err
		}
		if len(items) == 0 {
			fmt.Fprintln(c.out, "尚未配置落地接入。")
			return nil
		}
		for _, item := range items {
			security := domain.NormalizeLandingSecurity(item.Security)
			endpoint := "当前 " + strings.ToUpper(security) + " 入站"
			if security == domain.LandingSecurityTLS && !item.UsesPrimaryInbound() {
				endpoint = fmt.Sprintf("TLS :%d", item.Port)
			}
			fmt.Fprintf(c.out, "%s\t%s\t%s\t%s\t%s\n", item.Name, item.UserName, security, endpoint, enabledLabel(item.Enabled))
		}
		return nil
	}}
}

func (c *commandSet) landingExportCommand() *cobra.Command {
	var output string
	var force bool
	cmd := &cobra.Command{Use: "export <sing-box|xray> <name>", Aliases: []string{"show"}, Short: "显示可复制的落地连接文本", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		b, err := c.app.ExportLandingBundle(args[0], args[1], output, force)
		if err != nil {
			return err
		}
		if output == "" {
			_, err = c.out.Write(b)
		} else {
			system.WriteDetail(c.out, "导出结果", "落地连接文件已安全写入 %s（0600）", output)
		}
		return err
	}}
	cmd.Flags().StringVarP(&output, "output", "o", "", "兼容选项：将连接文本写入文件（默认输出到终端）")
	cmd.Flags().BoolVar(&force, "force", false, "覆盖已有输出文件")
	return cmd
}

func (c *commandSet) landingToggleCommand(action string, enabled bool) *cobra.Command {
	label := "启用"
	if !enabled {
		label = "停用"
	}
	return &cobra.Command{Use: action + " <sing-box|xray> <name>", Short: label + "落地接入", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		if err := c.app.SetLandingAccessEnabled(cmd.Context(), args[0], args[1], enabled); err != nil {
			return err
		}
		system.WriteDetail(c.out, "更新结果", "落地接入 %s 已%s。", args[1], label)
		return nil
	}}
}

func (c *commandSet) landingRotateCommand() *cobra.Command {
	return &cobra.Command{Use: "rotate <sing-box|xray> <name>", Short: "轮换落地接入 UUID", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		if err := c.requireYes("轮换后使用旧连接文本的中转机将断开"); err != nil {
			return err
		}
		item, err := c.app.RotateLandingAccess(cmd.Context(), args[0], args[1])
		if err == nil {
			system.WriteDetail(c.out, "更新结果", "落地接入 %s 的 UUID 已轮换为 %s，请重新生成并复制连接文本。", args[1], item.UUID)
		}
		return err
	}}
}

func (c *commandSet) landingRemoveCommand() *cobra.Command {
	return &cobra.Command{Use: "remove <sing-box|xray> <name>", Short: "删除落地接入", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		if err := c.requireYes("删除会立即拒绝使用该 UUID 的中转机"); err != nil {
			return err
		}
		if err := c.app.RemoveLandingAccess(cmd.Context(), args[0], args[1]); err != nil {
			return err
		}
		system.WriteDetail(c.out, "更新结果", "落地接入 %s 已删除。", args[1])
		return nil
	}}
}

func (c *commandSet) relayCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "relay", Short: "管理同端口按用户分流的中转线路"}
	cmd.AddCommand(c.relayAddCommand(), c.relayListCommand(), c.relayShowCommand(), c.relayClientCommand(), c.relayUpdateCommand(), c.relayTestCommand(),
		c.relayToggleCommand("enable", true), c.relayToggleCommand("disable", false), c.relayRotateCommand(), c.relayRemoveCommand())
	return cmd
}

func (c *commandSet) relayShowCommand() *cobra.Command {
	return &cobra.Command{Use: "show <sing-box|xray> <name>", Short: "显示中转线路详情（含敏感凭据）", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		items, err := c.app.RelayLinks(args[0])
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.Name != args[1] {
				continue
			}
			b, err := json.MarshalIndent(item, "", "  ")
			if err == nil {
				b = append(b, '\n')
				_, err = c.out.Write(b)
			}
			return err
		}
		return fmt.Errorf("找不到中转线路 %q", args[1])
	}}
}

func (c *commandSet) relayAddCommand() *cobra.Command {
	var upstream string
	var upstreamStdin bool
	var allow bool
	cmd := &cobra.Command{Use: "add <sing-box|xray> <name>", Short: "导入落地连接文本并添加中转线路", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		peer, err := c.readLandingPeerInput(upstream, upstreamStdin)
		if err != nil {
			return err
		}
		link, err := c.app.AddRelayLink(cmd.Context(), args[0], args[1], peer, app.RelayAddOptions{AllowUnreachable: allow})
		if err == nil {
			system.WriteDetail(c.out, "更新结果", "中转线路 %s 已启用；客户端用户为 %s。", link.Name, link.UserName)
		}
		return err
	}}
	cmd.Flags().StringVar(&upstream, "upstream", "", "兼容选项：从落地连接文件读取")
	cmd.Flags().BoolVar(&upstreamStdin, "upstream-stdin", false, "从标准输入读取落地连接文本")
	cmd.Flags().BoolVar(&allow, "allow-unreachable", false, "落地当前不可达时仍保存配置")
	return cmd
}

func (c *commandSet) relayListCommand() *cobra.Command {
	return &cobra.Command{Use: "list <sing-box|xray>", Short: "列出中转线路", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		items, err := c.app.RelayLinks(args[0])
		if err != nil {
			return err
		}
		if len(items) == 0 {
			fmt.Fprintln(c.out, "尚未配置中转线路。")
			return nil
		}
		for _, item := range items {
			userName := item.UserName
			if userName == "" {
				userName = item.Name
			}
			fmt.Fprintf(c.out, "%s\t%s\t%s:%d\t%s\n", userName, domain.RelayOutboundTag(item.Name), item.Upstream.Server, item.Upstream.Port,
				enabledLabel(item.Enabled))
		}
		return nil
	}}
}

func (c *commandSet) relayClientCommand() *cobra.Command {
	var output, format string
	var force bool
	cmd := &cobra.Command{Use: "client <sing-box|xray> <name>", Short: "导出中转线路客户端配置", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		b, err := c.app.RelayClientConfig(cmd.Context(), args[0], args[1], format, output, force)
		if err != nil {
			return err
		}
		if output == "" {
			_, err = c.out.Write(b)
		} else {
			system.WriteDetail(c.out, "导出结果", "客户端配置已安全写入 %s（0600）", output)
		}
		return err
	}}
	cmd.Flags().StringVar(&format, "format", app.ClientFormatNative, "客户端格式：native 或 clash")
	cmd.Flags().StringVarP(&output, "output", "o", "", "写入文件（默认 stdout）")
	cmd.Flags().BoolVar(&force, "force", false, "覆盖已有输出文件")
	return cmd
}

func (c *commandSet) relayUpdateCommand() *cobra.Command {
	var upstream string
	var upstreamStdin bool
	var allow bool
	cmd := &cobra.Command{Use: "update <sing-box|xray> <name>", Short: "使用新的落地连接文本更新线路", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		peer, err := c.readLandingPeerInput(upstream, upstreamStdin)
		if err != nil {
			return err
		}
		if err = c.app.UpdateRelayLink(cmd.Context(), args[0], args[1], peer, app.RelayAddOptions{AllowUnreachable: allow}); err == nil {
			system.WriteDetail(c.out, "更新结果", "中转线路 %s 已更新。", args[1])
		}
		return err
	}}
	cmd.Flags().StringVar(&upstream, "upstream", "", "兼容选项：从新的落地连接文件读取")
	cmd.Flags().BoolVar(&upstreamStdin, "upstream-stdin", false, "从标准输入读取新的落地连接文本")
	cmd.Flags().BoolVar(&allow, "allow-unreachable", false, "落地当前不可达时仍保存配置")
	return cmd
}

func (c *commandSet) relayTestCommand() *cobra.Command {
	return &cobra.Command{Use: "test <sing-box|xray> <name>", Short: "测试落地 TCP 连通性", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		if err := c.app.TestRelayLink(cmd.Context(), args[0], args[1]); err != nil {
			return err
		}
		system.WriteDetail(c.out, "连通性结果", "中转线路 %s 的落地端点 TCP 可达。", args[1])
		return nil
	}}
}

func (c *commandSet) relayToggleCommand(action string, enabled bool) *cobra.Command {
	label := "启用"
	if !enabled {
		label = "停用"
	}
	return &cobra.Command{Use: action + " <sing-box|xray> <name>", Short: label + "中转线路", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		if err := c.app.SetRelayLinkEnabled(cmd.Context(), args[0], args[1], enabled); err != nil {
			return err
		}
		system.WriteDetail(c.out, "更新结果", "中转线路 %s 已%s。", args[1], label)
		return nil
	}}
}

func (c *commandSet) relayRotateCommand() *cobra.Command {
	return &cobra.Command{Use: "rotate <sing-box|xray> <name>", Short: "轮换中转客户端 UUID", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		if err := c.requireYes("轮换后该线路的旧客户端将失效"); err != nil {
			return err
		}
		item, err := c.app.RotateRelayLink(cmd.Context(), args[0], args[1])
		if err == nil {
			system.WriteDetail(c.out, "更新结果", "中转线路 %s 的客户端 UUID 已轮换为 %s。", args[1], item.UUID)
		}
		return err
	}}
}

func (c *commandSet) relayRemoveCommand() *cobra.Command {
	return &cobra.Command{Use: "remove <sing-box|xray> <name>", Short: "删除中转线路", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		if err := c.requireYes("删除会立即使该线路客户端失效"); err != nil {
			return err
		}
		if err := c.app.RemoveRelayLink(cmd.Context(), args[0], args[1]); err != nil {
			return err
		}
		system.WriteDetail(c.out, "更新结果", "中转线路 %s 已删除。", args[1])
		return nil
	}}
}

func (c *commandSet) requireYes(message string) error {
	if c.yes {
		return nil
	}
	return fmt.Errorf("%s；确认后请添加 --yes", message)
}

func enabledLabel(enabled bool) string {
	if enabled {
		return "已启用"
	}
	return "已停用"
}

func (c *commandSet) readLandingPeerInput(path string, fromStdin bool) (domain.LandingPeer, error) {
	path = strings.TrimSpace(path)
	if path != "" && fromStdin {
		return domain.LandingPeer{}, fmt.Errorf("--upstream 和 --upstream-stdin 不能同时使用")
	}
	if fromStdin {
		if c.in == nil {
			return domain.LandingPeer{}, fmt.Errorf("标准输入不可用")
		}
		b, err := io.ReadAll(c.in)
		if err != nil {
			return domain.LandingPeer{}, fmt.Errorf("读取落地连接文本: %w", err)
		}
		return app.ParseLandingBundle(b)
	}
	if path != "" {
		return app.ReadLandingBundle(path)
	}
	return domain.LandingPeer{}, fmt.Errorf("必须提供 --upstream-stdin（推荐）或兼容参数 --upstream")
}

func (c *commandSet) linkMenu(ctx context.Context, core string) error {
	for {
		node, err := c.app.Store.Load(core)
		if err != nil {
			return err
		}
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "中转与落地线路")
			c.printLinkStatusCard(node)
			c.printMenuSection("中转线路")
			c.printMenuChoice("1", "添加中转线路（专用用户流量转发到远程落地）")
			c.printMenuChoice("2", "管理中转线路")
			fmt.Fprintln(c.out)
			c.printMenuSection("落地接入")
			c.printMenuChoice("3", "创建落地接入（允许中转机连接本机）")
			c.printMenuChoice("4", "管理落地接入")
			fmt.Fprintln(c.out)
			c.printMenuSection("快捷操作")
			c.printMenuShortcut("v", "查看流量关系")
			c.printMenuExit("返回")
		}
		draw()
		choice, err := c.chooseMenuKey("请选择", []string{"1", "2", "3", "4", "v"}, "", draw)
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
			err = c.addRelayInteractive(ctx, core)
		case "2":
			shouldPause = false
			err = c.manageRelayInteractive(ctx, core)
		case "3":
			err = c.addLandingInteractive(ctx, core)
		case "4":
			shouldPause = false
			err = c.manageLandingInteractive(ctx, core)
		case "v":
			err = c.printLinkGraph(core)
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

func (c *commandSet) printLinkStatusCard(node domain.NodeSpec) {
	relayEnabled := 0
	for _, link := range node.RelayLinks {
		if link.Enabled {
			relayEnabled++
		}
	}
	landingEnabled := 0
	for _, access := range node.LandingAccesses {
		if access.Enabled {
			landingEnabled++
		}
	}
	hasNode := node.Port > 0 || strings.TrimSpace(node.SNI) != ""
	c.printLabeledCard("当前线路", [][2]string{
		{"监听端口", portCardDisplay(app.ModifyConfigStatus{Port: node.Port, HasConfig: hasNode, SNI: node.SNI})},
		{"中转", relayCardDisplay(true, true, len(node.RelayLinks), relayEnabled)},
		{"中转协议", relayProtocolCardDisplay(node.RelayLinks)},
		{"落地", relayCardDisplay(true, true, len(node.LandingAccesses), landingEnabled)},
		{"落地协议", landingProtocolCardDisplay(node.LandingAccesses)},
	})
}

func (c *commandSet) printRelayLinkCard(link domain.RelayLink) {
	userName := link.UserName
	if userName == "" {
		userName = link.Name
	}
	c.printLabeledCard("当前中转", [][2]string{
		{"线路名称", link.Name},
		{"客户端用户", userName},
		{"出站 tag", domain.RelayOutboundTag(link.Name)},
		{"落地地址", fmt.Sprintf("%s:%d", link.Upstream.Server, link.Upstream.Port)},
		{"落地协议", landingProtocolLabel(link.Upstream.Security)},
		{"状态", enabledLabel(link.Enabled)},
	})
}

func (c *commandSet) printLandingAccessCard(access domain.LandingAccess) {
	userName := access.UserName
	if userName == "" {
		userName = access.Name
	}
	c.printLabeledCard("当前落地", [][2]string{
		{"接入名称", access.Name},
		{"接入用户", userName},
		{"落地协议", landingProtocolLabel(access.Security)},
		{"接入方式", landingAccessEndpoint(access)},
		{"状态", enabledLabel(access.Enabled)},
	})
}

func landingAccessEndpoint(access domain.LandingAccess) string {
	if !access.UsesPrimaryInbound() {
		endpoint := fmt.Sprintf("独立 TLS 端口 %d", access.Port)
		if sni := strings.TrimSpace(access.SNI); sni != "" {
			return endpoint + " · " + sni
		}
		return endpoint
	}
	return "复用当前 " + strings.ToUpper(domain.NormalizeLandingSecurity(access.Security)) + " 入站"
}

func relayProtocolCardDisplay(links []domain.RelayLink) string {
	securities := make([]string, 0, len(links))
	for _, link := range links {
		securities = append(securities, link.Upstream.Security)
	}
	return usedLinkProtocolDisplay(securities)
}

func landingProtocolCardDisplay(accesses []domain.LandingAccess) string {
	securities := make([]string, 0, len(accesses))
	for _, access := range accesses {
		securities = append(securities, access.Security)
	}
	return usedLinkProtocolDisplay(securities)
}

func usedLinkProtocolDisplay(securities []string) string {
	if len(securities) == 0 {
		return "未使用"
	}
	hasReality, hasTLS := false, false
	var others []string
	seenOther := map[string]struct{}{}
	for _, security := range securities {
		switch domain.NormalizeLandingSecurity(security) {
		case domain.LandingSecurityTLS:
			hasTLS = true
		case domain.LandingSecurityReality:
			hasReality = true
		default:
			label := landingProtocolLabel(security)
			if _, exists := seenOther[label]; exists {
				continue
			}
			seenOther[label] = struct{}{}
			others = append(others, label)
		}
	}
	var parts []string
	if hasReality {
		parts = append(parts, landingProtocolLabel(domain.LandingSecurityReality))
	}
	if hasTLS {
		parts = append(parts, landingProtocolLabel(domain.LandingSecurityTLS))
	}
	parts = append(parts, others...)
	return strings.Join(parts, " · ")
}

func landingProtocolLabel(security string) string {
	switch domain.NormalizeLandingSecurity(security) {
	case domain.LandingSecurityTLS:
		return "VLESS + RAW + TLS + Vision"
	case domain.LandingSecurityReality:
		return "VLESS + RAW + REALITY + Vision"
	default:
		return strings.ToUpper(strings.TrimSpace(security))
	}
}

func (c *commandSet) addLandingInteractive(ctx context.Context, core string) error {
	for {
		node, err := c.app.Store.Load(core)
		if err != nil {
			return err
		}
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "创建落地接入")
			c.printMenuSection("选择落地接入协议")
			c.printMenuChoice("1", fmt.Sprintf("使用当前协议（%s，复用端口 %d）", landingProtocolLabel(node.Security), node.Port))
			c.printMenuChoice("2", "创建 VLESS + RAW + TLS + Vision（随机高位独立端口）")
			c.printMenuExit("返回")
		}
		draw()
		protocolChoice, err := c.chooseMenuNumber("请选择落地接入协议", 0, 2, 1, draw)
		if err != nil {
			return err
		}
		if protocolChoice == 0 {
			return errReturnToMenu
		}
		name, err := c.askDefaultCancelable("接入名称", nextLandingAccessName(node))
		if errors.Is(err, errReturnToMenu) {
			continue
		}
		if err != nil {
			return err
		}
		if err = c.app.ValidateLinkNameAvailable(core, name); err != nil {
			return err
		}
		opts := app.LandingAddOptions{Security: domain.LandingSecurityCurrent}
		confirmMessage := "将向当前主入站添加独立接入用户；不新增端口，普通用户路由保持不变，应用时会重启当前服务。"
		if protocolChoice == 2 {
			opts.Security = domain.LandingSecurityTLS
			confirmMessage = "将自动选择 30000–65000 的可用端口并生成 10 年有效的 ECDSA 自签证书；中转机使用连接文本中的指纹固定验证，普通用户和当前主入站保持不变，应用时会重启当前服务。"
		}
		ok, err := c.confirmCancelable(confirmMessage)
		if errors.Is(err, errReturnToMenu) || (err == nil && !ok) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err = c.app.AddLandingAccessWithOptions(ctx, core, name, opts); err != nil {
			return err
		}
		b, err := c.app.ExportLandingBundle(core, name, "", false)
		if err == nil {
			system.WriteDetail(c.out, "创建落地接入", "落地接入已创建。请复制下面完整的 JSON 文本，在中转机的粘贴编辑器中使用：")
			fmt.Fprintln(c.out)
			_, err = c.out.Write(b)
		}
		if err != nil {
			c.printMenuError(err)
		}
		c.pauseForMenu()
	}
}

func nextLandingAccessName(node domain.NodeSpec) string {
	used := map[string]struct{}{}
	add := func(value string) {
		if value = strings.ToLower(strings.TrimSpace(value)); value != "" {
			used[value] = struct{}{}
		}
	}
	add(node.UserName)
	add(node.InboundTag)
	for _, access := range node.LandingAccesses {
		add(access.Name)
		add(access.UserName)
	}
	for _, link := range node.RelayLinks {
		add(link.Name)
		add(link.UserName)
	}
	for index := 1; ; index++ {
		candidate := fmt.Sprintf("relay-%d", index)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

func (c *commandSet) addRelayInteractive(ctx context.Context, core string) error {
	for {
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "添加中转线路")
			c.printMenuSection("选择落地信息来源")
			c.printMenuChoice("1", "打开临时编辑文件并粘贴连接文本（推荐）")
			c.printMenuChoice("2", "手动输入落地连接信息")
			c.printMenuExit("返回")
		}
		draw()
		choice, err := c.chooseMenuNumber("请选择落地信息来源", 0, 2, 1, draw)
		if err != nil {
			return err
		}
		if choice == 0 {
			return errReturnToMenu
		}
		var peer domain.LandingPeer
		if choice == 1 {
			peer, err = c.pasteLandingBundle()
			if errors.Is(err, errReturnToMenu) {
				continue
			}
			if err != nil {
				return err
			}
		} else {
			peer, err = c.askLandingPeer()
			if errors.Is(err, errReturnToMenu) {
				continue
			}
			if err != nil {
				return err
			}
		}
		name, err := c.askDefaultCancelable("线路名称", peer.Name)
		if errors.Is(err, errReturnToMenu) {
			continue
		}
		if err != nil {
			return err
		}
		if err = c.app.ValidateLinkNameAvailable(core, name); err != nil {
			return err
		}
		fmt.Fprintf(c.out, "\n落地：%s:%d · %s · SNI %s\n", peer.Server, peer.Port, strings.ToUpper(domain.NormalizeLandingSecurity(peer.Security)), peer.SNI)
		ok, err := c.confirmCancelable("该线路使用独立 UUID；原有用户继续 direct。落地不可用时线路将失败，不回退本机出口。")
		if errors.Is(err, errReturnToMenu) || (err == nil && !ok) {
			continue
		}
		if err != nil {
			return err
		}
		link, err := c.app.AddRelayLink(ctx, core, name, peer, app.RelayAddOptions{})
		if err != nil && strings.Contains(err.Error(), "落地端点不可达") {
			fmt.Fprintln(c.out, err)
			ok, confirmErr := c.confirmCancelable("落地当前不可达，是否仍保存线路配置？")
			if errors.Is(confirmErr, errReturnToMenu) || (confirmErr == nil && !ok) {
				continue
			}
			if confirmErr != nil {
				return confirmErr
			}
			link, err = c.app.AddRelayLink(ctx, core, name, peer, app.RelayAddOptions{AllowUnreachable: true})
		}
		if err == nil {
			system.WriteDetail(c.out, "更新结果", "中转线路 %s 已启用，客户端用户：%s。", link.Name, link.UserName)
		}
		if err != nil {
			c.printMenuError(err)
		}
		c.pauseForMenu()
	}
}

func (c *commandSet) pasteLandingBundle() (domain.LandingPeer, error) {
	if c.runEditor == nil && !c.interactiveUI() {
		return domain.LandingPeer{}, fmt.Errorf("粘贴落地连接文本需要交互式终端")
	}
	editor, err := c.findConfigEditor()
	if err != nil {
		return domain.LandingPeer{}, err
	}
	w, err := newLandingPasteWorkspace(c.reportPasteCleanupFailure)
	if err != nil {
		return domain.LandingPeer{}, fmt.Errorf("准备临时粘贴目录: %w", err)
	}
	path := w.path()
	defer func() {
		if err := w.close(); err != nil {
			c.reportPasteCleanupFailure(w.dir, err)
		} else {
			system.WriteDetail(c.out, "临时目录清理", "已删除 %s（含编辑器备份和交换文件）", w.dir)
		}
	}()
	fmt.Fprintf(c.out, "将打开 %s。请粘贴落地服务器生成的完整 JSON，保存并退出。\n", filepath.Base(editor))
	if err := c.runConfigEditor(editor, path, w.lock); err != nil {
		return domain.LandingPeer{}, fmt.Errorf("编辑器退出异常: %w", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return domain.LandingPeer{}, fmt.Errorf("读取粘贴的落地连接文本: %w", err)
	}
	if strings.TrimSpace(string(b)) == "" {
		return domain.LandingPeer{}, fmt.Errorf("没有粘贴落地连接文本")
	}
	peer, err := app.ParseLandingBundle(b)
	if err != nil {
		return domain.LandingPeer{}, fmt.Errorf("粘贴的落地连接文本无效: %w", err)
	}
	system.WriteDetail(c.out, "导入结果", "连接文本解析成功。")
	return peer, nil
}

func (c *commandSet) reportPasteCleanupFailure(path string, err error) {
	output := c.errOut
	if output == nil {
		output = c.out
	}
	system.WriteDetail(output, "临时目录清理失败", "残留路径：%s；%v；下次使用粘贴导入时会再次检查。", path, err)
}

func (c *commandSet) askLandingPeer() (domain.LandingPeer, error) {
	var peer domain.LandingPeer
	var err error
	peer.Name, err = c.askDefaultCancelable("落地接入名称", "landing")
	if err != nil {
		return peer, err
	}
	c.printMenuSection("选择落地内核")
	c.printMenuChoice("1", "Xray-core")
	c.printMenuChoice("2", "sing-box")
	c.printMenuExit("返回")
	coreChoice, err := c.chooseNumberCancelable("请选择落地内核", 1, 2, 1)
	if err != nil {
		return peer, err
	}
	peer.Core = domain.CoreXray
	if coreChoice == 2 {
		peer.Core = domain.CoreSingBox
	}
	c.printMenuSection("选择落地安全协议")
	c.printMenuChoice("1", "VLESS + RAW + REALITY + Vision")
	c.printMenuChoice("2", "VLESS + RAW + TLS + Vision")
	c.printMenuExit("返回")
	securityChoice, err := c.chooseNumberCancelable("请选择落地安全协议", 1, 2, 1)
	if err != nil {
		return peer, err
	}
	peer.Security = domain.LandingSecurityReality
	if securityChoice == 2 {
		peer.Security = domain.LandingSecurityTLS
	}
	peer.Server, err = c.askDefaultCancelable("落地公网 IP 或域名", "")
	if err != nil {
		return peer, err
	}
	rawPort, err := c.askDefaultCancelable("落地端口", "443")
	if err != nil {
		return peer, err
	}
	peer.Port, err = strconv.Atoi(rawPort)
	if err != nil {
		return peer, fmt.Errorf("落地端口无效: %w", err)
	}
	sniLabel := "落地 REALITY SNI"
	if peer.Security == domain.LandingSecurityTLS {
		sniLabel = "落地 TLS 证书域名"
	}
	peer.SNI, err = c.askDefaultCancelable(sniLabel, "")
	if err != nil {
		return peer, err
	}
	peer.UUID, err = c.askDefaultCancelable("落地接入 UUID", "")
	if err != nil {
		return peer, err
	}
	if peer.Security == domain.LandingSecurityReality {
		peer.PublicKey, err = c.askDefaultCancelable("落地 REALITY 公钥", "")
		if err != nil {
			return peer, err
		}
		peer.ShortID, err = c.askDefaultCancelable("落地 short ID", "")
		if err != nil {
			return peer, err
		}
	} else {
		peer.CertificateSHA256, err = c.askDefaultCancelable("落地证书 SHA-256 指纹（Xray，64 位十六进制）", "")
		if err != nil {
			return peer, err
		}
		peer.CertificatePublicKeySHA256, err = c.askDefaultCancelable("落地证书公钥 SHA-256 指纹（sing-box，Base64）", "")
		if err != nil {
			return peer, err
		}
	}
	peer.Flow = domain.VisionFlow
	return peer, nil
}

func (c *commandSet) manageRelayInteractive(ctx context.Context, core string) error {
	for {
		node, err := c.app.Store.Load(core)
		if err != nil {
			return err
		}
		items := node.RelayLinks
		if len(items) == 0 {
			c.clearScreen()
			c.printPageHeader(core, "管理中转线路")
			fmt.Fprintln(c.out, "尚未配置中转线路。")
			c.pauseForMenu()
			return errReturnToMenu
		}
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "管理中转线路")
			c.printLinkStatusCard(node)
			c.printMenuSection("中转线路列表")
			for i, item := range items {
				userName := item.UserName
				if userName == "" {
					userName = item.Name
				}
				title := fmt.Sprintf("%s · %s · %s:%d", userName, domain.RelayOutboundTag(item.Name), item.Upstream.Server, item.Upstream.Port)
				c.printMenuBadgeChoice(strconv.Itoa(i+1), title, "["+enabledLabel(item.Enabled)+"]")
			}
			c.printMenuExit("返回")
		}
		draw()
		selectedNumber, err := c.chooseMenuNumber("请选择中转线路", 0, len(items), 1, draw)
		if err != nil {
			return err
		}
		if selectedNumber == 0 {
			return errReturnToMenu
		}
		if err := c.manageRelayDetails(ctx, core, items[selectedNumber-1].Name); err != nil {
			return err
		}
	}
}

func (c *commandSet) manageRelayDetails(ctx context.Context, core, name string) error {
	for {
		node, err := c.app.Store.Load(core)
		if err != nil {
			return err
		}
		var selected *domain.RelayLink
		for i := range node.RelayLinks {
			if node.RelayLinks[i].Name == name {
				selected = &node.RelayLinks[i]
				break
			}
		}
		if selected == nil {
			return nil
		}
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "管理中转线路", domain.RelayOutboundTag(name))
			c.printRelayLinkCard(*selected)
			c.printMenuSection("客户端与测试")
			c.printMenuChoice("1", "导出客户端配置")
			c.printMenuChoice("2", "测试落地 TCP 连通性")
			fmt.Fprintln(c.out)
			c.printMenuSection("线路维护")
			c.printMenuChoice("3", "粘贴新的落地连接文本")
			c.printMenuChoice("4", "轮换中转客户端 UUID")
			if selected.Enabled {
				c.printMenuChoice("5", "停用线路")
			} else {
				c.printMenuChoice("5", "启用线路")
			}
			c.printMenuChoice("6", "删除线路")
			fmt.Fprintln(c.out)
			c.printMenuSection("访问控制")
			c.printMenuChoice("7", "访问控制（仅作用于本线路）")
			c.printMenuExit("返回")
		}
		draw()
		choice, err := c.chooseMenuNumber("请选择", 0, 7, 0, draw)
		if err != nil || choice == 0 {
			return err
		}
		switch choice {
		case 1:
			if err := c.relayClientFormatMenu(ctx, core, name, "管理中转线路", domain.RelayOutboundTag(name), "客户端配置"); err != nil {
				return err
			}
			continue
		case 2:
			err = c.app.TestRelayLink(ctx, core, name)
			if err == nil {
				system.WriteDetail(c.out, "连通性结果", "%s", "落地端点 TCP 可达。")
			}
		case 3:
			var peer domain.LandingPeer
			peer, err = c.pasteLandingBundle()
			if err == nil {
				err = c.app.UpdateRelayLink(ctx, core, name, peer, app.RelayAddOptions{})
			}
		case 4, 6:
			message := "轮换后该线路的旧客户端会立即失效。"
			if choice == 6 {
				message = "删除会移除该用户、路由和落地出站，旧客户端立即失效。"
			}
			var confirmed bool
			confirmed, err = c.confirmCancelable(message)
			if err == nil && !confirmed {
				continue
			}
			if err == nil {
				if choice == 4 {
					_, err = c.app.RotateRelayLink(ctx, core, name)
				} else {
					err = c.app.RemoveRelayLink(ctx, core, name)
				}
			}
			if choice == 6 && err == nil {
				system.WriteDetail(c.out, "更新结果", "中转线路 %s 已删除。", name)
				c.pauseForMenu()
				return nil
			}
		case 5:
			err = c.app.SetRelayLinkEnabled(ctx, core, name, !selected.Enabled)
		case 7:
			if err := c.accessPolicyMenu(ctx, core, name); err != nil {
				return err
			}
			continue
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
		c.pauseForMenu()
	}
}

func (c *commandSet) manageLandingInteractive(ctx context.Context, core string) error {
	for {
		node, err := c.app.Store.Load(core)
		if err != nil {
			return err
		}
		items := node.LandingAccesses
		if len(items) == 0 {
			c.clearScreen()
			c.printPageHeader(core, "管理落地接入")
			fmt.Fprintln(c.out, "尚未配置落地接入。")
			c.pauseForMenu()
			return errReturnToMenu
		}
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "管理落地接入")
			c.printLinkStatusCard(node)
			c.printMenuSection("落地接入列表")
			for i, item := range items {
				title := item.Name
				if item.UserName != "" && item.UserName != item.Name {
					title += " · " + item.UserName
				}
				if !item.UsesPrimaryInbound() {
					title += fmt.Sprintf(" · TLS :%d", item.Port)
				} else {
					title += " · 当前 " + strings.ToUpper(domain.NormalizeLandingSecurity(node.Security))
				}
				c.printMenuBadgeChoice(strconv.Itoa(i+1), title, "["+enabledLabel(item.Enabled)+"]")
			}
			c.printMenuExit("返回")
		}
		draw()
		selectedNumber, err := c.chooseMenuNumber("请选择落地接入", 0, len(items), 1, draw)
		if err != nil {
			return err
		}
		if selectedNumber == 0 {
			return errReturnToMenu
		}
		if err := c.manageLandingDetails(ctx, core, items[selectedNumber-1].Name); err != nil {
			return err
		}
	}
}

func (c *commandSet) manageLandingDetails(ctx context.Context, core, name string) error {
	for {
		node, err := c.app.Store.Load(core)
		if err != nil {
			return err
		}
		var selected *domain.LandingAccess
		for i := range node.LandingAccesses {
			if node.LandingAccesses[i].Name == name {
				selected = &node.LandingAccesses[i]
				break
			}
		}
		if selected == nil {
			return nil
		}
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "管理落地接入", name)
			c.printLandingAccessCard(*selected)
			c.printMenuSection("连接信息")
			c.printMenuChoice("1", "显示可复制的落地连接文本")
			fmt.Fprintln(c.out)
			c.printMenuSection("接入维护")
			c.printMenuChoice("2", "轮换接入 UUID")
			if selected.Enabled {
				c.printMenuChoice("3", "停用接入")
			} else {
				c.printMenuChoice("3", "启用接入")
			}
			c.printMenuChoice("4", "删除接入")
			c.printMenuExit("返回")
		}
		draw()
		choice, err := c.chooseMenuNumber("请选择", 0, 4, 0, draw)
		if err != nil || choice == 0 {
			return err
		}
		switch choice {
		case 1:
			var b []byte
			b, err = c.app.ExportLandingBundle(core, name, "", false)
			if err == nil {
				fmt.Fprintln(c.out, "请复制下面完整的 JSON 文本：")
				fmt.Fprintln(c.out)
				_, err = c.out.Write(b)
			}
		case 2, 4:
			message := "轮换后使用旧连接文本的所有中转机都会断开。"
			if choice == 4 {
				message = "删除后使用该 UUID 的中转机会立即断开。"
			}
			var confirmed bool
			confirmed, err = c.confirmCancelable(message)
			if err == nil && !confirmed {
				continue
			}
			if err == nil {
				if choice == 2 {
					_, err = c.app.RotateLandingAccess(ctx, core, name)
				} else {
					err = c.app.RemoveLandingAccess(ctx, core, name)
				}
			}
			if choice == 4 && err == nil {
				system.WriteDetail(c.out, "更新结果", "落地接入 %s 已删除。", name)
				c.pauseForMenu()
				return nil
			}
		case 3:
			err = c.app.SetLandingAccessEnabled(ctx, core, name, !selected.Enabled)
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
		c.pauseForMenu()
	}
}

func (c *commandSet) printLinkGraph(core string) error {
	relays, err := c.app.RelayLinks(core)
	if err != nil {
		return err
	}
	landings, err := c.app.LandingAccesses(core)
	if err != nil {
		return err
	}
	c.printPageHeader(core, "流量关系")
	fmt.Fprintln(c.out, "普通用户\n  └─ direct（本机出口）")
	for _, link := range relays {
		fmt.Fprintf(c.out, "中转用户 %s [%s]\n  └─ %s:%d · %s\n", link.UserName, enabledLabel(link.Enabled), link.Upstream.Server, link.Upstream.Port,
			strings.ToUpper(domain.NormalizeLandingSecurity(link.Upstream.Security)))
	}
	for _, access := range landings {
		protocol := strings.ToUpper(domain.NormalizeLandingSecurity(access.Security)) + "（当前端口）"
		if !access.UsesPrimaryInbound() {
			protocol = fmt.Sprintf("TLS :%d", access.Port)
		}
		fmt.Fprintf(c.out, "落地接入 %s [%s · %s]\n  └─ direct（本机出口）\n", access.UserName, enabledLabel(access.Enabled), protocol)
	}
	return nil
}

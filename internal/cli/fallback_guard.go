package cli

import (
	"context"
	"errors"
	"fmt"

	"proxyforge/internal/system"
)

func (c *commandSet) fallbackGuardMenu(ctx context.Context, core string) error {
	for {
		current, err := c.app.FallbackGuardSettings(core)
		if err != nil {
			return err
		}
		draw := func() {
			c.clearScreen()
			c.printPageHeader(core, "回落防护设置")
			fmt.Fprintf(c.out, "当前 SNI：%s\n仅影响 REALITY 未认证回落流量。选择一项可切换开关。\n\n", current.SNI)
			c.printMenuSection("防护开关")
			c.printMenuChoice("1", "严格模式    "+strictModeCardDisplay(true, true, current.Strict))
			c.printMenuChoice("2", "HTTP Host   "+httpHostCardDisplay(true, true, current.RestrictHTTP))
			c.printMenuExit("返回")
		}
		draw()
		choice, err := c.chooseMenuNumber("请选择", 0, 2, 0, draw)
		if err != nil || choice == 0 {
			return err
		}
		next := current
		if choice == 1 {
			next.Strict = !current.Strict
		} else {
			next.RestrictHTTP = !current.RestrictHTTP
		}
		c.printConfirmationPanel("确认修改回落防护", []string{
			"目标内核：" + core + " · SNI：" + current.SNI,
			"修改后严格模式：" + strictModeCardDisplay(true, true, next.Strict),
			"修改后 HTTP Host：" + httpHostCardDisplay(true, true, next.RestrictHTTP),
		}, confirmationSection{title: "将执行", items: []string{"仅修改回落规则和相关嗅探设置，保留节点凭据及其他配置", "校验并备份配置，服务正在运行时重启，失败自动回滚"}})
		confirmed, err := c.confirmCancelable("应用以上回落防护设置？")
		if errors.Is(err, errReturnToMenu) {
			continue
		}
		if err != nil {
			return err
		}
		if !confirmed {
			continue
		}
		restarted, err := c.app.SetFallbackGuard(ctx, core, current, next)
		if err != nil {
			return err
		}
		effect := "将在下次启动服务时生效"
		if restarted {
			effect = "服务已重启，设置已生效"
		}
		system.WriteDetail(c.out, "操作结果", "回落防护已更新，%s。", effect)
		c.pauseForMenu()
	}
}

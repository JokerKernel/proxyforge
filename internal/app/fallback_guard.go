package app

import (
	"context"
	"fmt"
	"os"

	"proxyforge/internal/domain"
	"proxyforge/internal/provider"
)

type FallbackGuardSettings struct {
	SNI                  string
	Strict, RestrictHTTP bool
}

func fallbackGuardSettings(n domain.NodeSpec) (FallbackGuardSettings, error) {
	if !n.IsTLS() {
		switch {
		case n.Core == domain.CoreXray && n.XrayFallbackGuard:
			return FallbackGuardSettings{n.SNI, n.XrayFallbackExactDomain, n.XrayFallbackHTTPDomain}, nil
		case n.Core == domain.CoreSingBox && n.SingBoxFallbackGuard:
			return FallbackGuardSettings{n.SNI, n.SingBoxFallbackExactDomain, n.SingBoxFallbackHTTPDomain}, nil
		}
	}
	return FallbackGuardSettings{}, fmt.Errorf("当前 %s 节点未启用 REALITY 回落防护", n.Core)
}

func (a *App) FallbackGuardSettings(core string) (FallbackGuardSettings, error) {
	n, err := a.Store.Load(core)
	if err != nil {
		return FallbackGuardSettings{}, err
	}
	return fallbackGuardSettings(n)
}

// SetFallbackGuard checks the preview again under the configuration lock.
func (a *App) SetFallbackGuard(ctx context.Context, core string, before, after FallbackGuardSettings) (bool, error) {
	if err := a.RootCheck(); err != nil {
		return false, err
	}
	p, err := a.Registry.Get(core)
	if err != nil {
		return false, err
	}
	if err := a.checkCoreInstalled(ctx, p); err != nil {
		return false, err
	}
	guard, ok := p.(provider.FallbackGuardProvider)
	if !ok {
		return false, fmt.Errorf("%s 不支持回落防护设置", core)
	}
	unlock, err := a.lockConfigUpdate(ctx, core)
	if err != nil {
		return false, err
	}
	defer unlock()
	old, err := a.Store.Load(core)
	if err != nil {
		return false, err
	}
	current, err := fallbackGuardSettings(old)
	if err != nil {
		return false, err
	}
	if current != before || after.SNI != current.SNI {
		return false, fmt.Errorf("回落防护设置已变化，请重新确认")
	}
	if before == after {
		return false, nil
	}
	next := old
	if core == domain.CoreXray {
		next.XrayFallbackExactDomain, next.XrayFallbackHTTPDomain = after.Strict, after.RestrictHTTP
	} else {
		next.SingBoxFallbackExactDomain, next.SingBoxFallbackHTTPDomain = after.Strict, after.RestrictHTTP
	}
	config, err := os.ReadFile(a.Layout.Resolve(p.ConfigPath()))
	if err != nil {
		return false, fmt.Errorf("读取 %s 服务端配置: %w", core, err)
	}
	patched, err := guard.PatchFallbackGuard(config, old, next)
	if err != nil {
		return false, err
	}
	return a.applyServerSettingWithState(ctx, p, core, "回落防护", config, patched, &next)
}

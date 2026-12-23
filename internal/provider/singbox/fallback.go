package singbox

import (
	"encoding/json"
	"fmt"

	"proxyforge/internal/domain"
	"proxyforge/internal/provider"
)

func fallbackRules(n domain.NodeSpec) []any {
	fallbackDomainField := fallbackDomainMatchField(n.SingBoxFallbackExactDomain)
	return []any{
		map[string]any{"inbound": []string{fallbackGuardInboundTag}, "action": "sniff"},
		map[string]any{"inbound": []string{fallbackGuardInboundTag}, "protocol": []string{"tls"}, fallbackDomainField: []string{n.SNI}, "action": "route", "outbound": fallbackDirectOutboundTag},
		// 明文 HTTP 也转发到同一回落目标；目标端口通常为 443，目标站点
		// 可能返回 400（明文请求访问 HTTPS 端口），但不会在本地直接拒绝。
		httpFallbackRule(n),
		map[string]any{"inbound": []string{fallbackGuardInboundTag}, "action": "reject"},
	}
}

func (*Provider) PatchFallbackGuard(config []byte, old, next domain.NodeSpec) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(config, &root); err != nil {
		return nil, err
	}
	fallback, err := singBoxInbound(root, fallbackGuardInboundTag)
	if err != nil {
		return nil, err
	}
	if fallback["type"] != "direct" || fallback["listen_port"] != float64(old.SingBoxFallbackPort) {
		return nil, fmt.Errorf("sing-box 回落入站与节点状态不一致")
	}
	route, _ := root["route"].(map[string]any)
	if err := provider.ReplaceFallbackRules(route, "inbound", fallbackRules(old), fallbackRules(next)); err != nil {
		return nil, err
	}
	return marshalSingBox(root)
}

package xray

import (
	"encoding/json"
	"fmt"
	"slices"

	"proxyforge/internal/domain"
	"proxyforge/internal/provider"
)

func fallbackDestOverride(n domain.NodeSpec) []string {
	destOverride := []string{"tls"}
	if n.XrayFallbackHTTPDomain {
		destOverride = []string{"http", "tls"}
	}
	return destOverride
}

func fallbackRules(n domain.NodeSpec) []routingRule {
	fallbackDomain := xraySubdomain(n.SNI)
	if n.XrayFallbackExactDomain {
		fallbackDomain = xrayFullDomain(n.SNI)
	}
	rules := []routingRule{
		// Without HTTP sniffing, routing uses the configured tunnel
		// destination and does not restrict the plaintext HTTP Host header.
		{InboundTag: []string{fallbackGuardInboundTag}, Domain: []string{fallbackDomain}, OutboundTag: fallbackDirectOutboundTag},
	}
	if n.XrayFallbackHTTPDomain {
		rules = []routingRule{
			{InboundTag: []string{fallbackGuardInboundTag}, Protocol: []string{"tls"}, Domain: []string{fallbackDomain}, OutboundTag: fallbackDirectOutboundTag},
			{InboundTag: []string{fallbackGuardInboundTag}, Protocol: []string{"http"}, Domain: []string{fallbackDomain}, OutboundTag: fallbackDirectOutboundTag},
		}
	}
	return append(rules, routingRule{InboundTag: []string{fallbackGuardInboundTag}, OutboundTag: "private-block"})
}

func (*Provider) PatchFallbackGuard(config []byte, old, next domain.NodeSpec) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(config, &root); err != nil {
		return nil, err
	}
	tunnel, err := xrayInbound(root, fallbackGuardInboundTag)
	if err != nil {
		return nil, err
	}
	if tunnel["protocol"] != "tunnel" || tunnel["port"] != float64(old.XrayFallbackPort) {
		return nil, fmt.Errorf("Xray 回落入站与节点状态不一致")
	}
	sniff, _ := tunnel["sniffing"].(map[string]any)
	override, _ := sniff["destOverride"].([]any)
	matches := slices.EqualFunc(override, fallbackDestOverride(old), func(a any, b string) bool { return a == b })
	if sniff["enabled"] != true || sniff["routeOnly"] != true || !matches {
		return nil, fmt.Errorf("Xray 回落嗅探设置与节点状态不一致")
	}
	sniff["destOverride"] = fallbackDestOverride(next)
	routing, _ := root["routing"].(map[string]any)
	if err := provider.ReplaceFallbackRules(routing, "inboundTag", fallbackRules(old), fallbackRules(next)); err != nil {
		return nil, err
	}
	return marshalXray(root)
}

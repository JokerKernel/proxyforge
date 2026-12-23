package xray

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"proxyforge/internal/provider"
)

var supportedOutboundIPStrategies = []string{
	provider.OutboundIPPreferIPv4,
	provider.OutboundIPPreferIPv6,
	provider.OutboundIPIPv4Only,
	provider.OutboundIPIPv6Only,
	provider.OutboundIPUnset,
}

var xrayOutboundIPStrategy = map[string]string{
	provider.OutboundIPPreferIPv4: "UseIPv4v6",
	provider.OutboundIPPreferIPv6: "UseIPv6v4",
	provider.OutboundIPIPv4Only:   "ForceIPv4",
	provider.OutboundIPIPv6Only:   "ForceIPv6",
	provider.OutboundIPUnset:      "UseIP",
}

func (*Provider) OutboundIPStrategies() []string {
	return append([]string(nil), supportedOutboundIPStrategies...)
}

func (*Provider) CurrentOutboundIPStrategy(config []byte) (string, error) {
	_, outbound, err := parseDirectFreedomOutbound(config, "读取")
	if err != nil {
		return "", err
	}
	return currentFreedomStrategy(outbound), nil
}

func currentFreedomStrategy(outbound map[string]any) string {
	settings, _ := outbound["settings"].(map[string]any)
	strategy, _ := settings["domainStrategy"].(string)
	if strategy == "" || strategy == "AsIs" {
		stream, _ := outbound["streamSettings"].(map[string]any)
		sockopt, _ := stream["sockopt"].(map[string]any)
		strategy, _ = sockopt["domainStrategy"].(string)
	}
	switch strings.TrimSpace(strategy) {
	case "", "AsIs", "UseIP":
		return provider.OutboundIPUnset
	case "UseIPv4v6":
		return provider.OutboundIPPreferIPv4
	case "UseIPv6v4":
		return provider.OutboundIPPreferIPv6
	case "ForceIPv4":
		return provider.OutboundIPIPv4Only
	case "ForceIPv6":
		return provider.OutboundIPIPv6Only
	default:
		return "custom"
	}
}

func (*Provider) PatchOutboundIPStrategy(config []byte, strategy string) ([]byte, error) {
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	if !slices.Contains(supportedOutboundIPStrategies, strategy) {
		return nil, fmt.Errorf("Xray 出站 IP 策略 %q 无效", strategy)
	}
	root, outbound, err := parseDirectFreedomOutbound(config, "修改")
	if err != nil {
		return nil, err
	}
	setFreedomStrategy(root, outbound, strategy)
	if err := ensureFallbackDirectIsolation(root); err != nil {
		return nil, err
	}
	return marshalXray(root)
}

func (*Provider) CurrentFallbackIPStrategy(config []byte) (string, error) {
	_, outbound, err := parseFallbackFreedomOutbound(config, "读取")
	if err != nil {
		return "", err
	}
	if outbound == nil {
		return provider.OutboundIPUnset, nil
	}
	return currentFreedomStrategy(outbound), nil
}

func (*Provider) PatchFallbackIPStrategy(config []byte, strategy string) ([]byte, error) {
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	if !slices.Contains(supportedOutboundIPStrategies, strategy) {
		return nil, fmt.Errorf("Xray 回落 IP 策略 %q 无效", strategy)
	}
	root, _, err := parseFallbackFreedomOutbound(config, "修改")
	if err != nil {
		return nil, err
	}
	if err := ensureFallbackDirectIsolation(root); err != nil {
		return nil, err
	}
	if err := ensureFallbackDirectOutbound(root); err != nil {
		return nil, err
	}
	outbound, err := xrayFindTaggedOutbound(root, fallbackDirectOutboundTag)
	if err != nil {
		return nil, err
	}
	if outbound == nil {
		return nil, fmt.Errorf("现有 Xray 配置中找不到 tag=%s 的 Freedom 出站", fallbackDirectOutboundTag)
	}
	setFreedomStrategy(root, outbound, strategy)
	return marshalXray(root)
}

func parseFallbackFreedomOutbound(config []byte, operation string) (map[string]any, map[string]any, error) {
	root, err := parseXrayRoot(config, operation)
	if err != nil {
		return nil, nil, err
	}
	if !xrayHasTaggedObject(root, "inbounds", fallbackGuardInboundTag) {
		return nil, nil, fmt.Errorf("现有 Xray 配置未启用回落防偷跑，无法修改回落 IP")
	}
	outbound, err := xrayFindTaggedOutbound(root, fallbackDirectOutboundTag)
	if err != nil {
		return nil, nil, err
	}
	if outbound == nil {
		return root, nil, nil
	}
	if protocol, _ := outbound["protocol"].(string); protocol != "" && protocol != "freedom" {
		return nil, nil, fmt.Errorf("现有 Xray 配置中 tag=%s 的出站不是 freedom", fallbackDirectOutboundTag)
	}
	return root, outbound, nil
}

func parseXrayRoot(config []byte, operation string) (map[string]any, error) {
	var root map[string]any
	if err := json.Unmarshal(config, &root); err != nil {
		return nil, fmt.Errorf("%s现有 Xray 配置: %w", operation, err)
	}
	if root == nil {
		return nil, fmt.Errorf("%s现有 Xray 配置: 顶层不是 JSON 对象", operation)
	}
	return root, nil
}

func xrayFindTaggedOutbound(root map[string]any, tag string) (map[string]any, error) {
	outbounds, err := xrayObjectList(root, "outbounds", "Xray outbounds")
	if err != nil {
		return nil, err
	}
	var matches []map[string]any
	for _, outbound := range outbounds {
		if value, _ := outbound["tag"].(string); value == tag {
			matches = append(matches, outbound)
		}
	}
	if len(matches) == 0 {
		return nil, nil
	}
	if len(matches) != 1 {
		return nil, fmt.Errorf("现有 Xray 配置中 tag=%s 的出站数量为 %d，无法安全修改", tag, len(matches))
	}
	return matches[0], nil
}

func parseDirectFreedomOutbound(config []byte, operation string) (map[string]any, map[string]any, error) {
	var root map[string]any
	if err := json.Unmarshal(config, &root); err != nil {
		return nil, nil, fmt.Errorf("%s现有 Xray 配置: %w", operation, err)
	}
	if root == nil {
		return nil, nil, fmt.Errorf("%s现有 Xray 配置: 顶层不是 JSON 对象", operation)
	}
	outbounds, err := xrayObjectList(root, "outbounds", "Xray outbounds")
	if err != nil {
		return nil, nil, err
	}
	var matches []map[string]any
	for _, outbound := range outbounds {
		if tag, _ := outbound["tag"].(string); tag != "direct" {
			continue
		}
		protocol, _ := outbound["protocol"].(string)
		if protocol != "" && protocol != "freedom" {
			return nil, nil, fmt.Errorf("现有 Xray 配置中 tag=direct 的出站不是 freedom")
		}
		matches = append(matches, outbound)
	}
	if len(matches) != 1 {
		return nil, nil, fmt.Errorf("现有 Xray 配置中 tag=direct 的 Freedom 出站数量为 %d，无法安全修改", len(matches))
	}
	return root, matches[0], nil
}

func ensureFallbackDirectIsolation(root map[string]any) error {
	if !xrayHasTaggedObject(root, "inbounds", fallbackGuardInboundTag) {
		return nil
	}
	routing, err := xrayChildObject(root, "routing", "Xray routing")
	if err != nil {
		return err
	}
	rules, err := xrayObjectList(routing, "rules", "Xray routing rules")
	if err != nil {
		return err
	}
	var toMove []map[string]any
	for _, rule := range rules {
		if !xrayStringListContains(rule["inboundTag"], fallbackGuardInboundTag) {
			continue
		}
		if _, hasDomain := rule["domain"]; !hasDomain {
			continue
		}
		if tag, _ := rule["outboundTag"].(string); tag == "direct" {
			toMove = append(toMove, rule)
		}
	}
	if len(toMove) == 0 {
		return nil
	}
	if err := ensureFallbackDirectOutbound(root); err != nil {
		return err
	}
	for _, rule := range toMove {
		rule["outboundTag"] = fallbackDirectOutboundTag
	}
	return nil
}

func ensureFallbackDirectOutbound(root map[string]any) error {
	outbounds, err := xrayObjectList(root, "outbounds", "Xray outbounds")
	if err != nil {
		return err
	}
	var existing []map[string]any
	for _, outbound := range outbounds {
		if tag, _ := outbound["tag"].(string); tag == fallbackDirectOutboundTag {
			existing = append(existing, outbound)
		}
	}
	if len(existing) > 1 {
		return fmt.Errorf("现有 Xray 配置中 tag=%s 的出站数量为 %d，无法安全修改", fallbackDirectOutboundTag, len(existing))
	}
	if len(existing) == 1 {
		if protocol, _ := existing[0]["protocol"].(string); protocol != "" && protocol != "freedom" {
			return fmt.Errorf("现有 Xray 配置中 tag=%s 的出站不是 freedom", fallbackDirectOutboundTag)
		}
		return nil
	}
	raw, _ := root["outbounds"].([]any)
	inserted := map[string]any{
		"protocol":       "freedom",
		"settings":       map[string]any{},
		"tag":            fallbackDirectOutboundTag,
		"streamSettings": freedomHappyEyeballsStream(),
	}
	index := len(raw)
	for i, item := range raw {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if tag, _ := object["tag"].(string); tag == "direct" {
			index = i + 1
			break
		}
	}
	root["outbounds"] = slices.Insert(raw, index, any(inserted))
	return nil
}

func xrayHasTaggedObject(root map[string]any, key, tag string) bool {
	objects, err := xrayObjectList(root, key, "Xray "+key)
	if err != nil {
		return false
	}
	count := 0
	for _, object := range objects {
		if value, _ := object["tag"].(string); value == tag {
			count++
		}
	}
	return count == 1
}

const xrayHappyEyeballsDelayMs = 300

func freedomHappyEyeballsStream() map[string]any {
	return map[string]any{
		"sockopt": map[string]any{
			"domainStrategy": "UseIP",
			"happyEyeballs": map[string]any{
				"tryDelayMs":     xrayHappyEyeballsDelayMs,
				"prioritizeIPv6": false,
			},
		},
	}
}

func setFreedomStrategy(root, outbound map[string]any, strategy string) {
	settings, _ := outbound["settings"].(map[string]any)
	if settings == nil {
		settings = map[string]any{}
		outbound["settings"] = settings
	}
	delete(settings, "domainStrategy")
	if outbound["tag"] == "direct" {
		key := "firewall"
		// IP-only patches have no version information. Preserve the format
		// used by the existing managed outbounds.
		block, _ := xrayFindTaggedOutbound(root, "private-block")
		if settings["firewall"] == nil && (settings["finalRules"] != nil || block["protocol"] == "blackhole") {
			key = "finalRules"
		}
		if strategy == provider.OutboundIPUnset {
			if _, exists := settings[key]; !exists {
				settings[key] = []any{map[string]any{"action": "allow"}}
			}
		} else {
			clearDirectRacingAllow(settings, key)
		}
	}
	stream, _ := outbound["streamSettings"].(map[string]any)
	if stream == nil {
		stream = map[string]any{}
		outbound["streamSettings"] = stream
	}
	sockopt, _ := stream["sockopt"].(map[string]any)
	if sockopt == nil {
		sockopt = map[string]any{}
		stream["sockopt"] = sockopt
	}
	sockopt["domainStrategy"] = xrayOutboundIPStrategy[strategy]
	if strategy != provider.OutboundIPUnset {
		delete(sockopt, "happyEyeballs")
		return
	}
	happy, _ := sockopt["happyEyeballs"].(map[string]any)
	if happy == nil {
		happy = map[string]any{}
		sockopt["happyEyeballs"] = happy
	}
	happy["tryDelayMs"] = xrayHappyEyeballsDelayMs
	happy["prioritizeIPv6"] = false
}

func clearDirectRacingAllow(settings map[string]any, key string) {
	rules, ok := settings[key].([]any)
	if !ok {
		return
	}
	kept := slices.DeleteFunc(rules, func(item any) bool {
		rule, _ := item.(map[string]any)
		return len(rule) == 1 && rule["action"] == "allow"
	})
	if len(kept) == len(rules) {
		return
	}
	if len(kept) == 0 {
		delete(settings, key)
	} else {
		settings[key] = kept
	}
}

func xrayIsFallbackAllowOutbound(value any) bool {
	tag, _ := value.(string)
	return tag == "direct" || tag == fallbackDirectOutboundTag
}

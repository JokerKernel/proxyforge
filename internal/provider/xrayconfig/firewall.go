// Package xrayconfig shares Freedom rules between Xray and access policy rendering.
package xrayconfig

import (
	"fmt"
	"strings"
)

// Older cores silently ignore firewall, which would turn a deny into a direct exit.
func Legacy(version string) bool {
	version = strings.TrimPrefix(strings.TrimSpace(version), "Xray ")
	var year, month, day int
	if _, err := fmt.Sscanf(strings.TrimPrefix(version, "v"), "%d.%d.%d", &year, &month, &day); err != nil {
		return version != ""
	}
	return year*10000+month*100+day < 261222
}

func SetAllow(settings map[string]any, legacy bool) {
	delete(settings, "firewall")
	delete(settings, "finalRules")
	key := "firewall"
	if legacy {
		key = "finalRules"
	}
	settings[key] = []any{map[string]any{"action": "allow"}}
}

func Block(legacy bool) (string, map[string]any) {
	if legacy {
		return "blackhole", map[string]any{}
	}
	// Match blackhole's immediate, silent close. Default firewall delay is 30–90s.
	return "freedom", map[string]any{"firewall": []any{map[string]any{
		"action": "block", "delay": 0, "logLevel": "none",
	}}}
}

func IsBlock(out map[string]any) bool {
	switch out["protocol"] {
	case "blackhole", "block":
		return true
	case "freedom":
		// Xray ignores Freedom firewall rules when another outbound dials.
		stream, _ := out["streamSettings"].(map[string]any)
		sockopt, _ := stream["sockopt"].(map[string]any)
		if proxy, _ := sockopt["dialerProxy"].(string); proxy != "" {
			return false
		}
		settings, _ := out["settings"].(map[string]any)
		raw := settings["firewall"]
		if raw == nil {
			raw = settings["finalRules"]
		}
		rules, _ := raw.([]any)
		if len(rules) == 0 {
			return false
		}
		first, _ := rules[0].(map[string]any)
		return first["action"] == "block" && first["ip"] == nil && first["port"] == nil && first["network"] == nil
	}
	return false
}

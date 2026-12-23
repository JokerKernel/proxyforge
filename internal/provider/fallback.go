package provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"proxyforge/internal/domain"
)

type FallbackGuardProvider interface {
	PatchFallbackGuard(config []byte, old, next domain.NodeSpec) ([]byte, error)
}

// ReplaceFallbackRules replaces only the contiguous block managed by the
// generator. Never move manual rules across an allow or reject boundary.
func ReplaceFallbackRules(route map[string]any, inboundKey string, oldRules, newRules any) error {
	rules, ok := route["rules"].([]any)
	if !ok {
		return fmt.Errorf("回落路由规则格式无效")
	}
	// Normalize typed rules and string slices to the decoded JSON representation.
	data, err := json.Marshal([]any{oldRules, newRules})
	if err != nil {
		return err
	}
	var templates [2][]any
	if err := json.Unmarshal(data, &templates); err != nil {
		return err
	}
	start, count := -1, 0
	for i, item := range rules {
		rule, _ := item.(map[string]any)
		tags, _ := rule[inboundKey].([]any)
		if rule[inboundKey] != "fallback-in" && !slices.Contains(tags, any("fallback-in")) {
			continue
		}
		if start < 0 {
			start = i
		}
		count++
	}
	if start < 0 || count != len(templates[0]) || !reflect.DeepEqual(rules[start:start+count], templates[0]) {
		return fmt.Errorf("回落规则缺失、重复或已手动修改，无法安全更新回落防护")
	}
	route["rules"] = slices.Replace(rules, start, start+count, templates[1]...)
	return nil
}

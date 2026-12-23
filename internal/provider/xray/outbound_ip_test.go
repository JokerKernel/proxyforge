package xray

import (
	"encoding/json"
	"strings"
	"testing"

	"proxyforge/internal/domain"
	"proxyforge/internal/provider"
)

func TestHappyEyeballsFieldOrderStaysStableAfterPatch(t *testing.T) {
	p := New()
	config, err := p.RenderServer(domain.NodeSpec{
		InboundTag: "xray-one", UserName: "one", Server: "203.0.113.10", Port: 443,
		SNI: "example.com", Target: "example.com:443",
		UUID: "123e4567-e89b-42d3-a456-426614174000", PrivateKey: "private", ShortID: "abcd",
	})
	if err != nil {
		t.Fatal(err)
	}
	generatedAt := strings.Index(string(config), `"happyEyeballs"`)
	if generatedAt < 0 || !strings.Contains(string(config)[generatedAt:], `"tryDelayMs"`) {
		t.Fatalf("generated missing happyEyeballs: %s", config)
	}
	if strings.Index(string(config)[generatedAt:], `"tryDelayMs"`) > strings.Index(string(config)[generatedAt:], `"prioritizeIPv6"`) {
		t.Fatalf("generated happyEyeballs order=%s", config[generatedAt:])
	}

	patched, err := p.PatchOutboundIPStrategy(config, provider.OutboundIPPreferIPv6)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(patched, &root); err != nil {
		t.Fatal(err)
	}
	direct := xrayOutboundByTag(t, root, "direct")

	assertSocketStrategy(t, direct, "UseIPv6v4")
	assertNoFirewall(t, direct)
}

func TestPatchOutboundIPStrategyUpdatesFreedomOnly(t *testing.T) {
	p := New()
	config, err := p.RenderServer(domain.NodeSpec{
		InboundTag: "xray-one", UserName: "one", Server: "203.0.113.10", Port: 443,
		SNI: "example.com", Target: "example.com:443",
		UUID: "123e4567-e89b-42d3-a456-426614174000", PrivateKey: "private", ShortID: "abcd",
	})
	if err != nil {
		t.Fatal(err)
	}
	if current, err := p.CurrentOutboundIPStrategy(config); err != nil || current != provider.OutboundIPUnset {
		t.Fatalf("current=%q error=%v", current, err)
	}

	patched, err := p.PatchOutboundIPStrategy(config, provider.OutboundIPPreferIPv4)
	if err != nil {
		t.Fatal(err)
	}
	if current, err := p.CurrentOutboundIPStrategy(patched); err != nil || current != provider.OutboundIPPreferIPv4 {
		t.Fatalf("patched current=%q error=%v", current, err)
	}
	var root map[string]any
	if err := json.Unmarshal(patched, &root); err != nil {
		t.Fatal(err)
	}
	if root["dns"].(map[string]any)["queryStrategy"] != "UseIP" {
		t.Fatalf("dns was changed: %#v", root["dns"])
	}
	direct := xrayOutboundByTag(t, root, "direct")
	assertSocketStrategy(t, direct, "UseIPv4v6")
	assertNoFirewall(t, direct)

	only, err := p.PatchOutboundIPStrategy(patched, provider.OutboundIPIPv6Only)
	if err != nil {
		t.Fatal(err)
	}
	if current, err := p.CurrentOutboundIPStrategy(only); err != nil || current != provider.OutboundIPIPv6Only {
		t.Fatalf("only current=%q error=%v", current, err)
	}
	if err := json.Unmarshal(only, &root); err != nil {
		t.Fatal(err)
	}
	direct = xrayOutboundByTag(t, root, "direct")
	assertSocketStrategy(t, direct, "ForceIPv6")
	assertNoFirewall(t, direct)

	restored, err := p.PatchOutboundIPStrategy(only, provider.OutboundIPUnset)
	if err != nil {
		t.Fatal(err)
	}
	if current, err := p.CurrentOutboundIPStrategy(restored); err != nil || current != provider.OutboundIPUnset {
		t.Fatalf("restored current=%q error=%v", current, err)
	}
	if err := json.Unmarshal(restored, &root); err != nil {
		t.Fatal(err)
	}
	direct = xrayOutboundByTag(t, root, "direct")
	assertDirectHappyEyeballs(t, direct)
	assertDirectAllowFirewall(t, direct)
}

func TestPatchOutboundIPStrategyLeavesFallbackOnDualStack(t *testing.T) {
	p := New()
	config, err := p.RenderServer(domain.NodeSpec{
		InboundTag: "xray-one", UserName: "one", Server: "203.0.113.10", Port: 443,
		SNI: "example.com", Target: "example.com:443",
		UUID: "123e4567-e89b-42d3-a456-426614174000", PrivateKey: "private", ShortID: "abcd",
		XrayFallbackGuard: true, XrayFallbackPort: 61431,
	})
	if err != nil {
		t.Fatal(err)
	}
	patched, err := p.PatchOutboundIPStrategy(config, provider.OutboundIPPreferIPv4)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(patched, &root); err != nil {
		t.Fatal(err)
	}
	direct := xrayOutboundByTag(t, root, "direct")
	assertSocketStrategy(t, direct, "UseIPv4v6")
	assertNoFirewall(t, direct)
	fallback := xrayOutboundByTag(t, root, fallbackDirectOutboundTag)
	assertDirectHappyEyeballs(t, fallback)
	assertNoFirewall(t, fallback)
	rule := root["routing"].(map[string]any)["rules"].([]any)[0].(map[string]any)
	if rule["outboundTag"] != fallbackDirectOutboundTag {
		t.Fatalf("fallback allow rule=%#v", rule)
	}
}

func TestPatchOutboundIPStrategyMigratesLegacyFallbackRoute(t *testing.T) {
	p := New()
	config := []byte(`{
  "inbounds": [{"tag":"fallback-in","protocol":"tunnel","listen":"127.0.0.1","port":61431}],
  "outbounds": [{"protocol":"freedom","settings":{"domainStrategy":"UseIP"},"tag":"direct"}],
  "routing": {"rules":[
    {"inboundTag":["fallback-in"],"domain":["example.com"],"outboundTag":"direct"},
    {"inboundTag":["fallback-in"],"outboundTag":"private-block"}
  ]}
}`)
	patched, err := p.PatchOutboundIPStrategy(config, provider.OutboundIPIPv4Only)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(patched, &root); err != nil {
		t.Fatal(err)
	}
	assertSocketStrategy(t, xrayOutboundByTag(t, root, "direct"), "ForceIPv4")
	assertDirectHappyEyeballs(t, xrayOutboundByTag(t, root, fallbackDirectOutboundTag))
	rule := root["routing"].(map[string]any)["rules"].([]any)[0].(map[string]any)
	if rule["outboundTag"] != fallbackDirectOutboundTag {
		t.Fatalf("legacy fallback rule was not moved: %#v", rule)
	}
}

func TestPatchFallbackIPStrategyUpdatesFallbackDirectOnly(t *testing.T) {
	p := New()
	config, err := p.RenderServer(domain.NodeSpec{
		InboundTag: "xray-one", UserName: "one", Server: "203.0.113.10", Port: 443,
		SNI: "example.com", Target: "example.com:443",
		UUID: "123e4567-e89b-42d3-a456-426614174000", PrivateKey: "private", ShortID: "abcd",
		XrayFallbackGuard: true, XrayFallbackPort: 61431,
	})
	if err != nil {
		t.Fatal(err)
	}
	if current, err := p.CurrentFallbackIPStrategy(config); err != nil || current != provider.OutboundIPUnset {
		t.Fatalf("current=%q error=%v", current, err)
	}
	patched, err := p.PatchFallbackIPStrategy(config, provider.OutboundIPPreferIPv4)
	if err != nil {
		t.Fatal(err)
	}
	if current, err := p.CurrentFallbackIPStrategy(patched); err != nil || current != provider.OutboundIPPreferIPv4 {
		t.Fatalf("patched=%q error=%v", current, err)
	}
	if current, err := p.CurrentOutboundIPStrategy(patched); err != nil || current != provider.OutboundIPUnset {
		t.Fatalf("user outbound changed: %q", current)
	}
	var root map[string]any
	if err := json.Unmarshal(patched, &root); err != nil {
		t.Fatal(err)
	}
	fallback := xrayOutboundByTag(t, root, fallbackDirectOutboundTag)
	assertSocketStrategy(t, fallback, "UseIPv4v6")

	assertDirectHappyEyeballs(t, xrayOutboundByTag(t, root, "direct"))
	assertDirectAllowFirewall(t, xrayOutboundByTag(t, root, "direct"))
	restored, err := p.PatchFallbackIPStrategy(patched, provider.OutboundIPUnset)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(restored, &root); err != nil {
		t.Fatal(err)
	}
	assertDirectHappyEyeballs(t, xrayOutboundByTag(t, root, fallbackDirectOutboundTag))
	assertNoFirewall(t, xrayOutboundByTag(t, root, fallbackDirectOutboundTag))
	assertDirectHappyEyeballs(t, xrayOutboundByTag(t, root, "direct"))
	assertDirectAllowFirewall(t, xrayOutboundByTag(t, root, "direct"))
}

func TestPatchFallbackIPStrategyRejectsStandardConfig(t *testing.T) {
	p := New()
	config, err := p.RenderServer(domain.NodeSpec{
		InboundTag: "xray-one", UserName: "one", Server: "203.0.113.10", Port: 443,
		SNI: "example.com", Target: "example.com:443",
		UUID: "123e4567-e89b-42d3-a456-426614174000", PrivateKey: "private", ShortID: "abcd",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.PatchFallbackIPStrategy(config, provider.OutboundIPPreferIPv4); err == nil || !strings.Contains(err.Error(), "未启用回落") {
		t.Fatalf("error=%v", err)
	}
}

func TestCurrentOutboundIPStrategyReportsCustomUnknownValue(t *testing.T) {
	p := New()
	config := []byte(`{"outbounds":[{"protocol":"freedom","settings":{"domainStrategy":"UseIPv4"},"tag":"direct"}]}`)
	if current, err := p.CurrentOutboundIPStrategy(config); err != nil || current != "custom" {
		t.Fatalf("current=%q error=%v", current, err)
	}
	if _, err := p.PatchOutboundIPStrategy(config, "prefer-ipv4-typo"); err == nil || !strings.Contains(err.Error(), "无效") {
		t.Fatalf("error=%v", err)
	}
}

func TestPatchOutboundIPKeepsCustomFinalRules(t *testing.T) {
	p := New()
	config := []byte(`{"outbounds":[{"protocol":"freedom","settings":{"domainStrategy":"AsIs","finalRules":[{"action":"allow"},{"action":"allow","ip":["192.168.1.10"],"port":"9100"}]},"tag":"direct"}]}`)
	patched, err := p.PatchOutboundIPStrategy(config, provider.OutboundIPPreferIPv4)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(patched, &root); err != nil {
		t.Fatal(err)
	}
	rules := xrayOutboundByTag(t, root, "direct")["settings"].(map[string]any)["finalRules"].([]any)
	if len(rules) != 1 {
		t.Fatalf("finalRules=%#v", rules)
	}
	rule := rules[0].(map[string]any)
	if rule["action"] != "allow" || rule["port"] != "9100" {
		t.Fatalf("kept rule=%#v", rule)
	}
}

func TestPatchOutboundIPUnsetAddsDirectAllowForRacing(t *testing.T) {
	p := New()
	config := []byte(`{"outbounds":[{"protocol":"freedom","settings":{"domainStrategy":"UseIPv4v6"},"tag":"direct"}]}`)
	restored, err := p.PatchOutboundIPStrategy(config, provider.OutboundIPUnset)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(restored, &root); err != nil {
		t.Fatal(err)
	}
	direct := xrayOutboundByTag(t, root, "direct")
	assertDirectHappyEyeballs(t, direct)
	assertDirectAllowFirewall(t, direct)
}

func assertDirectHappyEyeballs(t *testing.T, outbound map[string]any) {
	t.Helper()
	if _, exists := outbound["settings"].(map[string]any)["domainStrategy"]; exists {
		t.Fatalf("direct settings=%#v", outbound["settings"])
	}
	sockopt := outbound["streamSettings"].(map[string]any)["sockopt"].(map[string]any)
	if sockopt["domainStrategy"] != "UseIP" {
		t.Fatalf("direct sockopt=%#v", sockopt)
	}
	happy := sockopt["happyEyeballs"].(map[string]any)
	if happy["tryDelayMs"] != float64(xrayHappyEyeballsDelayMs) || happy["prioritizeIPv6"] != false {
		t.Fatalf("direct happyEyeballs=%#v", happy)
	}
}

func assertSocketStrategy(t *testing.T, out map[string]any, want string) {
	t.Helper()
	sock := out["streamSettings"].(map[string]any)["sockopt"].(map[string]any)
	if sock["domainStrategy"] != want || sock["happyEyeballs"] != nil || out["settings"].(map[string]any)["domainStrategy"] != nil {
		t.Fatalf("want socket strategy %s: %#v", want, out)
	}
}

func assertDirectAllowFirewall(t *testing.T, outbound map[string]any) {
	t.Helper()
	settings, _ := outbound["settings"].(map[string]any)
	rules, _ := settings["firewall"].([]any)
	if len(rules) != 1 {
		t.Fatalf("direct firewall=%#v", settings["firewall"])
	}
	rule, _ := rules[0].(map[string]any)
	if rule["action"] != "allow" || len(rule) != 1 {
		t.Fatalf("direct allow rule=%#v", rule)
	}
}

func assertNoFirewall(t *testing.T, outbound map[string]any) {
	t.Helper()
	settings, _ := outbound["settings"].(map[string]any)
	if settings["firewall"] != nil || settings["finalRules"] != nil {
		t.Fatalf("unexpected firewall: %#v", settings["firewall"])
	}
}

func xrayOutboundByTag(t *testing.T, root map[string]any, tag string) map[string]any {
	t.Helper()
	for _, raw := range root["outbounds"].([]any) {
		outbound := raw.(map[string]any)
		if outbound["tag"] == tag {
			return outbound
		}
	}
	t.Fatalf("missing outbound %s", tag)
	return nil
}

func TestXrayFirewallVersions(t *testing.T) {
	for _, tc := range []struct{ version, key, protocol string }{
		{"Xray 26.11.9 (Xray, Penetrates Everything.)", "finalRules", "blackhole"},
		{"Xray 26.12.22 (Xray, Penetrates Everything.)", "firewall", "freedom"},
		{"v27.1.1", "firewall", "freedom"},
	} {
		t.Run(tc.version, func(t *testing.T) {
			n := domain.NodeSpec{CoreVersion: tc.version, InboundTag: "main", AccessPolicy: domain.AccessPolicy{
				Mode: domain.AccessModeWhitelist, Whitelist: []domain.AccessEntry{{Type: "ip", Value: "192.168.1.10"}},
			}}
			config, err := New().RenderServer(n)
			if err != nil {
				t.Fatal(err)
			}
			for _, strategy := range []string{provider.OutboundIPIPv4Only, provider.OutboundIPUnset} {
				config, err = New().PatchOutboundIPStrategy(config, strategy)
				if err != nil {
					t.Fatal(err)
				}
			}
			var root map[string]any
			if err := json.Unmarshal(config, &root); err != nil {
				t.Fatal(err)
			}
			for _, tag := range []string{"direct", "access-direct", "private-block", "access-deny"} {
				out := xrayOutboundByTag(t, root, tag)
				settings := out["settings"].(map[string]any)
				deny := tag == "private-block" || tag == "access-deny"
				if deny && out["protocol"] != tc.protocol {
					t.Fatalf("%s: %#v", tag, out)
				}
				if deny && tc.protocol == "blackhole" {
					continue
				}
				rules, _ := settings[tc.key].([]any)
				if len(rules) != 1 || len(settings) != 1 {
					t.Fatalf("%s: %#v", tag, settings)
				}
				rule := rules[0].(map[string]any)
				if deny {
					if rule["action"] != "block" || rule["delay"] != float64(0) || rule["logLevel"] != "none" {
						t.Fatalf("%s: %#v", tag, rule)
					}
				} else if rule["action"] != "allow" {
					t.Fatalf("%s: %#v", tag, rule)
				}
			}
		})
	}
}

func TestPatchIPKeepsScopedFirewallAndSocketOptions(t *testing.T) {
	config := []byte(`{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"domainStrategy":"ForceIPv6","firewall":[{"action":"allow","network":"udp"},{"action":"block","delay":3}]},"streamSettings":{"sockopt":{"mark":42}}}]}`)
	p := New()
	if got, err := p.CurrentOutboundIPStrategy(config); err != nil || got != provider.OutboundIPIPv6Only {
		t.Fatalf("legacy strategy %s: %v", got, err)
	}
	for _, strategy := range []string{provider.OutboundIPPreferIPv4, provider.OutboundIPUnset} {
		var err error
		config, err = p.PatchOutboundIPStrategy(config, strategy)
		if err != nil {
			t.Fatal(err)
		}
	}
	var root map[string]any
	if err := json.Unmarshal(config, &root); err != nil {
		t.Fatal(err)
	}
	out := xrayOutboundByTag(t, root, "direct")
	settings := out["settings"].(map[string]any)
	rules := settings["firewall"].([]any)
	sock := out["streamSettings"].(map[string]any)["sockopt"].(map[string]any)
	if len(rules) != 2 || rules[0].(map[string]any)["network"] != "udp" || rules[1].(map[string]any)["delay"] != float64(3) || sock["mark"] != float64(42) || settings["domainStrategy"] != nil {
		t.Fatalf("unexpected patched outbound: %#v", out)
	}
}

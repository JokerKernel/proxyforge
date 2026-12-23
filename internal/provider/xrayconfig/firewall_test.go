package xrayconfig

import "testing"

func TestIsBlockRequiresUnconditionalDeny(t *testing.T) {
	protocol, settings := Block(false)
	out := map[string]any{"protocol": protocol, "settings": settings}
	if !IsBlock(out) || !IsBlock(map[string]any{"protocol": "blackhole"}) {
		t.Fatal("missing block outbound")
	}
	out["streamSettings"] = map[string]any{"sockopt": map[string]any{"dialerProxy": "relay"}}
	if IsBlock(out) {
		t.Fatal("firewall ignored by dialerProxy")
	}
	delete(out, "streamSettings")
	for _, key := range []string{"port", "network", "ip"} {
		settings["firewall"] = []any{map[string]any{"action": "block", key: "restricted"}}
		if IsBlock(out) {
			t.Fatalf("conditional block on %s treated as unconditional", key)
		}
	}
	settings["firewall"] = []any{map[string]any{"action": "allow"}, map[string]any{"action": "block"}}
	if IsBlock(out) {
		t.Fatal("ignored earlier allow")
	}
}

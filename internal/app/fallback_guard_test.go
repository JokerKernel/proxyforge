package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"

	"proxyforge/internal/domain"
	"proxyforge/internal/provider"
	"proxyforge/internal/system"
)

func TestFallbackGuardSwitches(t *testing.T) {
	for _, core := range []string{domain.CoreXray, domain.CoreSingBox} {
		t.Run(core, func(t *testing.T) {
			ctx := context.Background()
			runner := &fakeRunner{}
			a, _ := testApp(t, runner)
			p, err := a.Registry.Get(core)
			if err != nil {
				t.Fatal(err)
			}
			n := domain.NodeSpec{ManagedBy: "proxyforge", Core: core, InboundTag: "main", UserName: "one", UUID: "test-uuid", SNI: "example.com", Target: "example.com:443", Port: 443,
				AccessPolicy: domain.AccessPolicy{Mode: domain.AccessModeWhitelist, Whitelist: []domain.AccessEntry{{Type: "domain", Value: "allowed.test"}}},
			}
			if core == domain.CoreXray {
				n.XrayFallbackGuard, n.XrayFallbackPort = true, 61431
			} else {
				n.SingBoxFallbackGuard, n.SingBoxFallbackPort = true, 61431
			}
			render := func(n domain.NodeSpec) []byte {
				b, err := p.RenderServer(n)
				if err != nil {
					t.Fatal(err)
				}
				b, err = p.(provider.FallbackIPProvider).PatchFallbackIPStrategy(b, provider.OutboundIPIPv4Only)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			path := a.Layout.Resolve(p.ConfigPath())
			original := render(n)
			if err := system.AtomicWrite(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			n.ConfigSHA256 = system.SHA256(original)
			if err := a.Store.Save(n); err != nil {
				t.Fatal(err)
			}
			check := func(want FallbackGuardSettings) {
				t.Helper()
				state, err := a.Store.Load(core)
				if err != nil {
					t.Fatal(err)
				}
				got, err := a.FallbackGuardSettings(core)
				if err != nil || got != want {
					t.Fatalf("settings=%+v want=%+v err=%v", got, want, err)
				}
				actual, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(actual, render(state)) || state.ConfigSHA256 != system.SHA256(actual) {
					t.Fatalf("unexpected config or hash: %v\n%s", err, actual)
				}
			}
			initial := FallbackGuardSettings{SNI: n.SNI}
			current := initial
			for _, strict := range []bool{true, false, true, false} {
				next := current
				if strict {
					next.Strict = !next.Strict
				} else {
					next.RestrictHTTP = !next.RestrictHTTP
				}
				restarted, err := a.SetFallbackGuard(ctx, core, current, next)
				if err != nil || !restarted {
					t.Fatalf("restarted=%v err=%v", restarted, err)
				}
				check(next)
				if _, err := a.SetFallbackGuard(ctx, core, current, next); err == nil {
					t.Fatal("accepted stale preview")
				}
				current = next
			}
			runner.failRestart = true
			next := initial
			next.RestrictHTTP = true
			if _, err := a.SetFallbackGuard(ctx, core, initial, next); err == nil {
				t.Fatal("expected restart failure")
			}
			check(initial)
			runner.failRestart = false
			runner.serviceStopped = true
			var root map[string]any
			if err := json.Unmarshal(original, &root); err != nil {
				t.Fatal(err)
			}
			root["manual"] = "keep"
			manual, _ := json.Marshal(root)
			if err := system.AtomicWrite(path, manual, 0600); err != nil {
				t.Fatal(err)
			}
			restarted, err := a.SetFallbackGuard(ctx, core, initial, next)
			if err != nil || restarted {
				t.Fatalf("inactive service: restarted=%v err=%v", restarted, err)
			}
			state, err := a.Store.Load(core)
			if err != nil || state.ConfigSHA256 != "" {
				t.Fatalf("manual config marked managed: %v", err)
			}
			actual, err := os.ReadFile(path)
			if err != nil || !bytes.Contains(actual, []byte(`"manual": "keep"`)) {
				t.Fatal("lost manual setting")
			}
			changed := bytes.ReplaceAll(actual, []byte("example.com"), []byte("manual.test"))
			if err := system.AtomicWrite(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := a.SetFallbackGuard(ctx, core, next, initial); err == nil {
				t.Fatal("overwrote edited fallback rules")
			}
			if got, err := a.FallbackGuardSettings(core); err != nil || got != next {
				t.Fatal("updated state after failed patch")
			}
		})
	}
}

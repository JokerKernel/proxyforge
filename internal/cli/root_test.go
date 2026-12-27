package cli

import (
	"bytes"
	"errors"
	"testing"
)

func TestStableCommandTree(t *testing.T) {
	root := New("test")
	for _, args := range [][]string{{"install"}, {"update"}, {"uninstall"}, {"cleanup"}, {"config", "generate"}, {"config", "client"}, {"config", "reset"}, {"config", "landing"}, {"config", "relay"}, {"service"}} {
		cmd, remaining, err := root.Find(args)
		if err != nil {
			t.Fatalf("find %v: %v", args, err)
		}
		if len(remaining) != 0 {
			t.Fatalf("find %v left %v", args, remaining)
		}
		if cmd.Name() != args[len(args)-1] {
			t.Fatalf("find %v got %s", args, cmd.Name())
		}
	}
	cmd, _, err := root.Find([]string{"upgrade"})
	if err != nil || cmd.Name() != "install" {
		t.Fatalf("upgrade alias resolved to %v, error=%v", cmd, err)
	}
}

func TestVersionOutputIsDetailedAndSkipsRootCheck(t *testing.T) {
	const version = "v1.2.3\ncommit: 0123456789abcdef0123456789abcdef01234567\nbuild date: 2026-08-08T12:00:00Z\ngo: go1.25.0\nplatform: linux/amd64"
	for _, arg := range []string{"--version", "-version", "version"} {
		t.Run(arg, func(t *testing.T) {
			root := newCommand(version, func() error {
				t.Fatal("root check should not run")
				return nil
			})
			var out bytes.Buffer
			root.SetOut(&out)
			if _, err := Execute(root, []string{arg}); err != nil {
				t.Fatal(err)
			}
			if got, want := out.String(), "proxyforge "+version+"\n"; got != want {
				t.Fatalf("version output = %q, want %q", got, want)
			}
		})
	}
}

func TestRejectShortVersionFlag(t *testing.T) {
	if _, err := Execute(New("test"), []string{"-v"}); err == nil {
		t.Fatal("unexpectedly accepted -v")
	}
}

func TestCommandsRequireRootBeforeRunning(t *testing.T) {
	want := errors.New("root required")
	checks := 0
	root := newCommand("test", func() error {
		checks++
		return want
	})
	root.SetArgs([]string{"config", "client", "sing-box"})
	err := root.Execute()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
	if checks != 1 {
		t.Fatalf("root checks = %d, want 1", checks)
	}
}

func TestMenuRequiresRootBeforeRunning(t *testing.T) {
	want := errors.New("root required")
	root := newCommand("test", func() error { return want })
	root.SetArgs(nil)
	if err := root.Execute(); !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

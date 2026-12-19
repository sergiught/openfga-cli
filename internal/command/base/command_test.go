package base

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"charm.land/log/v2"

	"github.com/sergiught/openfga-cli/internal/agentmode"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
)

func TestPlaygroundSubcommandRegistered(t *testing.T) {
	a := cli.New(log.New(io.Discard), config.New(), "test")
	root := New(a).Command()
	cmd, _, err := root.Find([]string{"playground"})
	if err != nil {
		t.Fatalf("find playground command: %v", err)
	}
	if cmd == root || cmd.Name() != "playground" {
		t.Fatal("expected `ofga playground` to launch the TUI explicitly")
	}
}

func TestApplySecretFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, value string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	a := cli.New(log.New(io.Discard), config.New(), "test")
	c := New(a)
	a.APITokenFile = write("token", "api-secret")
	a.ClientSecretFile = write("client", "client-secret")
	a.PrivateKeyFile = write("key", "PEM")
	if err := c.applySecretFiles(); err != nil {
		t.Fatal(err)
	}
	if a.Overrides.APIToken != "api-secret" || a.Overrides.ClientSecret != "client-secret" || a.Overrides.PrivateKey != "PEM" {
		t.Fatalf("runtime secrets were not loaded: %+v", a.Overrides)
	}
}

func TestApplySecretFilesWarnsAboutPermissiveMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not meaningful on Windows")
	}
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := cli.New(log.New(io.Discard), config.New(), "test")
	c := New(a)
	var stderr bytes.Buffer
	c.cmd.SetErr(&stderr)
	a.APITokenFile = path

	if err := c.applySecretFiles(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "chmod 600") {
		t.Fatalf("stderr = %q, want permission warning", stderr.String())
	}
}

// TestFirstUnknownFlag guards CLI-31: a mistyped subcommand that carries a flag
// must not be misreported as an "unknown flag". FirstUnknownFlag must stop at
// the first positional (the intended command path) so cobra's own "unknown
// command"/did-you-mean diagnosis stands, while a genuinely unknown global flag
// that precedes any subcommand is still detected (the original CLI-27 case).
func TestFirstUnknownFlag(t *testing.T) {
	a := cli.New(log.New(io.Discard), config.New(), "test")
	root := New(a).Command()

	cases := []struct {
		name string
		args []string
		want string
	}{
		// CLI-27: unknown global flag before any subcommand is still reported.
		{"unknown long flag before command", []string{"--debu", "stores", "list"}, "--debu"},
		{"unknown value flag before command", []string{"--profil", "x", "stores", "list"}, "--profil"},
		{"unknown flag with inline value", []string{"--bogus=1", "stores"}, "--bogus"},
		// CLI-31: a flag after a (mistyped) subcommand belongs to that subcommand.
		{"mistyped command with unknown flag", []string{"model", "transform", "--file", "x"}, ""},
		{"mistyped command with valid flag", []string{"stores", "creat", "--name", "foo"}, ""},
		{"mistyped command with file flag", []string{"tuples", "ad", "--file", "x"}, ""},
		// Known global flags consume their value token, then the positional stops the scan.
		{"known value flag then mistyped command", []string{"--profile", "local", "stores", "creat", "--name", "x"}, ""},
		{"known shorthand value then mistyped command", []string{"-p", "local", "stores", "creat"}, ""},
		{"known inline value flag then command", []string{"--profile=local", "stores", "creat"}, ""},
		{"known bool flag then command", []string{"--no-color", "stores", "list"}, ""},
		{"known theme flag consumes value", []string{"--theme", "dark", "model", "transfrm"}, ""},
		{"known debug flag then command", []string{"--debug", "stores", "list"}, ""},
		// Terminator and no-flag cases.
		{"terminator", []string{"--", "--file"}, ""},
		{"bare command", []string{"stores", "list"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FirstUnknownFlag(root, tc.args); got != tc.want {
				t.Fatalf("FirstUnknownFlag(%v) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

// TestUnknownSubcommandDiagnosis is the end-to-end counterpart to
// TestFirstUnknownFlag: it drives the real binary (which applies the
// FirstUnknownFlag override in main) to confirm CLI-31 both ways. `model`
// whitelists unknown flags (FParseErrWhitelist), so cobra reaches its "unknown
// command" diagnosis — which the override must no longer clobber — while a
// genuinely unknown global flag before any command must still be reported.
func TestUnknownSubcommandDiagnosis(t *testing.T) {
	home := t.TempDir()
	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"mistyped subcommand keeps unknown command", []string{"model", "transform", "--file", "x"}, `unknown command "transform" for "ofga model"`},
		{"known flag value then mistyped subcommand", []string{"--profile", "local", "model", "transfrm"}, `unknown command "transfrm" for "ofga model"`},
		{"unknown global flag still reported", []string{"--debu", "stores", "list"}, "unknown flag: --debu"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, errb, code := runOfga(t, home, "", nil, tc.args...)
			if code != clierr.CodeUsage {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", code, clierr.CodeUsage, errb)
			}
			if !strings.Contains(errb, tc.wantErr) {
				t.Fatalf("stderr = %q, want it to contain %q", errb, tc.wantErr)
			}
		})
	}
}

// A bad --header used to surface only while a client was being built, as a
// runtime error (exit 1) with a "run with --debug" hint — and not at all for
// commands that build no client. It is a bad invocation, so it is a usage
// error, checked before the command runs, like --jq and -o.
func TestBadHeaderIsAUsageError(t *testing.T) {
	home := t.TempDir()
	cases := []struct {
		name    string
		header  string
		wantErr string
	}{
		{"reserved header", "Authorization: Bearer x", "Authorization"},
		{"missing colon", "NotAHeader", "Name: value"},
		{"invalid name", "Bad Name: x", "not allowed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// `version` builds no client at all, so this only passes if the
			// header is validated up front.
			_, errb, code := runOfga(t, home, "", nil, "--header", tc.header, "version")
			if code != clierr.CodeUsage {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", code, clierr.CodeUsage, errb)
			}
			if !strings.Contains(errb, tc.wantErr) {
				t.Fatalf("stderr = %q, want it to contain %q", errb, tc.wantErr)
			}
		})
	}
}

// TestApplyEnvironmentRejectsUnknownThemeFlag guards CLI-34: an explicit
// --theme with an unknown value is a usage error, while a bad theme coming only
// from the config file keeps its silent fallback.
func TestApplyEnvironmentRejectsUnknownThemeFlag(t *testing.T) {
	// Neutralize the ambient color environment so applyEnvironment reaches the
	// theme branch instead of short-circuiting on NO_COLOR/mono.
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("FORCE_COLOR", "")

	t.Run("explicit bogus flag errors", func(t *testing.T) {
		a := cli.New(log.New(io.Discard), config.New(), "test")
		a.ThemeName = "does-not-exist"
		err := New(a).applyEnvironment()
		if err == nil {
			t.Fatal("expected an error for an unknown --theme value")
		}
		if code := clierr.Code(err); code != clierr.CodeUsage {
			t.Fatalf("clierr.Code = %d, want %d", code, clierr.CodeUsage)
		}
		if !strings.Contains(err.Error(), "unknown theme") {
			t.Fatalf("error = %q, want it to mention the unknown theme", err.Error())
		}
	})

	t.Run("valid explicit flag succeeds", func(t *testing.T) {
		a := cli.New(log.New(io.Discard), config.New(), "test")
		a.ThemeName = "mono"
		if err := New(a).applyEnvironment(); err != nil {
			t.Fatalf("valid --theme mono returned error: %v", err)
		}
	})

	t.Run("bogus config theme falls back silently", func(t *testing.T) {
		a := cli.New(log.New(io.Discard), config.New(), "test")
		a.Config.Theme = "does-not-exist"
		if err := New(a).applyEnvironment(); err != nil {
			t.Fatalf("bogus config theme should not error: %v", err)
		}
	})
}

func TestExampleLinesPreserveRelativeIndentation(t *testing.T) {
	lines := exampleLines("  ofga profiles add ci \\\n    --client-id abc \\\n    --token-url https://issuer.example")
	if len(lines) != 3 {
		t.Fatalf("exampleLines returned %d lines", len(lines))
	}
	if lines[0].text != "ofga profiles add ci \\" {
		t.Fatalf("first line = %q", lines[0].text)
	}
	if lines[1].text != "  --client-id abc \\" || lines[2].text != "  --token-url https://issuer.example" {
		t.Fatalf("continuation indentation lost: %#v", lines)
	}
}

// stubDetector swaps the background probe and restores it, and the style's
// light flag and theme, on cleanup. It returns a pointer to the call count.
func stubDetector(t *testing.T, light bool) *int {
	t.Helper()
	calls := 0
	prev := detectLightBackground
	detectLightBackground = func() bool { calls++; return light }
	t.Cleanup(func() {
		detectLightBackground = prev
		style.SetLight(false)
		style.Apply(theme.Default())
	})
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("FORCE_COLOR", "")
	return &calls
}

func isLightBg(t *testing.T, name string) bool {
	t.Helper()
	l, _ := theme.GetVariant(name, true)
	lr, lg, lb, _ := l.BgBase.RGBA()
	r, g, b, _ := style.BgBase.RGBA()
	return r == lr && g == lg && b == lb
}

func TestApplyEnvironmentAppearance(t *testing.T) {
	run := func(t *testing.T, detector bool, mut func(*cli.CLI)) (*int, error) {
		t.Helper()
		calls := stubDetector(t, detector)
		a := cli.New(log.New(io.Discard), config.New(), "test")
		mut(a)
		err := New(a).applyEnvironment()
		return calls, err
	}

	t.Run("flag light skips detector", func(t *testing.T) {
		calls, err := run(t, false, func(a *cli.CLI) { a.AppearanceName = "light"; a.ThemeName = "gruvbox" })
		if err != nil || *calls != 0 || !style.IsLight() || !isLightBg(t, "gruvbox") {
			t.Fatalf("err=%v calls=%d light=%v", err, *calls, style.IsLight())
		}
	})
	t.Run("flag dark skips detector", func(t *testing.T) {
		calls, err := run(t, true, func(a *cli.CLI) { a.AppearanceName = "dark" })
		if err != nil || *calls != 0 || style.IsLight() {
			t.Fatalf("err=%v calls=%d light=%v", err, *calls, style.IsLight())
		}
	})
	t.Run("config light", func(t *testing.T) {
		calls, err := run(t, false, func(a *cli.CLI) { a.Config.Appearance = "light" })
		if err != nil || *calls != 0 || !style.IsLight() {
			t.Fatalf("err=%v calls=%d light=%v", err, *calls, style.IsLight())
		}
	})
	t.Run("flag beats config", func(t *testing.T) {
		_, err := run(t, false, func(a *cli.CLI) { a.Config.Appearance = "light"; a.AppearanceName = "dark" })
		if err != nil || style.IsLight() {
			t.Fatalf("err=%v light=%v", err, style.IsLight())
		}
	})
	t.Run("auto detector true", func(t *testing.T) {
		calls, err := run(t, true, func(a *cli.CLI) {})
		if err != nil || *calls != 1 || !style.IsLight() {
			t.Fatalf("err=%v calls=%d light=%v", err, *calls, style.IsLight())
		}
		// No theme configured: the default fallback must be the light variant.
		if !isLightBg(t, "aurora") {
			t.Fatal("default theme on a light terminal should be aurora-light")
		}
	})
	t.Run("auto detector false", func(t *testing.T) {
		calls, err := run(t, false, func(a *cli.CLI) { a.AppearanceName = "auto" })
		if err != nil || *calls != 1 || style.IsLight() {
			t.Fatalf("err=%v calls=%d light=%v", err, *calls, style.IsLight())
		}
	})
	t.Run("auto skips the probe for structured output and agent mode", func(t *testing.T) {
		for name, mut := range map[string]func(*cli.CLI){
			"-o json":  func(a *cli.CLI) { a.Output = "json" },
			"-o yaml":  func(a *cli.CLI) { a.Output = "yaml" },
			"-o jsonl": func(a *cli.CLI) { a.Output = "jsonl" },
			"--json":   func(a *cli.CLI) { a.JSON = true },
			"--yaml":   func(a *cli.CLI) { a.YAML = true },
			"agent":    func(a *cli.CLI) { a.Agent.Enabled = true },
		} {
			if needsAppearanceProbe(newProbeCLI(mut)) {
				t.Errorf("%s: structured output must not probe the terminal", name)
			}
			// Set the mode after New: its flag registration resets the defaults.
			calls := stubDetector(t, true)
			a := cli.New(log.New(io.Discard), config.New(), "test")
			c := New(a)
			mut(a)
			if err := c.applyEnvironment(); err != nil || *calls != 0 {
				t.Errorf("%s: err=%v calls=%d, want no probe", name, err, *calls)
			}
		}
		for name, mut := range map[string]func(*cli.CLI){
			"table": func(a *cli.CLI) { a.Output = "table" },
			"text":  func(a *cli.CLI) {},
		} {
			if !needsAppearanceProbe(newProbeCLI(mut)) {
				t.Errorf("%s: styled output should still probe", name)
			}
		}
	})
	t.Run("bogus flag is a usage error", func(t *testing.T) {
		_, err := run(t, false, func(a *cli.CLI) { a.AppearanceName = "bogus" })
		if err == nil || clierr.Code(err) != clierr.CodeUsage {
			t.Fatalf("err = %v, want usage error", err)
		}
		for _, w := range []string{"auto", "dark", "light"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("error %q should name %q", err, w)
			}
		}
	})
	t.Run("bogus config falls back to auto", func(t *testing.T) {
		calls, err := run(t, true, func(a *cli.CLI) { a.Config.Appearance = "bogus" })
		if err != nil || *calls != 1 || !style.IsLight() {
			t.Fatalf("err=%v calls=%d light=%v", err, *calls, style.IsLight())
		}
	})
	t.Run("unknown theme flag on light terminal still errors", func(t *testing.T) {
		_, err := run(t, true, func(a *cli.CLI) { a.ThemeName = "nope" })
		if err == nil || !isLightBg(t, "aurora") {
			t.Fatalf("err=%v, want error with light default applied", err)
		}
	})
}

func TestApplyEnvironmentNeverProbesWhenUncolored(t *testing.T) {
	cases := map[string]func(*cli.CLI){
		"no-color": func(a *cli.CLI) { a.NoColor = true },
		"plain":    func(a *cli.CLI) { a.Plain = true },
		"agent": func(a *cli.CLI) {
			// What resolveAgent sets for agent mode.
			a.Agent = agentmode.State{Enabled: true, Reason: "--agent"}
			a.NoColor = true
		},
		"mono flag":   func(a *cli.CLI) { a.ThemeName = "mono" },
		"mono config": func(a *cli.CLI) { a.Config.Theme = "mono" },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			calls := stubDetector(t, true)
			a := cli.New(log.New(io.Discard), config.New(), "test")
			mut(a)
			if err := New(a).applyEnvironment(); err != nil {
				t.Fatal(err)
			}
			if *calls != 0 {
				t.Fatalf("detector called %d times", *calls)
			}
		})
	}
	for _, env := range []string{"NO_COLOR", "TERM"} {
		t.Run(env, func(t *testing.T) {
			calls := stubDetector(t, true)
			if env == "NO_COLOR" {
				t.Setenv("NO_COLOR", "1")
			} else {
				t.Setenv("TERM", "dumb")
			}
			a := cli.New(log.New(io.Discard), config.New(), "test")
			if err := New(a).applyEnvironment(); err != nil {
				t.Fatal(err)
			}
			if *calls != 0 {
				t.Fatalf("detector called %d times", *calls)
			}
		})
	}
}

func newProbeCLI(mut func(*cli.CLI)) *cli.CLI {
	a := cli.New(log.New(io.Discard), config.New(), "test")
	mut(a)
	return a
}

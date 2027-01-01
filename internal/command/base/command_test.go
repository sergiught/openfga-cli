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

// colorEnv turns colour on for the test and restores the style's light flag and
// theme on cleanup.
func colorEnv(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		style.SetLight(false)
		style.Apply(theme.Default())
	})
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("FORCE_COLOR", "")
}

func isLightBg(t *testing.T, name string) bool {
	t.Helper()
	l, _ := theme.GetVariant(name, true)
	lr, lg, lb, _ := l.BgBase.RGBA()
	r, g, b, _ := style.BgBase.RGBA()
	return r == lr && g == lg && b == lb
}

func TestApplyEnvironmentAppearance(t *testing.T) {
	run := func(t *testing.T, mut func(*cli.CLI)) error {
		t.Helper()
		colorEnv(t)
		a := cli.New(log.New(io.Discard), config.New(), "test")
		mut(a)
		return New(a).applyEnvironment()
	}

	for name, tc := range map[string]struct {
		flag, config string
		light        bool
	}{
		"unset":              {},
		"flag light":         {flag: "light", light: true},
		"flag dark":          {flag: "dark"},
		"flag auto":          {flag: "auto"},
		"config light":       {config: "light", light: true},
		"flag beats config":  {flag: "dark", config: "light"},
		"bogus config: auto": {config: "bogus"},
	} {
		t.Run(name, func(t *testing.T) {
			err := run(t, func(a *cli.CLI) { a.AppearanceName, a.Config.Appearance = tc.flag, tc.config })
			if err != nil || style.IsLight() != tc.light || isLightBg(t, "aurora") != tc.light {
				t.Fatalf("err=%v light=%v, want light=%v", err, style.IsLight(), tc.light)
			}
		})
	}
	t.Run("the light variant of a chosen theme", func(t *testing.T) {
		err := run(t, func(a *cli.CLI) { a.AppearanceName = "light"; a.ThemeName = "gruvbox" })
		if err != nil || !isLightBg(t, "gruvbox") {
			t.Fatalf("err=%v light=%v", err, style.IsLight())
		}
	})
	t.Run("bogus flag is a usage error", func(t *testing.T) {
		err := run(t, func(a *cli.CLI) { a.AppearanceName = "bogus" })
		if err == nil || clierr.Code(err) != clierr.CodeUsage {
			t.Fatalf("err = %v, want usage error", err)
		}
		for _, w := range []string{"auto", "dark", "light"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("error %q should name %q", err, w)
			}
		}
	})
	for name, off := range map[string]func(*testing.T, *cli.CLI){
		"--no-color": func(_ *testing.T, a *cli.CLI) { a.NoColor = true },
		"--plain":    func(_ *testing.T, a *cli.CLI) { a.Plain = true },
		"NO_COLOR":   func(t *testing.T, _ *cli.CLI) { t.Setenv("NO_COLOR", "1") },
	} {
		for flag, set := range map[string]func(*cli.CLI){
			"--appearance": func(a *cli.CLI) { a.AppearanceName = "bogus" },
			"--theme":      func(a *cli.CLI) { a.ThemeName = "bogus" },
		} {
			t.Run("bogus "+flag+" is a usage error without colour: "+name, func(t *testing.T) {
				err := run(t, func(a *cli.CLI) { set(a); off(t, a) })
				if err == nil || clierr.Code(err) != clierr.CodeUsage {
					t.Fatalf("err = %v, want usage error", err)
				}
				if style.Active.Name != "mono" {
					t.Errorf("theme = %s, want mono: the error is printed without colour too", style.Active.Name)
				}
			})
		}
	}
	t.Run("unknown theme flag under light still errors", func(t *testing.T) {
		err := run(t, func(a *cli.CLI) { a.AppearanceName = "light"; a.ThemeName = "nope" })
		if err == nil || !isLightBg(t, "aurora") {
			t.Fatalf("err=%v, want error with light default applied", err)
		}
	})
}

// The banner is part of the help, so it follows the flags like the rest of it.
func TestHelpBannerFollowsTheFlags(t *testing.T) {
	for _, args := range [][]string{{"--appearance", "light"}, {"--theme", "gruvbox"}} {
		colorEnv(t)
		a := cli.New(log.New(io.Discard), config.New(), "test")
		c := New(a)
		var out bytes.Buffer
		c.cmd.SetOut(&out)
		c.cmd.SetArgs(append(args, "--help"))
		if err := c.cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if want := style.Gradient("ofga"); !strings.Contains(out.String(), want) {
			t.Errorf("%v: the banner is not in the chosen colours, want %q in it", args, want)
		}
		style.SetLight(false)
		style.Apply(theme.Default())
	}
}

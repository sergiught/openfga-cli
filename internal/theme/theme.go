// Package theme defines named color palettes for the CLI and TUI. Each theme
// assigns semantic roles (primary, accent, success, …) to concrete colors,
// inspired by charmbracelet/crush's Styles approach. The active theme drives
// every style in the style package.
package theme

import (
	"image/color"
	"sort"

	lipgloss "charm.land/lipgloss/v2"
)

// Theme is a semantic palette. Colors are concrete (dark-terminal tuned) so the
// look is consistent and vivid, matching the Crush aesthetic.
type Theme struct {
	Name string

	// Identity
	Primary   color.Color // headline accent (logo, active tab, cursor)
	Secondary color.Color // supporting accent
	Accent    color.Color // links, computed edges
	Keyword   color.Color // emphasis (modes, keywords)
	Violet    color.Color // second accent: types in the model and the store name
	Magenta   color.Color // second accent: selection + palette highlights
	Orange    color.Color // third accent: POST and numbers in a log (falls back to Warning)

	// Foreground tiers
	FgBase   color.Color
	FgSubtle color.Color
	FgFaint  color.Color

	// Background tiers
	BgBase      color.Color
	BgPanel     color.Color // sidebar, rail, side panel: one step off the base
	BgRaised    color.Color // fields, buttons, command bar: a second step
	BgHighlight color.Color // buttons, chips, selected row, under the pointer: a third step
	BgOverlay   color.Color // scrim/shadow behind dialogs
	Separator   color.Color

	// Status
	Success color.Color
	Warning color.Color
	Error   color.Color
	Info    color.Color

	// OnAccent is the text color placed on top of Primary backgrounds.
	OnAccent color.Color

	// GradStartHex/GradEndHex define the brand gradient endpoints as hex
	// strings (blended per-rune by style.Gradient). Empty = solid Primary.
	GradStartHex string
	GradEndHex   string
}

func col(hex string) color.Color { return lipgloss.Color(hex) }

var registry = map[string]Theme{
	// aurora is the signature ofga theme: a cool slate built around OpenFGA's
	// brand gradient (electric cyan → mint green, from the logo SVG), with warm
	// complements for status. It is the default.
	"aurora": {
		Name:         "aurora",
		Primary:      col("#43D9E4"), // cyan — focus, active nav, cursor, titles
		Secondary:    col("#86EDA0"), // mint — selection accent
		Accent:       col("#4FDDBF"), // aqua — keys, links, computed edges
		Keyword:      col("#6CB8F5"), // sky — emphasis (modes, "or")
		Violet:       col("#A78BFF"),
		Magenta:      col("#F67FC6"),
		FgBase:       col("#E4EAEF"),
		FgSubtle:     col("#96A2B1"),
		FgFaint:      col("#768496"),
		BgBase:       col("#0C1016"),
		BgPanel:      col("#121822"),
		BgRaised:     col("#1A2331"),
		BgHighlight:  col("#263347"),
		BgOverlay:    col("#070A0E"),
		Separator:    col("#2C394D"),
		Success:      col("#86EDA0"),
		Warning:      col("#FFC24B"),
		Error:        col("#FF6B85"),
		Info:         col("#6CB8F5"),
		OnAccent:     col("#071317"),
		GradStartHex: "#43D9E4",
		GradEndHex:   "#86EDA0",
	},
	"charm": {
		Name:        "charm",
		Primary:     col("#8B5CF6"),
		Secondary:   col("#2DD4BF"),
		Accent:      col("#22D3EE"),
		Keyword:     col("#FF6AC1"),
		FgBase:      col("#E5E7EB"),
		FgSubtle:    col("#9CA3AF"),
		FgFaint:     col("#7F8794"),
		BgBase:      col("#16161E"),
		BgPanel:     col("#1E1E2C"),
		BgRaised:    col("#26263A"),
		BgHighlight: col("#31314A"),
		BgOverlay:   col("#0E0E14"),
		Separator:   col("#3A3A4E"),
		Success:     col("#4ADE80"),
		Warning:     col("#FBBF24"),
		Orange:      col("#FB923C"),
		Error:       col("#F87171"),
		Info:        col("#60A5FA"),
		OnAccent:    col("#0B0B12"),
	},
	"catppuccin": {
		Name:         "catppuccin",
		Primary:      col("#CBA6F7"),
		Secondary:    col("#A6E3A1"),
		Accent:       col("#89DCEB"),
		Keyword:      col("#F5C2E7"),
		FgBase:       col("#CDD6F4"),
		FgSubtle:     col("#A6ADC8"),
		FgFaint:      col("#8B8FA5"),
		BgBase:       col("#1E1E2E"),
		BgPanel:      col("#27283A"),
		BgRaised:     col("#313244"),
		BgHighlight:  col("#3D3F53"),
		BgOverlay:    col("#11111B"),
		Separator:    col("#45475A"),
		Success:      col("#A6E3A1"),
		Warning:      col("#F9E2AF"),
		Orange:       col("#FAB387"),
		Error:        col("#F38BA8"),
		Info:         col("#89B4FA"),
		OnAccent:     col("#1E1E2E"),
		GradStartHex: "#CBA6F7",
		GradEndHex:   "#74C7EC",
	},
	"dracula": {
		Name:         "dracula",
		Primary:      col("#BD93F9"),
		Secondary:    col("#50FA7B"),
		Accent:       col("#8BE9FD"),
		Keyword:      col("#FF79C6"),
		FgBase:       col("#F8F8F2"),
		FgSubtle:     col("#BFBFD0"),
		FgFaint:      col("#929BBC"),
		BgBase:       col("#282A36"),
		BgPanel:      col("#313340"),
		BgRaised:     col("#383B4A"),
		BgHighlight:  col("#424558"),
		BgOverlay:    col("#191A21"),
		Separator:    col("#44475A"),
		Success:      col("#50FA7B"),
		Warning:      col("#F1FA8C"),
		Orange:       col("#FFB86C"),
		Error:        col("#FF8C84"),
		Info:         col("#8BE9FD"),
		OnAccent:     col("#282A36"),
		GradStartHex: "#BD93F9",
		GradEndHex:   "#FF79C6",
	},
	"nord": {
		Name:         "nord",
		Primary:      col("#88C0D0"),
		Secondary:    col("#A3BE8C"),
		Accent:       col("#8FBCBB"),
		Keyword:      col("#B48EAD"),
		FgBase:       col("#ECEFF4"),
		FgSubtle:     col("#D8DEE9"),
		FgFaint:      col("#9FA9BC"),
		BgBase:       col("#2E3440"),
		BgPanel:      col("#373E4C"),
		BgRaised:     col("#3F4656"),
		BgHighlight:  col("#475062"),
		BgOverlay:    col("#242933"),
		Separator:    col("#434C5E"),
		Success:      col("#A3BE8C"),
		Warning:      col("#EBCB8B"),
		Orange:       col("#D08770"),
		Error:        col("#D8999C"),
		Info:         col("#81A1C1"),
		OnAccent:     col("#0E1116"),
		GradStartHex: "#8FBCBB",
		GradEndHex:   "#82A2C2",
	},
	"tokyonight": {
		Name:         "tokyonight",
		Primary:      col("#7AA2F7"),
		Secondary:    col("#9ECE6A"),
		Accent:       col("#2AC3DE"),
		Keyword:      col("#BB9AF7"),
		FgBase:       col("#C0CAF5"),
		FgSubtle:     col("#A9B1D6"),
		FgFaint:      col("#8088B1"),
		BgBase:       col("#1A1B26"),
		BgPanel:      col("#1F2231"),
		BgRaised:     col("#24283B"),
		BgHighlight:  col("#2F344D"),
		BgOverlay:    col("#15161E"),
		Separator:    col("#414868"),
		Success:      col("#9ECE6A"),
		Warning:      col("#E0AF68"),
		Orange:       col("#FF9E64"),
		Error:        col("#F7768E"),
		Info:         col("#7AA2F7"),
		OnAccent:     col("#1A1B26"),
		GradStartHex: "#7AA2F7",
		GradEndHex:   "#BB9AF7",
	},
	"gruvbox": {
		Name:        "gruvbox",
		Primary:     col("#FE8019"),
		Secondary:   col("#B8BB26"),
		Accent:      col("#83A598"),
		Keyword:     col("#D3869B"),
		FgBase:      col("#EBDBB2"),
		FgSubtle:    col("#BDAE93"),
		FgFaint:     col("#A49684"),
		BgBase:      col("#282828"),
		BgPanel:     col("#32302F"),
		BgRaised:    col("#3C3836"),
		BgHighlight: col("#48423F"),
		BgOverlay:   col("#1D2021"),
		Separator:   col("#504945"),
		Success:     col("#B8BB26"),
		Warning:     col("#FABD2F"),
		Orange:      col("#FE8019"),
		Error:       col("#FF8767"),
		Info:        col("#83A598"),
		OnAccent:    col("#1D2021"),
	},
}

// lightRegistry holds the light-terminal variant of every registry theme.
// Each is contrast-checked in theme_test.go; Name stays the base theme name.
var lightRegistry = map[string]Theme{
	"aurora": {
		Name:         "aurora",
		Primary:      col("#007A94"),
		Secondary:    col("#1A7F37"),
		Accent:       col("#00796B"),
		Keyword:      col("#0A5FC2"),
		Violet:       col("#6B4FD8"),
		Magenta:      col("#C0307F"),
		Orange:       col("#B3560A"),
		FgBase:       col("#16202B"),
		FgSubtle:     col("#4A5666"),
		FgFaint:      col("#5F6B7A"),
		BgBase:       col("#F6F8FA"),
		BgPanel:      col("#EBEEF0"),
		BgRaised:     col("#E1E4E7"),
		BgHighlight:  col("#D6D9DD"),
		BgOverlay:    col("#CDD5DF"),
		Separator:    col("#C2CBD6"),
		Success:      col("#1A7F37"),
		Warning:      col("#8F6200"),
		Error:        col("#C8233F"),
		Info:         col("#0A5FC2"),
		OnAccent:     col("#FFFFFF"),
		GradStartHex: "#007A94",
		GradEndHex:   "#1A7F37",
	},
	"charm": {
		Name:        "charm",
		Primary:     col("#6D28D9"),
		Secondary:   col("#0F766E"),
		Accent:      col("#0E7490"),
		Keyword:     col("#BE185D"),
		Violet:      col("#6D28D9"),
		Magenta:     col("#BE185D"),
		Orange:      col("#C2410C"),
		FgBase:      col("#1F2230"),
		FgSubtle:    col("#4B5060"),
		FgFaint:     col("#5E6372"),
		BgBase:      col("#FAFAFC"),
		BgPanel:     col("#F0F0F2"),
		BgRaised:    col("#E6E6E9"),
		BgHighlight: col("#DBDBDF"),
		BgOverlay:   col("#D6D6E2"),
		Separator:   col("#CDCDDA"),
		Success:     col("#15803D"),
		Warning:     col("#A16207"),
		Error:       col("#BF0012"),
		Info:        col("#1D4ED8"),
		OnAccent:    col("#FFFFFF"),
	},
	"catppuccin": {
		Name:         "catppuccin",
		Primary:      col("#8839EF"),
		Secondary:    col("#2F7D1F"),
		Accent:       col("#127A80"),
		Keyword:      col("#1962F5"),
		Violet:       col("#4F63D7"),
		Magenta:      col("#B83C96"),
		Orange:       col("#BB4B05"),
		FgBase:       col("#3C3F58"),
		FgSubtle:     col("#4C4F69"),
		FgFaint:      col("#5C5F77"),
		BgBase:       col("#EFF1F5"),
		BgPanel:      col("#E4E6EB"),
		BgRaised:     col("#DADEE4"),
		BgHighlight:  col("#D5D8DF"),
		BgOverlay:    col("#DCE0E8"),
		Separator:    col("#BCC0CC"),
		Success:      col("#2F7D1F"),
		Warning:      col("#9B610E"),
		Error:        col("#B80028"),
		Info:         col("#13788A"),
		OnAccent:     col("#FFFFFF"),
		GradStartHex: "#8839EF",
		GradEndHex:   "#0B7A8C",
	},
	"dracula": {
		Name:         "dracula",
		Primary:      col("#644AC9"),
		Secondary:    col("#14710A"),
		Accent:       col("#036A96"),
		Keyword:      col("#A3144D"),
		Violet:       col("#644AC9"),
		Magenta:      col("#A3144D"),
		Orange:       col("#A34D14"),
		FgBase:       col("#1F1F1F"),
		FgSubtle:     col("#4A4733"),
		FgFaint:      col("#6C664B"),
		BgBase:       col("#FFFBEB"),
		BgPanel:      col("#F4F1E1"),
		BgRaised:     col("#EAE7D8"),
		BgHighlight:  col("#DFDCCE"),
		BgOverlay:    col("#DEDACA"),
		Separator:    col("#CFCFDE"),
		Success:      col("#14710A"),
		Warning:      col("#846E15"),
		Error:        col("#B5241A"),
		Info:         col("#036A96"),
		OnAccent:     col("#FFFFFF"),
		GradStartHex: "#644AC9",
		GradEndHex:   "#A3144D",
	},
	"nord": {
		Name:         "nord",
		Primary:      col("#4C6A92"),
		Secondary:    col("#4D7739"),
		Accent:       col("#37767C"),
		Keyword:      col("#4E6F97"),
		Violet:       col("#8A5E86"),
		Magenta:      col("#8A5E86"),
		Orange:       col("#A2593C"),
		FgBase:       col("#2E3440"),
		FgSubtle:     col("#434C5E"),
		FgFaint:      col("#4C566A"),
		BgBase:       col("#ECEFF4"),
		BgPanel:      col("#E3E6EB"),
		BgRaised:     col("#D8E0E3"),
		BgHighlight:  col("#D1D4DA"),
		BgOverlay:    col("#D8DEE9"),
		Separator:    col("#C5CCD8"),
		Success:      col("#4D7739"),
		Warning:      col("#8C660F"),
		Error:        col("#A8424C"),
		Info:         col("#4C6A92"),
		OnAccent:     col("#FFFFFF"),
		GradStartHex: "#52719A",
		GradEndHex:   "#8A5E86",
	},
	"tokyonight": {
		Name:         "tokyonight",
		Primary:      col("#2161C4"),
		Secondary:    col("#526D35"),
		Accent:       col("#006D92"),
		Keyword:      col("#8230EE"),
		Violet:       col("#7847BD"),
		Magenta:      col("#8230EE"),
		Orange:       col("#9C5100"),
		FgBase:       col("#253B6E"),
		FgSubtle:     col("#46578F"),
		FgFaint:      col("#505C90"),
		BgBase:       col("#E1E2E7"),
		BgPanel:      col("#DADDE4"),
		BgRaised:     col("#D2D8E0"),
		BgHighlight:  col("#CAD0DB"),
		BgOverlay:    col("#C4C8DA"),
		Separator:    col("#A8AECB"),
		Success:      col("#526D35"),
		Warning:      col("#7D6037"),
		Error:        col("#A80032"),
		Info:         col("#2161C4"),
		OnAccent:     col("#FFFFFF"),
		GradStartHex: "#2264C9",
		GradEndHex:   "#8648DB",
	},
	"gruvbox": {
		Name:        "gruvbox",
		Primary:     col("#AF3A03"),
		Secondary:   col("#75700E"),
		Accent:      col("#417957"),
		Keyword:     col("#076678"),
		Violet:      col("#8F3F71"),
		Magenta:     col("#8F3F71"),
		Orange:      col("#AF3A03"),
		FgBase:      col("#3C3836"),
		FgSubtle:    col("#504945"),
		FgFaint:     col("#665C54"),
		BgBase:      col("#FBF1C7"),
		BgPanel:     col("#F4ECC2"),
		BgRaised:    col("#EFE6BD"),
		BgHighlight: col("#E0D7B2"),
		BgOverlay:   col("#D5C4A1"),
		Separator:   col("#BDAE93"),
		Success:     col("#75700E"),
		Warning:     col("#976311"),
		Error:       col("#9D0006"),
		Info:        col("#076678"),
		OnAccent:    col("#FBF1C7"),
	},
}

// monoTheme uses the terminal's default colors only (NO_COLOR friendly).
func monoTheme() Theme {
	n := lipgloss.NoColor{}
	return Theme{
		Name: "mono", Primary: n, Secondary: n, Accent: n, Keyword: n, Violet: n, Magenta: n, Orange: n,
		FgBase: n, FgSubtle: n, FgFaint: n,
		BgBase: n, BgPanel: n, BgRaised: n, BgHighlight: n, BgOverlay: n, Separator: n,
		Success: n, Warning: n, Error: n, Info: n, OnAccent: n,
	}
}

// Names returns the available theme names, sorted, with "mono" last.
func Names() []string {
	names := make([]string, 0, len(registry)+1)
	for n := range registry {
		names = append(names, n)
	}
	sort.Strings(names)
	return append(names, "mono")
}

// Get returns a theme by name and whether it was found.
func Get(name string) (Theme, bool) { return GetVariant(name, false) }

// GetVariant returns a theme by name, choosing the light variant when light is
// true. mono has no variants and is returned for both.
func GetVariant(name string, light bool) (Theme, bool) {
	if name == "mono" {
		return monoTheme(), true
	}
	if light {
		t, ok := lightRegistry[name]
		return t, ok
	}
	t, ok := registry[name]
	return t, ok
}

// Default returns the default theme (Aurora — OpenFGA's signature look).
func Default() Theme { return registry["aurora"] }

// Mono returns the no-color theme.
func Mono() Theme { return monoTheme() }

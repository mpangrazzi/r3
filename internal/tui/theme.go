package tui

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/store"
)

// palette is one complete UX + syntax highlighting theme in the r3 TUI Design System.
type palette struct {
	name        string
	label       string
	chromaStyle string
	dark        bool

	sidebarBG string // ANSI SGR background sequence for sidebar / secondary pane
	mainBG    string // ANSI SGR background sequence for main editor pane
	cardBG    string // ANSI SGR background sequence for elevated cards / flow boxes
	headerBGS string // ANSI SGR background sequence for full-width header bar
	footerBGS string // ANSI SGR background sequence for full-width footer bar
	activeBG  string // ANSI SGR background sequence for selected row highlight
	addBG     string // ANSI SGR background sequence for added diff lines
	delBG     string // ANSI SGR background sequence for removed diff lines
	addWordBG string // 256-color SGR for intraline added words
	delWordBG string // 256-color SGR for intraline removed words
	searchBG  string // ANSI SGR background sequence for search matches

	borderMuted   color.Color
	borderFocused color.Color
	headerBG      color.Color
	footerBG      color.Color
	tabActiveBG   color.Color
	tabActiveFG   color.Color
	tabIdleFG     color.Color
	keycapBG      color.Color
	keycapFG      color.Color
	textPrimary   color.Color
	textMuted     color.Color
	accentColor   color.Color
	cyanColor     color.Color
	addColor      color.Color
	delColor      color.Color
	warnColor     color.Color
	scrollTrack   color.Color
	scrollThumb   color.Color

	// Only the paper palettes set these. A strip makes panels square, with the
	// title on a filled bar.
	strip, stripInk         color.Color // the focused panel's title bar
	stripIdle, stripIdleInk color.Color
	live                    color.Color   // fill of the GOAL tag and the main keys
	areaTiles               []color.Color // fills behind a Code Area's number, in turn
}

// paperTiles number the Code Areas. None is close to the live amber. An
// Overview has about six Code Areas; after six the colors repeat.
var paperTiles = []color.Color{
	lipgloss.Color("#93a2e3"), lipgloss.Color("#e08a63"), lipgloss.Color("#c576bd"), lipgloss.Color("#7fb3a6"), lipgloss.Color("#c9b06a"), lipgloss.Color("#b39a7e"),
}

var tileInk = lipgloss.Color("#131d1f")

// fewColors is set on a terminal with 16 colors or fewer, where cream turns red.
var fewColors bool

// builtinThemes is the ordered registry of UX + syntax color themes.
var builtinThemes = []palette{
	textualDarkPalette(),
	tokyoNightPalette(),
	catppuccinPalette(),
	gruvboxPalette(),
	githubLightPalette(),
	paperPalette(),
	paperNightPalette(),
}

var currentPalette = textualDarkPalette()

var (
	cachedChromaStyle *chroma.Style
	borderMutedSty    lipgloss.Style
	borderFocusedSty  lipgloss.Style
	titleMutedSty     lipgloss.Style
	titleFocusedSty   lipgloss.Style
	textMutedSty      lipgloss.Style
	cyanSty           lipgloss.Style
	cyanBoldSty       lipgloss.Style
	keycapKeySty      lipgloss.Style
	keycapLabelSty    lipgloss.Style
	hotKeySty         lipgloss.Style
	hotLabelSty       lipgloss.Style
	progressFillSty   lipgloss.Style
	progressEmptySty  lipgloss.Style
	tabActiveSty      lipgloss.Style
	tabIdleSty        lipgloss.Style
	selectionSty      lipgloss.Style
	mainBGColor       color.Color
	scrollTrackStr    string
	scrollThumbStr    string
	activePillStr     string
)

func init() {
	applyPalette(currentPalette)
}

func textualDarkPalette() palette {
	return palette{
		name:          "textual-dark",
		label:         "Textual Dark",
		chromaStyle:   "monokai",
		dark:          true,
		sidebarBG:     "\x1b[48;2;21;25;38m",
		mainBG:        "\x1b[48;2;17;21;32m",
		cardBG:        "\x1b[48;2;25;31;46m",
		headerBGS:     "\x1b[48;2;27;33;52m",
		footerBGS:     "\x1b[48;2;22;27;42m",
		activeBG:      "\x1b[48;2;39;49;75m",
		addBG:         "\x1b[48;2;22;58;36m",
		delBG:         "\x1b[48;2;68;24;30m",
		addWordBG:     "\x1b[48;5;22m",
		delWordBG:     "\x1b[48;5;88m",
		searchBG:      "\x1b[48;2;130;98;18m",
		borderMuted:   lipgloss.Color("#2b344d"),
		borderFocused: lipgloss.Color("#8394ff"),
		headerBG:      lipgloss.Color("#1b2134"),
		footerBG:      lipgloss.Color("#161b2a"),
		tabActiveBG:   lipgloss.Color("#8394ff"),
		tabActiveFG:   lipgloss.Color("#0f111a"),
		tabIdleFG:     lipgloss.Color("#8b97b4"),
		keycapBG:      lipgloss.Color("#26304a"),
		keycapFG:      lipgloss.Color("#89b4fa"),
		textPrimary:   lipgloss.Color("#e6ebf5"),
		textMuted:     lipgloss.Color("#909dbb"),
		accentColor:   lipgloss.Color("#8394ff"),
		cyanColor:     lipgloss.Color("#56d4dd"),
		addColor:      lipgloss.Color("#4ade80"),
		delColor:      lipgloss.Color("#f87171"),
		warnColor:     lipgloss.Color("#fbbf24"),
		scrollTrack:   lipgloss.Color("#252d44"),
		scrollThumb:   lipgloss.Color("#8394ff"),
	}
}

func tokyoNightPalette() palette {
	return palette{
		name:          "tokyo-night",
		label:         "Tokyo Night",
		chromaStyle:   "tokyonight-night",
		dark:          true,
		sidebarBG:     "\x1b[48;2;22;22;30m",
		mainBG:        "\x1b[48;2;26;27;38m",
		cardBG:        "\x1b[48;2;31;35;53m",
		headerBGS:     "\x1b[48;2;31;35;53m",
		footerBGS:     "\x1b[48;2;22;22;30m",
		activeBG:      "\x1b[48;2;41;46;66m",
		addBG:         "\x1b[48;2;26;58;42m",
		delBG:         "\x1b[48;2;66;28;38m",
		addWordBG:     "\x1b[48;5;22m",
		delWordBG:     "\x1b[48;5;88m",
		searchBG:      "\x1b[48;2;120;90;24m",
		borderMuted:   lipgloss.Color("#3b4261"),
		borderFocused: lipgloss.Color("#7aa2f7"),
		headerBG:      lipgloss.Color("#1f2335"),
		footerBG:      lipgloss.Color("#16161e"),
		tabActiveBG:   lipgloss.Color("#7aa2f7"),
		tabActiveFG:   lipgloss.Color("#15161e"),
		tabIdleFG:     lipgloss.Color("#9aa5ce"),
		keycapBG:      lipgloss.Color("#292e42"),
		keycapFG:      lipgloss.Color("#7dcfff"),
		textPrimary:   lipgloss.Color("#c0caf5"),
		textMuted:     lipgloss.Color("#8f98bf"),
		accentColor:   lipgloss.Color("#bb9af7"),
		cyanColor:     lipgloss.Color("#7dcfff"),
		addColor:      lipgloss.Color("#9ece6a"),
		delColor:      lipgloss.Color("#f7768e"),
		warnColor:     lipgloss.Color("#e0af68"),
		scrollTrack:   lipgloss.Color("#292e42"),
		scrollThumb:   lipgloss.Color("#7aa2f7"),
	}
}

func catppuccinPalette() palette {
	return palette{
		name:          "catppuccin",
		label:         "Catppuccin Mocha",
		chromaStyle:   "catppuccin-mocha",
		dark:          true,
		sidebarBG:     "\x1b[48;2;24;24;37m",
		mainBG:        "\x1b[48;2;30;30;46m",
		cardBG:        "\x1b[48;2;49;50;68m",
		headerBGS:     "\x1b[48;2;24;24;37m",
		footerBGS:     "\x1b[48;2;17;17;27m",
		activeBG:      "\x1b[48;2;57;59;80m",
		addBG:         "\x1b[48;2;30;62;45m",
		delBG:         "\x1b[48;2;74;32;44m",
		addWordBG:     "\x1b[48;5;22m",
		delWordBG:     "\x1b[48;5;88m",
		searchBG:      "\x1b[48;2;130;100;28m",
		borderMuted:   lipgloss.Color("#45475a"),
		borderFocused: lipgloss.Color("#cba6f7"),
		headerBG:      lipgloss.Color("#181825"),
		footerBG:      lipgloss.Color("#11111b"),
		tabActiveBG:   lipgloss.Color("#cba6f7"),
		tabActiveFG:   lipgloss.Color("#11111b"),
		tabIdleFG:     lipgloss.Color("#a6adc8"),
		keycapBG:      lipgloss.Color("#313244"),
		keycapFG:      lipgloss.Color("#89dceb"),
		textPrimary:   lipgloss.Color("#cdd6f4"),
		textMuted:     lipgloss.Color("#a4abc4"),
		accentColor:   lipgloss.Color("#cba6f7"),
		cyanColor:     lipgloss.Color("#89dceb"),
		addColor:      lipgloss.Color("#a6e3a1"),
		delColor:      lipgloss.Color("#f38ba8"),
		warnColor:     lipgloss.Color("#f9e2af"),
		scrollTrack:   lipgloss.Color("#313244"),
		scrollThumb:   lipgloss.Color("#cba6f7"),
	}
}

func gruvboxPalette() palette {
	return palette{
		name:          "gruvbox",
		label:         "Gruvbox Dark",
		chromaStyle:   "gruvbox",
		dark:          true,
		sidebarBG:     "\x1b[48;2;29;32;33m",
		mainBG:        "\x1b[48;2;40;40;40m",
		cardBG:        "\x1b[48;2;50;48;47m",
		headerBGS:     "\x1b[48;2;50;48;47m",
		footerBGS:     "\x1b[48;2;29;32;33m",
		activeBG:      "\x1b[48;2;60;55;52m",
		addBG:         "\x1b[48;2;45;64;36m",
		delBG:         "\x1b[48;2;80;32;28m",
		addWordBG:     "\x1b[48;5;22m",
		delWordBG:     "\x1b[48;5;88m",
		searchBG:      "\x1b[48;2;140;100;20m",
		borderMuted:   lipgloss.Color("#504945"),
		borderFocused: lipgloss.Color("#fabd2f"),
		headerBG:      lipgloss.Color("#32302f"),
		footerBG:      lipgloss.Color("#1d2021"),
		tabActiveBG:   lipgloss.Color("#fabd2f"),
		tabActiveFG:   lipgloss.Color("#1d2021"),
		tabIdleFG:     lipgloss.Color("#b8aa96"),
		keycapBG:      lipgloss.Color("#3c3836"),
		keycapFG:      lipgloss.Color("#8ec07c"),
		textPrimary:   lipgloss.Color("#ebdbb2"),
		textMuted:     lipgloss.Color("#b8aa96"),
		accentColor:   lipgloss.Color("#fe8019"),
		cyanColor:     lipgloss.Color("#8ec07c"),
		addColor:      lipgloss.Color("#b8bb26"),
		delColor:      lipgloss.Color("#ff8172"),
		warnColor:     lipgloss.Color("#fabd2f"),
		scrollTrack:   lipgloss.Color("#3c3836"),
		scrollThumb:   lipgloss.Color("#fabd2f"),
	}
}

func githubLightPalette() palette {
	return palette{
		name:          "github-light",
		label:         "GitHub Light",
		chromaStyle:   "github",
		dark:          false,
		sidebarBG:     "\x1b[48;2;238;241;246m",
		mainBG:        "\x1b[48;2;255;255;255m",
		cardBG:        "\x1b[48;2;243;246;251m",
		headerBGS:     "\x1b[48;2;226;232;240m",
		footerBGS:     "\x1b[48;2;241;245;249m",
		activeBG:      "\x1b[48;2;220;230;251m",
		addBG:         "\x1b[48;2;218;251;225m",
		delBG:         "\x1b[48;2;255;235;233m",
		addWordBG:     "\x1b[48;5;157m",
		delWordBG:     "\x1b[48;5;217m",
		searchBG:      "\x1b[48;2;255;235;153m",
		borderMuted:   lipgloss.Color("#cbd5e1"),
		borderFocused: lipgloss.Color("#4f46e5"),
		headerBG:      lipgloss.Color("#e2e8f0"),
		footerBG:      lipgloss.Color("#f1f5f9"),
		tabActiveBG:   lipgloss.Color("#4f46e5"),
		tabActiveFG:   lipgloss.Color("#ffffff"),
		tabIdleFG:     lipgloss.Color("#475569"),
		keycapBG:      lipgloss.Color("#cbd5e1"),
		keycapFG:      lipgloss.Color("#1e293b"),
		textPrimary:   lipgloss.Color("#0f172a"),
		textMuted:     lipgloss.Color("#57677b"),
		accentColor:   lipgloss.Color("#4f46e5"),
		cyanColor:     lipgloss.Color("#0b6d87"),
		addColor:      lipgloss.Color("#117535"),
		delColor:      lipgloss.Color("#b91c1c"),
		warnColor:     lipgloss.Color("#b45309"),
		scrollTrack:   lipgloss.Color("#cbd5e1"),
		scrollThumb:   lipgloss.Color("#4f46e5"),
	}
}

// paperPalette is dark ink on cream paper: color is a fill behind ink, hardly
// ever text, and amber is only for what is live.
func paperPalette() palette {
	return palette{
		name:          "paper",
		label:         "Paper",
		chromaStyle:   "gruvbox-light",
		dark:          false,
		mainBG:        "\x1b[48;2;236;227;189m",
		sidebarBG:     "\x1b[48;2;227;217;174m",
		cardBG:        "\x1b[48;2;246;239;213m",
		headerBGS:     "\x1b[48;2;211;199;147m",
		footerBGS:     "\x1b[48;2;211;199;147m",
		activeBG:      "\x1b[48;2;217;205;155m",
		addBG:         "\x1b[48;2;211;223;169m",
		delBG:         "\x1b[48;2;240;201;168m",
		searchBG:      "\x1b[48;2;234;183;85m",
		addWordBG:     "\x1b[48;5;150m",
		delWordBG:     "\x1b[48;5;216m",
		borderMuted:   lipgloss.Color("#a79a68"),
		borderFocused: lipgloss.Color("#131d1f"),
		headerBG:      lipgloss.Color("#d3c793"),
		footerBG:      lipgloss.Color("#d3c793"),
		tabActiveBG:   lipgloss.Color("#131d1f"),
		tabActiveFG:   lipgloss.Color("#f6efd5"),
		tabIdleFG:     lipgloss.Color("#4d4a30"),
		keycapBG:      lipgloss.Color("#131d1f"),
		keycapFG:      lipgloss.Color("#f6efd5"),
		textPrimary:   lipgloss.Color("#131d1f"),
		textMuted:     lipgloss.Color("#55513a"),
		accentColor:   lipgloss.Color("#131d1f"),
		cyanColor:     lipgloss.Color("#2c3f93"),
		addColor:      lipgloss.Color("#2f5a16"),
		delColor:      lipgloss.Color("#992417"),
		warnColor:     lipgloss.Color("#7a3f00"),
		scrollTrack:   lipgloss.Color("#b9ac79"),
		scrollThumb:   lipgloss.Color("#131d1f"),
		strip:         lipgloss.Color("#131d1f"),
		stripInk:      lipgloss.Color("#f6efd5"),
		stripIdle:     lipgloss.Color("#bfb27f"),
		stripIdleInk:  lipgloss.Color("#2b2f22"),
		live:          lipgloss.Color("#e3a53c"),
		areaTiles:     paperTiles,
	}
}

// paperNightPalette is the same style with cream ink on a dark desk.
func paperNightPalette() palette {
	return palette{
		name:          "paper-night",
		label:         "Paper Night",
		chromaStyle:   "gruvbox",
		dark:          true,
		mainBG:        "\x1b[48;2;16;24;26m",
		sidebarBG:     "\x1b[48;2;12;19;21m",
		cardBG:        "\x1b[48;2;24;35;38m",
		headerBGS:     "\x1b[48;2;27;39;42m",
		footerBGS:     "\x1b[48;2;12;19;21m",
		activeBG:      "\x1b[48;2;38;53;58m",
		addBG:         "\x1b[48;2;34;56;31m",
		delBG:         "\x1b[48;2;74;33;29m",
		searchBG:      "\x1b[48;2;125;90;23m",
		addWordBG:     "\x1b[48;5;22m",
		delWordBG:     "\x1b[48;5;88m",
		borderMuted:   lipgloss.Color("#3c4d4f"),
		borderFocused: lipgloss.Color("#dbd0a2"),
		headerBG:      lipgloss.Color("#1b272a"),
		footerBG:      lipgloss.Color("#0c1315"),
		tabActiveBG:   lipgloss.Color("#dbd0a2"),
		tabActiveFG:   lipgloss.Color("#131d1f"),
		tabIdleFG:     lipgloss.Color("#b4ad86"),
		keycapBG:      lipgloss.Color("#2b3a3e"),
		keycapFG:      lipgloss.Color("#efe5bf"),
		textPrimary:   lipgloss.Color("#efe5bf"),
		textMuted:     lipgloss.Color("#b0a984"),
		accentColor:   lipgloss.Color("#efe5bf"),
		cyanColor:     lipgloss.Color("#6fdde0"),
		addColor:      lipgloss.Color("#b2cf74"),
		delColor:      lipgloss.Color("#ff8a7a"),
		warnColor:     lipgloss.Color("#f4c752"),
		scrollTrack:   lipgloss.Color("#26353a"),
		scrollThumb:   lipgloss.Color("#dbd0a2"),
		strip:         lipgloss.Color("#dbd0a2"),
		stripInk:      lipgloss.Color("#131d1f"),
		stripIdle:     lipgloss.Color("#26353a"),
		stripIdleInk:  lipgloss.Color("#b4ad86"),
		live:          lipgloss.Color("#e3a53c"),
		areaTiles:     paperTiles,
	}
}

// sgrColor reads the color of a 24-bit or 256-color SGR background sequence such as
// mainBG, or nil if it is not one.
func sgrColor(sgr string) color.Color {
	var r, g, b, n uint8
	if _, err := fmt.Sscanf(sgr, "\x1b[48;5;%dm", &n); err == nil {
		return lipgloss.Color(fmt.Sprint(n))
	}
	if _, err := fmt.Sscanf(sgr, "\x1b[48;2;%d;%d;%dm", &r, &g, &b); err != nil {
		return nil
	}
	return color.RGBA{r, g, b, 255}
}

func applyPalette(p palette) {
	if fewColors && p.strip != nil {
		if p.dark {
			p = textualDarkPalette()
		} else {
			p = githubLightPalette()
		}
	}
	currentPalette = p
	mainBGColor = sgrColor(p.mainBG)
	dim = lipgloss.NewStyle().Foreground(p.textMuted)
	accent = lipgloss.NewStyle().Foreground(p.accentColor).Bold(true)
	addSty = lipgloss.NewStyle().Foreground(p.addColor)
	delSty = lipgloss.NewStyle().Foreground(p.delColor)
	warn = lipgloss.NewStyle().Foreground(p.warnColor)
	overSty = lipgloss.NewStyle().Foreground(p.delColor).Bold(true)
	goalTag = lipgloss.NewStyle().Background(p.accentColor).Foreground(p.tabActiveFG).Bold(true)

	cachedChromaStyle = styles.Get(p.chromaStyle)
	if cachedChromaStyle == nil {
		cachedChromaStyle = styles.Get("monokai")
	}
	if p.strip != nil { // gruvbox's own colors are too faint on these backgrounds
		cachedChromaStyle = readableOn(cachedChromaStyle, p)
	}
	borderMutedSty = lipgloss.NewStyle().Foreground(p.borderMuted)
	borderFocusedSty = lipgloss.NewStyle().Foreground(p.borderFocused)
	titleMutedSty = lipgloss.NewStyle().Foreground(p.textMuted).Bold(true)
	titleFocusedSty = lipgloss.NewStyle().Foreground(p.accentColor).Bold(true)
	textMutedSty = lipgloss.NewStyle().Foreground(p.textMuted)
	cyanSty = lipgloss.NewStyle().Foreground(p.cyanColor)
	cyanBoldSty = lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true)
	keycapKeySty = lipgloss.NewStyle().Background(p.keycapBG).Foreground(p.keycapFG).Bold(true)
	keycapLabelSty = lipgloss.NewStyle().Background(p.footerBG).Foreground(p.textMuted)
	hotKeySty = lipgloss.NewStyle().Background(p.accentColor).Foreground(p.tabActiveFG).Bold(true)
	hotLabelSty = lipgloss.NewStyle().Background(p.footerBG).Foreground(p.textPrimary).Bold(true)
	progressFillSty = lipgloss.NewStyle().Foreground(p.cyanColor)
	progressEmptySty = lipgloss.NewStyle().Foreground(p.borderMuted)
	tabActiveSty = lipgloss.NewStyle().Background(p.tabActiveBG).Foreground(p.tabActiveFG).Bold(true)
	tabIdleSty = lipgloss.NewStyle().Background(p.headerBG).Foreground(p.tabIdleFG)
	selectionSty = lipgloss.NewStyle().Background(p.tabActiveBG).Foreground(p.tabActiveFG)
	scrollTrackStr = lipgloss.NewStyle().Foreground(p.scrollTrack).Render("│")
	scrollThumbStr = lipgloss.NewStyle().Foreground(p.scrollThumb).Render("┃")
	activePillStr = accent.Render("▎")
	if p.live != nil {
		goalTag = lipgloss.NewStyle().Background(p.live).Foreground(tileInk).Bold(true)
		hotKeySty = goalTag
	}
}

// setThemeByName activates a built-in UX + syntax theme by name.
func setThemeByName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, p := range builtinThemes {
		if p.name == name {
			applyPalette(p)
			return true
		}
	}
	return false
}

// initTheme loads the CLI flag theme, or the persisted theme preference, else default.
func initTheme(flag string) {
	if flag != "" && setThemeByName(flag) {
		return
	}
	if p, err := store.State("theme.json"); err == nil {
		var saved struct {
			Name string `json:"name"`
		}
		if store.ReadJSON(p, &saved) == nil && setThemeByName(saved.Name) {
			return
		}
	}
	applyPalette(textualDarkPalette())
}

func (m *Model) cycleColorTheme() (string, tea.Cmd) {
	idx := slices.IndexFunc(builtinThemes, func(p palette) bool { return p.name == currentPalette.name })
	next := builtinThemes[(idx+1)%len(builtinThemes)]
	if fewColors && next.strip != nil {
		next = builtinThemes[0] // the paper palettes are last
	}
	applyPalette(next)
	clear(m.hl) // re-highlight code using the new Chroma style
	name := next.name
	cmd := func() tea.Msg {
		if p, err := store.State("theme.json"); err == nil {
			_ = store.WriteJSON(p, map[string]string{"name": name})
		}
		return nil
	}
	return next.label, cmd
}

// readableOn moves the style's colors away from the backgrounds p puts behind
// code, until each reads at 4.5:1 on all of them.
func readableOn(st *chroma.Style, p palette) *chroma.Style {
	step := -0.04
	if p.dark {
		step = 0.04
	}
	var bgs []color.Color
	for _, sgr := range []string{p.mainBG, p.addBG, p.delBG, p.addWordBG, p.delWordBG, p.searchBG} {
		bgs = append(bgs, sgrColor(sgr))
	}
	readable := func(c chroma.Colour) bool {
		return !slices.ContainsFunc(bgs, func(bg color.Color) bool {
			return contrast(color.RGBA{c.Red(), c.Green(), c.Blue(), 255}, bg) < 4.5
		})
	}
	b := st.Builder()
	for _, t := range st.Types() {
		e := st.Get(t)
		e.Background = 0 // the diff has its own
		for i := 0; i < 60 && e.Colour.IsSet() && !readable(e.Colour); i++ {
			e.Colour = e.Colour.Brighten(step)
		}
		b.AddEntry(t, e)
	}
	if out, err := b.Build(); err == nil {
		return out
	}
	return st
}

// contrast is the WCAG contrast ratio of two colors, from 1 to 21.
func contrast(a, b color.Color) float64 {
	luminance := func(c color.Color) float64 {
		channel := func(n uint32) float64 {
			v := float64(n) / 65535
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		r, g, b, _ := c.RGBA()
		return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func applyTheme(isDark bool) {
	if isDark && !currentPalette.dark {
		applyPalette(textualDarkPalette())
	} else if !isDark && currentPalette.dark && currentPalette.name == "textual-dark" {
		applyPalette(githubLightPalette())
	}
}

// scrollInfo describes a scrollable viewport for rendering a vertical scrollbar.
type scrollInfo struct {
	top     int
	visible int
	total   int
}

// panel renders a Design System rounded panel of exact w×h cells with an
// embedded title, right-aligned metadata, layered surface background, and an
// automatic vertical scrollbar when total > visible.
func panel(title, rightTitle string, lines []string, w, h int, focused bool, surfaceBG string, sc scrollInfo, sel panelSelection) string {
	iw, ih := w-2, h-2
	if iw < 1 || ih < 1 {
		return ""
	}
	bSty, tSty := borderMutedSty, titleMutedSty
	if focused {
		bSty, tSty = borderFocusedSty, titleFocusedSty
	}

	var topLabel string
	if title != "" {
		topLabel = " " + tSty.Render(title) + " "
	}
	var rightLabel string
	if rightTitle != "" {
		rightLabel = " " + textMutedSty.Render(rightTitle) + " "
	}
	tlW := ansi.StringWidth(topLabel)
	rlW := ansi.StringWidth(rightLabel)
	if tlW+rlW+2 > iw {
		rightLabel, rlW = "", 0
	}
	if tlW+2 > iw {
		topLabel = " " + tSty.Render(ansi.Truncate(title, max(1, iw-3), "…")) + " "
		tlW = ansi.StringWidth(topLabel)
	}
	leftDash := 1
	if tlW == 0 {
		leftDash = 0
	}
	midDash := max(0, iw-leftDash-tlW-rlW)
	topBorder := bSty.Render("╭"+strings.Repeat("─", leftDash)) + topLabel + bSty.Render(strings.Repeat("─", midDash)) + rightLabel + bSty.Render("╮")
	if got := ansi.StringWidth(topBorder); got < w {
		topBorder = bSty.Render("╭"+strings.Repeat("─", leftDash)) + topLabel + bSty.Render(strings.Repeat("─", midDash+(w-got))) + rightLabel + bSty.Render("╮")
	}

	bl, br := "╰", "╯"
	if currentPalette.strip != nil {
		bl, br = "└", "┘"
		topBorder = titleStrip(title, rightTitle, w, focused)
	}

	contentW, hasScroll := panelContentW(iw, sc)
	thumbStart, thumbLen := 0, 0
	if hasScroll {
		thumbLen = max(1, (ih*sc.visible)/sc.total)
		maxTop := max(1, sc.total-sc.visible)
		thumbStart = clamp((sc.top*(ih-thumbLen))/maxTop, 0, max(0, ih-thumbLen))
	}
	trackChar := scrollTrackStr
	thumbChar := scrollThumbStr

	rows := make([]string, 0, h)
	rows = append(rows, topBorder)
	side := bSty.Render("│")
	for i := range ih {
		var content string
		if i < len(lines) {
			l := lines[i]
			if len(l) <= contentW && !strings.ContainsRune(l, '\x1b') && isASCII(l) {
				content = l
			} else {
				content = ansi.Truncate(l, contentW, "…")
			}
		}
		if surfaceBG != "" {
			content = fillSurface(content, surfaceBG, contentW)
		} else if pad := contentW - ansi.StringWidth(content); pad > 0 {
			content += strings.Repeat(" ", pad)
		}
		if sel.active && i >= sel.r0 && i <= sel.r1 {
			c0, c1 := sel.cols(i, contentW)
			content = highlightSpan(content, c0, c1, contentW)
		}
		scrollCol := ""
		if hasScroll {
			if i >= thumbStart && i < thumbStart+thumbLen {
				scrollCol = thumbChar
			} else {
				scrollCol = trackChar
			}
			if surfaceBG != "" {
				scrollCol = surfaceBG + scrollCol + noWords
			}
		}
		rows = append(rows, side+content+scrollCol+side)
	}
	rows = append(rows, bSty.Render(bl+strings.Repeat("─", iw)+br))
	return strings.Join(rows, "\n")
}

// titleStrip is a panel's top row as a filled bar, w cells wide.
func titleStrip(title, right string, w int, focused bool) string {
	p := currentPalette
	sty := lipgloss.NewStyle().Background(p.stripIdle).Foreground(p.stripIdleInk)
	if focused {
		sty = lipgloss.NewStyle().Background(p.strip).Foreground(p.stripInk)
	}
	title = ansi.Truncate(ansi.Strip(title), max(1, w-2), "…")
	right = ansi.Strip(right)
	gap := w - 2 - ansi.StringWidth(title) - ansi.StringWidth(right)
	if gap < 2 {
		gap, right = gap+ansi.StringWidth(right), ""
	}
	return sty.Bold(true).Render(" "+title) + sty.Render(strings.Repeat(" ", max(0, gap))+right+" ")
}

// areaNumber is Code Area ti's number: on its tile, or "1." in the accent.
func areaNumber(ti int) string {
	if len(currentPalette.areaTiles) > 0 {
		return areaTile(ti, fmt.Sprintf(" %d ", ti+1))
	}
	return accent.Render(fmt.Sprintf("%d.", ti+1))
}

// areaTag is Code Area ti's tile and a space, or nothing in a palette without tiles.
func areaTag(ti int) string {
	if len(currentPalette.areaTiles) == 0 {
		return ""
	}
	return areaNumber(ti) + " "
}

func areaTile(ti int, s string) string {
	t := currentPalette.areaTiles
	return lipgloss.NewStyle().Background(t[ti%len(t)]).Foreground(tileInk).Bold(true).Render(s)
}

// panelInnerW returns the usable content width inside a panel of total width w,
// accounting for borders and an optional scrollbar column.
func panelInnerW(w int) int {
	return max(12, w-3)
}

// purposeHeroLines renders the elevated PR Purpose Hero Card with comfortable
// margins and breathing room (spacious card in Map view, padded banner in Diff).
func purposeHeroLines(goal, badge, loading, url string, w int, expanded bool) []string {
	p := currentPalette
	rail := lipgloss.NewStyle().Foreground(p.accentColor).Bold(true).Render("┃")
	tag := goalTag.Render(" GOAL ")
	const marginL, marginR = 2, 2
	leftPad := strings.Repeat(" ", marginL)
	if !expanded {
		// Compact 1-to-2 line padded banner for Diff view, with optional right-aligned loading spinner.
		prefix := leftPad + rail + " " + tag + " "
		var rightStr string
		if loading != "" {
			rightStr = "  " + lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render(loading)
		}
		prefixW := ansi.StringWidth(prefix)
		rightW := ansi.StringWidth(rightStr)
		textW := max(12, w-prefixW-rightW-marginR)
		wrapped := strings.Split(lipgloss.Wrap(rich(goal, bold), textW, ""), "\n")
		if len(wrapped) > 2 {
			wrapped = wrapped[:2]
			wrapped[1] = ansi.Truncate(wrapped[1], max(1, textW-1), "") + "…"
		}
		out := make([]string, len(wrapped))
		for i, l := range wrapped {
			var line string
			if i == 0 {
				gap := max(0, w-prefixW-ansi.StringWidth(l)-rightW-marginR)
				line = prefix + l + strings.Repeat(" ", gap) + rightStr
			} else {
				line = leftPad + rail + strings.Repeat(" ", max(1, prefixW-marginL-1)) + l
			}
			out[i] = fillSurface(ansi.Truncate(line, w, "…"), p.cardBG, w)
		}
		return out
	}

	// Spacious Hero Card for Map view: breathing margin above/below, indented rail,
	// header strip, and comfortably wrapped bold purpose lines (capped for easy reading).
	var hdrRight string
	if loading != "" {
		hdrRight = lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render(loading)
	} else if badge != "" {
		hdrRight = dim.Render(badge)
	}
	hdrLeft := leftPad + rail + "  " + tag
	if url != "" {
		hdrLeft += "  " + dim.Hyperlink(url).Render(url)
	}
	gap := max(2, w-ansi.StringWidth(hdrLeft)-ansi.StringWidth(hdrRight)-marginR)
	headerRow := fillSurface(ansi.Truncate(hdrLeft+strings.Repeat(" ", gap)+hdrRight, w, "…"), p.cardBG, w)

	// Cap line width at 96 cells on wide screens so the eye scans comfortably.
	textW := min(96, max(16, w-marginL-marginR-6))
	wrapped := strings.Split(lipgloss.Wrap(rich(goal, bold), textW, ""), "\n")
	if len(wrapped) > 4 {
		wrapped = wrapped[:4]
		wrapped[3] = ansi.Truncate(wrapped[3], max(1, textW-1), "") + "…"
	}
	blank := strings.Repeat(" ", w)
	out := make([]string, 0, 3+len(wrapped))
	out = append(out, blank, headerRow)
	for _, l := range wrapped {
		out = append(out, fillSurface(ansi.Truncate(leftPad+rail+"   "+l, w, "…"), p.cardBG, w))
	}
	out = append(out, blank)
	return out
}

// fillSurface paints surfaceBG behind unstyled gaps and trailing padding of s
// up to width cells, without overwriting existing 24-bit background tints.
func fillSurface(s, bg string, width int) string {
	if !strings.ContainsRune(s, '\x1b') && isASCII(s) {
		pad := max(0, width-len(s))
		if bg == "" {
			if pad == 0 {
				return s
			}
			return s + strings.Repeat(" ", pad)
		}
		var b strings.Builder
		b.Grow(len(bg) + len(s) + pad + len(noWords))
		b.WriteString(bg)
		b.WriteString(s)
		if pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString(noWords)
		return b.String()
	}
	if bg == "" {
		pad := max(0, width-ansi.StringWidth(s))
		return s + strings.Repeat(" ", pad)
	}
	if strings.Contains(s, "\x1b[48;2;") {
		if pad := width - ansi.StringWidth(s); pad > 0 {
			return s + bg + strings.Repeat(" ", pad) + noWords
		}
		return s
	}
	return applyBackground(s, bg, width)
}

func joinHorizontal(left, right string) string {
	ls := strings.Split(left, "\n")
	rs := strings.Split(right, "\n")
	n := max(len(ls), len(rs))
	var b strings.Builder
	b.Grow(len(left) + len(right) + n)
	for i := range n {
		if i > 0 {
			b.WriteByte('\n')
		}
		if i < len(ls) {
			b.WriteString(ls[i])
		}
		if i < len(rs) {
			b.WriteString(rs[i])
		}
	}
	return b.String()
}

func joinVertical(parts ...string) string {
	size := len(parts)
	for _, p := range parts {
		size += len(p)
	}
	var b strings.Builder
	b.Grow(size)
	for i, p := range parts {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(p)
	}
	return b.String()
}

// keycap renders a Design System docked footer key binding pill.
func keycap(k, label string) string {
	return keycapKeySty.Render(" "+k+" ") + keycapLabelSty.Render(" "+label+" ")
}

// hotcap is a keycap for one of the view's main actions, in the accent.
func hotcap(k, label string) string {
	return hotKeySty.Render(" "+k+" ") + hotLabelSty.Render(" "+label+" ")
}

// progressBar renders a compact visual progress bar (e.g. "████░░").
func progressBar(done, total, barW int) string {
	if total <= 0 {
		return ""
	}
	filled := clamp((done*barW)/total, 0, barW)
	return progressFillSty.Render(strings.Repeat("█", filled)) + progressEmptySty.Render(strings.Repeat("░", barW-filled))
}

// barLine pads a full-width docked header or footer line to exact w cells with
// a uniform background across gaps and trailing space.
func barLine(content string, w int, bg color.Color) string {
	s := ansi.Truncate(content, w, "…")
	p := currentPalette
	var bgSeq string
	switch bg {
	case p.headerBG:
		bgSeq = p.headerBGS
	case p.footerBG:
		bgSeq = p.footerBGS
	}
	if bgSeq != "" {
		return applyBackground(s, bgSeq, w)
	}
	if pad := w - ansi.StringWidth(s); pad > 0 {
		s += lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", pad))
	}
	return s
}

// activeRow paints a full-width selection bar in the Design System active surface.
func activeRow(label string, w int) string {
	return tintLine(activePillStr+" "+label, currentPalette.activeBG, w)
}

package tui

import (
	"fmt"
	"image/color"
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
}

// builtinThemes is the ordered registry of UX + syntax color themes.
var builtinThemes = []palette{
	textualDarkPalette(),
	tokyoNightPalette(),
	catppuccinPalette(),
	gruvboxPalette(),
	githubLightPalette(),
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

// sgrColor reads the color of a 24-bit SGR background sequence such as
// mainBG, or nil if it is not one.
func sgrColor(sgr string) color.Color {
	var r, g, b uint8
	if _, err := fmt.Sscanf(sgr, "\x1b[48;2;%d;%d;%dm", &r, &g, &b); err != nil {
		return nil
	}
	return color.RGBA{r, g, b, 255}
}

func applyPalette(p palette) {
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
	idx := 0
	for i, p := range builtinThemes {
		if p.name == currentPalette.name {
			idx = (i + 1) % len(builtinThemes)
			break
		}
	}
	next := builtinThemes[idx]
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
	rows = append(rows, bSty.Render("╰"+strings.Repeat("─", iw)+"╯"))
	return strings.Join(rows, "\n")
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

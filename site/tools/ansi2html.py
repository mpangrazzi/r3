#!/usr/bin/env python3
"""Turn a `tmux capture-pane -e -p` capture into HTML spans for a <pre>.

    python3 site/tools/ansi2html.py CAPTURE.ansi                  # print the spans
    python3 site/tools/ansi2html.py CAPTURE.ansi --into site/index.html --name hero-wide-done
    python3 site/tools/ansi2html.py CAPTURE.ansi --lines 3:7      # only those rows
    python3 site/tools/ansi2html.py DAY.ansi --night NIGHT.ansi    # both, with light-dark()
    python3 site/tools/ansi2html.py --test                         # self-check

--into replaces whatever sits between <!-- frame:NAME --> and <!-- /frame:NAME -->.
Cells with no colour get --fg/--bg (r3's textual-dark text and main background).
Every glyph outside ASCII and box drawing is boxed to one cell (<i>), so a font
fallback cannot shift the right border; vertical bars (<b class="v">) are
stretched to the line height so borders join up.
"""
import argparse
import html
import re
import sys

BASIC = ["#000000", "#cd0000", "#00cd00", "#cdcd00", "#0000ee", "#cd00cd", "#00cdcd", "#e5e5e5",
         "#7f7f7f", "#ff0000", "#00ff00", "#ffff00", "#5c5cff", "#ff00ff", "#00ffff", "#ffffff"]


def xterm256(n):
    if n < 16:
        return BASIC[n]
    if n < 232:
        n -= 16
        lv = [0, 95, 135, 175, 215, 255]
        return "#%02x%02x%02x" % (lv[n // 36], lv[n // 6 % 6], lv[n % 6])
    g = 8 + 10 * (n - 232)
    return "#%02x%02x%02x" % (g, g, g)


def mix(a, b, t):
    """a blended toward b by t (0..1), both #rrggbb."""
    pa = [int(a[i:i + 2], 16) for i in (1, 3, 5)]
    pb = [int(b[i:i + 2], 16) for i in (1, 3, 5)]
    return "#%02x%02x%02x" % tuple(round(x + (y - x) * t) for x, y in zip(pa, pb))


def color(params, i):
    """Parse 38/48 extended colour at params[i]; return (colour, next index)."""
    if i + 1 < len(params) and params[i + 1] == 5 and i + 2 < len(params):
        return xterm256(params[i + 2]), i + 3
    if i + 1 < len(params) and params[i + 1] == 2 and i + 4 < len(params):
        return "#%02x%02x%02x" % tuple(params[i + 2:i + 5]), i + 5
    return None, len(params)


def sgr(st, raw):
    params = [int(p) if p.isdigit() else 0 for p in re.split("[;:]", raw)] if raw else [0]
    i = 0
    while i < len(params):
        p = params[i]
        if p == 0:
            st.clear()
        elif p in (1, 2, 3, 4, 7, 9):
            st[p] = True
        elif p == 22:
            st.pop(1, None), st.pop(2, None)
        elif p in (23, 24, 27, 29):
            st.pop(p - 20, None)
        elif 30 <= p <= 37 or 90 <= p <= 97:
            st["fg"] = BASIC[p - 30 if p < 90 else p - 82]
        elif 40 <= p <= 47 or 100 <= p <= 107:
            st["bg"] = BASIC[p - 40 if p < 100 else p - 92]
        elif p == 39:
            st.pop("fg", None)
        elif p == 49:
            st.pop("bg", None)
        elif p in (38, 48, 58):
            c, i = color(params, i)
            if c and p != 58:
                st["fg" if p == 38 else "bg"] = c
            continue
        i += 1


def css(looks):
    """looks is [(state, default fg, default bg)], the second one for the dark scheme."""
    cols = []
    for st, fg, bg in looks:
        f, b = st.get("fg", fg), st.get("bg", bg)
        if st.get(7):
            f, b = b, f
        if st.get(2):
            f = mix(f, b, 0.45)
        cols.append(((f, fg), (b, bg)))
    out = []
    for i, prop in enumerate(("color", "background")):
        vals = [c[i][0] for c in cols]
        if any(c[i][0] != c[i][1] for c in cols):
            out.append(prop + ":" + (vals[0] if len(set(vals)) == 1 else "light-dark(" + ",".join(vals) + ")"))
    st = looks[0][0]
    if st.get(1):
        out.append("font-weight:700")
    if st.get(3):
        out.append("font-style:italic")
    deco = " ".join(n for k, n in ((4, "underline"), (9, "line-through")) if st.get(k))
    if deco:
        out.append("text-decoration:" + deco)
    return ";".join(out)


TOKEN = re.compile(r"\x1b\[([0-9;:?]*)([A-Za-z])|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b.|([^\x1b]+)", re.S)


VBARS = set("│┃║▏▎▍▌▐")  # stretched to the full line height, so borders join up


def cell(ch):
    if ch in VBARS:
        return '<b class="v">' + ch + "</b>"
    if ch == " " or "\x21" <= ch <= "\x7e" or "\u2500" <= ch <= "\u257f":
        return html.escape(ch, quote=False)
    return "<i>" + html.escape(ch, quote=False) + "</i>"


def cells(text, lines=None):
    """Every character with its SGR state. lines is (first, last), 1-based: only those
    rows come out, in the colours the rows above set."""
    first, last = lines or (1, 10**9)
    st, out, col, row = {}, [], 0, 1
    for m in TOKEN.finditer(text.rstrip("\n")):
        if m.group(2) == "m":
            sgr(st, m.group(1))
        for ch in m.group(3) or "":
            if ch == "\n":
                if first <= row < last:
                    out.append((ch, dict(st)))
                col, row = 0, row + 1
            elif not first <= row <= last:
                continue
            elif ch == "\t":  # the terminal moved to the next tab stop
                n = 8 - col % 8
                out += [(" ", dict(st))] * n
                col += n
            elif ch >= " ":
                out.append((ch, dict(st)))
                col += 1
    return out


def convert(text, fg="#e6ebf5", bg="#111520", lines=None, night=None, night_fg=None, night_bg=None):
    """night is a second capture of the same screen: its colours are for the dark scheme."""
    day = cells(text, lines)
    dark = cells(night, lines) if night else None
    if dark and [c for c, _ in day] != [c for c, _ in dark]:
        sys.exit("the two captures do not show the same text")
    runs = []  # [style, html]
    for i, (ch, st) in enumerate(day):
        style = css([(st, fg, bg)] + ([(dark[i][1], night_fg, night_bg)] if dark else []))
        s = ch if ch == "\n" else cell(ch)
        if runs and (ch == "\n" or runs[-1][0] == style):
            runs[-1][1] += s
        else:
            runs.append([style, s])
    return "".join(f'<span style="{s}">{h}</span>' if s else h for s, h in runs)


def replace_frame(path, name, spans):
    doc = open(path, encoding="utf-8").read()
    start, end = f"<!-- frame:{name} -->", f"<!-- /frame:{name} -->"
    if start not in doc or end not in doc:
        sys.exit(f"{path}: no {start} ... {end} markers")
    head, rest = doc.split(start, 1)
    _, tail = rest.split(end, 1)
    open(path, "w", encoding="utf-8").write(head + start + spans + end + tail)


def test():
    assert convert("\x1b[1;38;2;255;0;0mhi\x1b[0m x") == '<span style="color:#ff0000;font-weight:700">hi</span> x'
    assert convert("a\tb") == "a       b"
    assert convert("a\n\x1b[1mb\nc\nd", lines=(2, 3)) == '<span style="font-weight:700">b\nc</span>'
    assert convert("\x1b[48;5;22m<\x1b[49m") == '<span style="background:#005f00">&lt;</span>'
    assert convert("⚑ ─│") == '<i>⚑</i> ─<b class="v">│</b>'
    assert convert("\x1b]8;;https://x\x1b\\#1\x1b]8;;\x1b\\") == "#1"
    assert convert("\x1b[7mr\x1b[27m", fg="#ffffff", bg="#000000") == '<span style="color:#000000;background:#ffffff">r</span>'
    assert convert("\x1b[31ma", "#1", "#2", None, "\x1b[32ma", "#3", "#4") == '<span style="color:light-dark(#cd0000,#00cd00)">a</span>'
    print("ok")


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("capture", nargs="?")
    ap.add_argument("--into")
    ap.add_argument("--name")
    ap.add_argument("--lines", help="FIRST:LAST, 1-based")
    ap.add_argument("--fg", default="#e6ebf5")
    ap.add_argument("--bg", default="#111520")
    ap.add_argument("--night", help="the same screen captured in paper-night")
    ap.add_argument("--night-fg", default="#efe5bf")
    ap.add_argument("--night-bg", default="#10181a")
    ap.add_argument("--test", action="store_true")
    a = ap.parse_args()
    if a.test:
        test()
        sys.exit()
    spans = convert(open(a.capture, encoding="utf-8").read(), a.fg, a.bg,
                    tuple(map(int, a.lines.split(":"))) if a.lines else None,
                    open(a.night, encoding="utf-8").read() if a.night else None, a.night_fg, a.night_bg)
    if a.into:
        replace_frame(a.into, a.name, spans)
    else:
        sys.stdout.write(spans + "\n")

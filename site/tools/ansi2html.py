#!/usr/bin/env python3
"""Turn a `tmux capture-pane -e -p` capture into HTML spans for a <pre>.

    python3 site/tools/ansi2html.py CAPTURE.ansi                  # print the spans
    python3 site/tools/ansi2html.py CAPTURE.ansi --into site/index.html --name hero-wide-done
    python3 site/tools/ansi2html.py CAPTURE.ansi --lines 3:7      # only those rows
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


def css(st, fg, bg):
    f, b = st.get("fg", fg), st.get("bg", bg)
    if st.get(7):
        f, b = b, f
    if st.get(2):
        f = mix(f, b, 0.45)
    out = []
    if f != fg:
        out.append("color:" + f)
    if b != bg:
        out.append("background:" + b)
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


def convert(text, fg="#e6ebf5", bg="#111520", lines=None):
    """lines is (first, last), 1-based: only those rows come out, in the colours the rows above set."""
    first, last = lines or (1, 10**9)
    st, runs, col, row = {}, [], 0, 1  # runs: [style, html]
    for m in TOKEN.finditer(text.rstrip("\n")):
        if m.group(2) == "m":
            sgr(st, m.group(1))
        if m.group(3) is None:
            continue
        style = css(st, fg, bg)
        buf = []
        for ch in m.group(3):
            if ch == "\n":
                if first <= row < last:
                    buf.append("\n")
                col, row = 0, row + 1
            elif not first <= row <= last:
                continue
            elif ch == "\t":  # the terminal moved to the next tab stop
                n = 8 - col % 8
                buf.append(" " * n)
                col += n
            elif ch >= " ":
                buf.append(cell(ch))
                col += 1
        s = "".join(buf)
        if not s:
            continue
        if runs and runs[-1][0] == style:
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
    print("ok")


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("capture", nargs="?")
    ap.add_argument("--into")
    ap.add_argument("--name")
    ap.add_argument("--lines", help="FIRST:LAST, 1-based")
    ap.add_argument("--fg", default="#e6ebf5")
    ap.add_argument("--bg", default="#111520")
    ap.add_argument("--test", action="store_true")
    a = ap.parse_args()
    if a.test:
        test()
        sys.exit()
    spans = convert(open(a.capture, encoding="utf-8").read(), a.fg, a.bg,
                    tuple(map(int, a.lines.split(":"))) if a.lines else None)
    if a.into:
        replace_frame(a.into, a.name, spans)
    else:
        sys.stdout.write(spans + "\n")

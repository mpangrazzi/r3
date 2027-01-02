#!/usr/bin/env python3
"""Draw the map on the first screen from the A-Z file list in index.html: python3 site/tools/map.py

One sheet per file, as thick as its changed lines. The sheets are drawn twice: in one stack, in
file order (the commit), and in one stack per Code Area. Same sheets, so the split can be seen.
"""
import re
from pathlib import Path

page = Path(__file__).parent.parent / "index.html"
html = page.read_text()
files = [
    (int(n), int(a) + int(d))
    for n, a, d in re.findall(r'<li data-area="(\d)"><span class="path">.*?>\+(\d+)</b>.*?>−(\d+)</b>', html)
]
assert f"<span>{len(files)} files · 47 Changes</span>" in html, "the file list and the map's heading disagree"

SIDE, GAP = 116, 30
STEP = SIDE + GAP
COMMIT = (-70, 416)  # where the commit's stack stands; the Code Areas start at 0, 0


def at(x, y, z=0):
    return round((x - y) * 0.866), round((x + y) * 0.5 - z)


def thick(lines):
    return round(4 + lines * 0.36)


def sheet(x, y, z, h):
    """A box standing at x, y with its bottom at height z: left side, right side, top."""
    w, d = at(SIDE, SIDE)[1], at(SIDE, 0)[0]
    w //= 2
    cx, cy = at(x + SIDE, y + SIDE, z)  # the corner nearest to the reader
    return (
        f'<path d="M{cx} {cy}l-{d}-{w}v-{h}l{d} {w}z"/>'
        f'<path class="shade" d="M{cx} {cy}l{d}-{w}v-{h}l-{d} {w}z"/>'
        f'<path d="M{cx} {cy - h}l-{d}-{w} {d}-{w} {d} {w}z"/>'
    )


def floor(x, y, w, d, m=18):
    pts = [at(x - m, y - m), at(x + w + m, y - m), at(x + w + m, y + d + m), at(x - m, y + d + m)]
    return '<polygon class="floor" points="%s"/>' % " ".join(f"{a},{b}" for a, b in pts)


commit, z, base = [], 0, {}
for i, (n, lines) in reversed(list(enumerate(files))):  # the first file ends up on top
    base[i] = z
    commit.append(f'<g class="room" data-n="{n}" fill="var(--area-{n})">{sheet(*COMMIT, z, thick(lines))}</g>')
    z += thick(lines)

areas = []
for n in range(1, 7):
    x, y, z, out = (n - 1) % 3 * STEP, (n - 1) // 3 * STEP, 0, ""
    for i, (area, lines) in reversed(list(enumerate(files))):
        if area == n:
            (fx, fy), (tx, ty) = at(*COMMIT, base[i]), at(x, y, z)  # it comes from its place in the commit
            out += f'<g class="sheet" style="--x:{fx - tx}px;--y:{fy - ty}px;--i:{i}">{sheet(x, y, z, thick(lines))}</g>'
            z += thick(lines)
    a, b = at(x + SIDE / 2, y + SIDE / 2, z)
    out += f'<text transform="matrix(0.866 .5 -0.866 .5 {a} {b})" dy=".35em" font-size="54">{n}</text>'
    areas.append(f'<g class="room" data-n="{n}" fill="var(--area-{n})">{out}</g>')

drawing = "\n".join(
    "          " + line
    for line in [floor(*COMMIT, SIDE, SIDE), *commit, floor(0, 0, 3 * STEP - GAP, 2 * STEP - GAP), *areas]
).replace('class="room" data-n="1"', 'class="room on" data-n="1"')
svg = f'<svg class="map" viewBox="-558 -118 950 484" aria-hidden="true">\n{drawing}\n        </svg>'
html, count = re.subn(r'<svg class="map".*?</svg>', lambda _: svg, html, flags=re.S)
assert count == 1
page.write_text(html)

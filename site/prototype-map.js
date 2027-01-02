// PROTOTYPE, throwaway: three ways to show that the blocks are ONE commit split into Code Areas.
// ?variant=A (cut) | B (sheets) | C (ribbons); arrows switch. No variant: the live map.
(() => {
  const files = [...document.querySelectorAll('.file-list li')].map(li => {
    const [a, d] = li.querySelector('.num').textContent.match(/\d+/g).map(Number);
    return { n: +li.dataset.area, lines: a + d, name: li.querySelector('.path').textContent };
  });
  const P = (x, y, z = 0) => [(x - y) * .866, (x + y) * .5 - z].map(v => +v.toFixed(1)).join(',');
  const poly = (pts, c = '', x = '') => `<polygon class="${c}" points="${pts.join(' ')}" ${x}/>`;
  const box = (x, y, z, w, d, h) =>
    poly([P(x, y + d, z), P(x + w, y + d, z), P(x + w, y + d, z + h), P(x, y + d, z + h)]) +
    poly([P(x + w, y, z), P(x + w, y + d, z), P(x + w, y + d, z + h), P(x + w, y, z + h)], 'shade') +
    poly([P(x, y, z + h), P(x + w, y, z + h), P(x + w, y + d, z + h), P(x, y + d, z + h)]);
  const num = (x, y, z, n, s = 46) => { const [a, b] = P(x, y, z).split(','); return `<text transform="matrix(.866 .5 -.866 .5 ${a} ${b})" dy=".35em" font-size="${s}">${n}</text>`; };
  const room = (n, inner) => `<g class="room" data-n="${n}" fill="var(--area-${n})">${inner}</g>`;
  const label = (x, y, t, s = 24, a = 'start') => `<text x="${x}" y="${y}" font-size="${s}" style="fill:var(--fg);text-anchor:${a}">${t}</text>`;

  const V = {
    A() { // treemap of the same slab: cut lines on top, pieces below
      const R = [[1, 0, 0, 250, 180, 90], [2, 250, 0, 200, 180, 62], [3, 0, 180, 190, 140, 68], [4, 190, 180, 150, 140, 42], [5, 340, 180, 110, 76, 28], [6, 340, 256, 110, 64, 34]];
      let s = '', Z = 300, g = 9;
      s += poly([P(-20, -20), P(470, -20), P(470, 340), P(-20, 340)], 'floor');
      for (const [n, x, y, w, d, h] of R) s += room(n, box(x + g, y + g, 0, w - 2 * g, d - 2 * g, h) + num(x + w / 2, y + d / 2, h, n));
      for (const [x, y] of [[0, 320], [450, 320], [450, 0]]) { const [a, b] = P(x, y, Z).split(','), [c, d] = P(x, y, 0).split(','); s += `<line x1="${a}" y1="${b}" x2="${c}" y2="${d}" stroke="var(--dim)" stroke-dasharray="3 7"/>`; }
      s += `<g fill="var(--panel-2)" stroke="var(--fg)">${box(0, 0, Z, 450, 320, 22)}`;
      for (const [, x, y, w, d] of R) s += poly([P(x, y, Z + 22), P(x + w, y, Z + 22), P(x + w, y + d, Z + 22), P(x, y + d, Z + 22)], '', 'fill="none" stroke-dasharray="7 6"');
      return ['-300 -350 720 750', s + '</g>'];
    },
    B() { // same sheets, two orders: A to Z on the left, by Code Area on the right
      const S = 112, th = f => 3.5 + f.lines * .5, G = 30;
      let s = '', z = 0;
      const X = -250, Y = 250;
      for (const f of [...files].reverse()) { s += room(f.n, box(X, Y, z, S, S, th(f))); z += th(f); }
      const pos = [[0, 0], [1, 0], [2, 0], [0, 1], [1, 1], [2, 1]];
      let t = poly([P(-18, -18), P(3 * S + 2 * G + 18, -18), P(3 * S + 2 * G + 18, 2 * S + G + 18), P(-18, 2 * S + G + 18)], 'floor');
      pos.forEach(([i, j], k) => {
        let h = 0, b = ''; const x = i * (S + G), y = j * (S + G);
        for (const f of files.filter(f => f.n === k + 1).reverse()) { b += box(x, y, h, S, S, th(f)); h += th(f); }
        t += room(k + 1, b + num(x + S / 2, y + S / 2, h, k + 1));
      });
      return ['-545 -310 910 640', s + t];
    },
    C() { // files A to Z, ribbons, blocks
      let s = '', y = 0, H = 560; const k = .62, gap = 3.2, at = {}, tot = {};
      files.forEach(f => tot[f.n] = (tot[f.n] || 0) + f.lines * k + 4);
      let yy = 0; for (let n = 1; n <= 6; n++) { at[n] = yy; yy += tot[n] + 34; }
      for (const f of files) {
        const h = f.lines * k + 4, o = at[f.n] + 10; at[f.n] += h;
        s += room(f.n, `<rect x="0" y="${y}" width="120" height="${h}"/><path d="M120 ${y}C260 ${y} 260 ${o} 400 ${o}V${o + h}C260 ${o + h} 260 ${y + h} 120 ${y + h}Z" stroke="none" opacity=".45"/>`);
        y += h + gap;
      }
      yy = 10; for (let n = 1; n <= 6; n++) {
        const h = tot[n], d = 34; s += room(n, `<rect x="400" y="${yy}" width="170" height="${h}"/><path d="M400 ${yy}l${d} -${d * .55}h170l-${d} ${d * .55}z"/><path class="shade" d="M570 ${yy}l${d} -${d * .55}v${h}l-${d} ${d * .55}z"/><text x="485" y="${yy + h / 2}" dy=".35em" font-size="${Math.min(40, h + 6)}">${n}</text>`);
        yy += h + 34;
      }
      return ['-6 -20 620 620', s];
    },
  };
  const keys = [null, 'A', 'B', 'C'], names = { A: 'A: cut', B: 'B: sheets', C: 'C: ribbons' };
  const cur = new URLSearchParams(location.search).get('variant');
  const go = d => { const u = new URL(location), k = keys[(keys.indexOf(cur) + d + 4) % 4]; k ? u.searchParams.set('variant', k) : u.searchParams.delete('variant'); location = u; };
  if (V[cur]) {
    const svg = document.querySelector('.map'), [vb, inner] = V[cur]();
    svg.setAttribute('viewBox', vb); svg.style.maxHeight = '520px'; svg.innerHTML = inner;
    for (const el of svg.querySelectorAll('.room')) el.addEventListener('click', () => document.querySelector(`.legend [data-n="${el.dataset.n}"]`).click());
  }
  const bar = document.createElement('div');
  bar.style.cssText = 'position:fixed;bottom:14px;left:50%;translate:-50%;z-index:99;background:#e3a53c;color:#131d1f;padding:6px 12px;font:700 14px sans-serif;display:flex;gap:14px';
  bar.innerHTML = `<button>←</button>PROTOTYPE ${names[cur] || 'live map'}<button>→</button>`;
  bar.firstChild.onclick = () => go(-1); bar.lastChild.onclick = () => go(1);
  addEventListener('keydown', e => { if (e.key === 'ArrowLeft') go(-1); if (e.key === 'ArrowRight') go(1); });
  document.body.append(bar);
})();

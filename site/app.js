// r3 site: frame sizing, the hero session, tabs, copy buttons, the map and the Code Area picker.
(() => {
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => [...el.querySelectorAll(s)];
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');

  // Size frames by the real monospace advance, so 120 columns fill the window exactly.
  const probe = document.createElement('span');
  probe.style.cssText = 'position:absolute;visibility:hidden;font:100px var(--mono);white-space:pre';
  probe.textContent = '0'.repeat(50);
  document.body.append(probe);
  const cw = probe.getBoundingClientRect().width / 5000;
  probe.remove();
  if (cw > 0.4 && cw < 0.8) document.documentElement.style.setProperty('--cw', cw.toFixed(4));

  // Copy buttons.
  for (const b of $$('[data-copy]')) {
    const label = b.ariaLabel;
    b.addEventListener('click', async () => {
      try { await navigator.clipboard.writeText(b.dataset.copy); b.textContent = 'copied'; b.classList.add('done'); }
      catch { b.textContent = 'copy failed'; }
      b.ariaLabel = b.textContent;
      setTimeout(() => { b.textContent = 'copy'; b.ariaLabel = label; b.classList.remove('done'); }, 1600);
    });
  }

  // Tabs: roving focus with the arrow keys, per the ARIA tabs pattern.
  for (const box of $$('[data-tabs]')) {
    const tabs = $$('[role="tab"]', box);
    const pick = (t, focus) => {
      for (const o of tabs) {
        const on = o === t;
        o.setAttribute('aria-selected', on);
        o.tabIndex = on ? 0 : -1;
        document.getElementById(o.getAttribute('aria-controls')).hidden = !on;
      }
      if (focus) t.focus();
    };
    tabs.forEach((t, i) => {
      t.addEventListener('click', () => pick(t));
      t.addEventListener('keydown', e => {
        const d = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
        if (d) { e.preventDefault(); pick(tabs[(i + d + tabs.length) % tabs.length], true); }
      });
    });
    pick(tabs.find(t => t.getAttribute('aria-selected') === 'true'));
  }

  // Pick a Code Area, light up its files in the A-Z list.
  const versus = $('.versus');
  const files = $$('.file-list li', versus);
  const light = btn => {
    for (const b of $$('.areas button', versus)) b.setAttribute('aria-pressed', b === btn);
    for (const f of files) f.classList.toggle('on', f.dataset.area === btn.dataset.area);
  };
  for (const b of $$('.areas button', versus)) {
    b.addEventListener('click', () => light(b));
    b.addEventListener('mouseenter', () => light(b));
    b.addEventListener('focus', () => light(b));
  }
  light($('.areas button[aria-pressed="true"]', versus));

  // The map: a block or its name shows what to watch for in that Code Area.
  const names = $$('.legend button');
  const pick = n => {
    for (const el of names) el.setAttribute('aria-pressed', el.dataset.n === n);
    for (const el of $$('.map .room')) el.classList.toggle('on', el.dataset.n === n);
    $('#map-note').textContent = names.find(b => b.dataset.n === n).dataset.note;
  };
  for (const el of [...names, ...$$('.map .room')]) el.addEventListener('click', () => pick(el.dataset.n));

  // Hero: type an install and a real r3 session, then play the captured frames.
  const term = $('#hero-term');
  const pres = { wide: $('.frame.wide', term), narrow: $('.frame.narrow', term) };
  const done = { wide: pres.wide.innerHTML, narrow: pres.narrow.innerHTML };
  const screen = $('.screen', term);
  const chip = $('.keystroke', term);
  const tpl = (set, name) => $(`#hero-frames template[data-set="${set}"][data-frame="${name}"]`);
  const SPIN = ['⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏']; // r3's spinner, 140 ms a frame
  const PALETTES = ['paper', 'paper-night', 'textual-dark', 'tokyo-night', 'catppuccin', 'gruvbox', 'github-light'];
  const dark = matchMedia('(prefers-color-scheme: dark)');
  const ownPalette = () => dark.matches ? 'paper-night' : 'paper'; // the page's own
  let palette = ownPalette();
  let run = 0;
  let spinTimer = 0;

  const colors = (fg, bg) => {
    if (fg) { screen.style.setProperty('--tfg', fg); screen.style.setProperty('--tbg', bg); }
    else { screen.style.removeProperty('--tfg'); screen.style.removeProperty('--tbg'); }
  };
  const show = name => {
    clearInterval(spinTimer);
    for (const set of ['wide', 'narrow']) {
      pres[set].innerHTML = name === 'done' ? done[set] : tpl(set, name).innerHTML;
    }
    if (name === 'running') {
      const cells = $$('i', screen).filter(i => SPIN.includes(i.textContent));
      let n = 0;
      spinTimer = setInterval(() => { n++; for (const c of cells) c.textContent = SPIN[n % SPIN.length]; }, 140);
    }
  };
  const setPalette = name => {
    palette = name;
    // one frame holds both paper palettes, with light-dark()
    screen.style.colorScheme = { paper: 'light', 'paper-night': 'dark' }[name] || '';
    if (name.startsWith('paper')) { show('done'); colors(); }
    else { show(name); const t = tpl('wide', name); colors(t.dataset.fg, t.dataset.bg); }
    for (const b of $$('.palettes button')) b.setAttribute('aria-pressed', b.dataset.palette === name);
  };
  const press = k => {
    chip.innerHTML = '';
    const kb = document.createElement('kbd');
    kb.textContent = k;
    chip.append(kb);
  };

  async function play() {
    const id = ++run;
    const live = () => id === run;
    const sleep = ms => new Promise(r => setTimeout(r, ms));
    setPalette(ownPalette());
    chip.innerHTML = '';
    const lines = [];
    const PS = '<span class="sh-ps">~/r3</span> <span class="sh-dim">$</span> ';
    const paint = (cursor = true) => {
      const html = lines.join('\n') + (cursor ? '<span class="cursor"> </span>' : '');
      pres.wide.innerHTML = html; pres.narrow.innerHTML = html;
    };
    const type = async cmd => {
      lines.push(PS);
      for (const ch of cmd) {
        if (!live()) return;
        lines[lines.length - 1] += ch;
        paint();
        await sleep(ch === ' ' ? 90 : 34 + Math.random() * 46);
      }
      await sleep(380);
    };
    paint();
    await sleep(500);
    await type('brew install mpangrazzi/tap/r3'); if (!live()) return;
    lines.push('<span class="sh-dim">…</span>'); paint(); await sleep(700); if (!live()) return;
    await type('r3 0fff41f'); if (!live()) return;
    paint(false); await sleep(250); if (!live()) return;
    show('before'); await sleep(2200); if (!live()) return;
    press('g'); show('g'); await sleep(1700); if (!live()) return;
    press('g'); show('running'); await sleep(900); chip.innerHTML = ''; await sleep(2000); if (!live()) return;
    show('done');
    await sleep(1200); if (!live()) return;
    press('T');
    await sleep(900); if (live()) chip.innerHTML = '';
  }

  $('#replay').addEventListener('click', play);
  for (const b of $$('.palettes button')) b.addEventListener('click', () => { run++; chip.innerHTML = ''; setPalette(b.dataset.palette); });
  dark.addEventListener('change', () => { if (palette.startsWith('paper')) { run++; chip.innerHTML = ''; setPalette(ownPalette()); } });
  setPalette(ownPalette());
  if (!reduced.matches) { // play once most of the terminal is on screen
    new IntersectionObserver((es, io) => { if (es.some(e => e.isIntersecting)) { io.disconnect(); if (!run) play(); } }, { threshold: 0.5 }).observe(term);
  }
  else $('#replay').textContent = '▶ play';

  // T cycles the hero's colors, like in r3.
  document.addEventListener('keydown', e => {
    if (e.key !== 'T' || e.metaKey || e.ctrlKey || e.altKey) return;
    run++; chip.innerHTML = '';
    setPalette(PALETTES[(PALETTES.indexOf(palette) + 1) % PALETTES.length]);
  });
})();

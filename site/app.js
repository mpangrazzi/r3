// r3 site: frame sizing, the hero session, tabs, copy buttons, the Code Area picker and the key tester.
(() => {
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => [...el.querySelectorAll(s)];
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  const typing = el => el && (el.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName));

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
    b.addEventListener('click', async () => {
      try { await navigator.clipboard.writeText(b.dataset.copy); b.textContent = 'copied'; b.classList.add('done'); }
      catch { b.textContent = 'press ⌘C'; }
      setTimeout(() => { b.textContent = 'copy'; b.classList.remove('done'); }, 1600);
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
    pick(tabs.find(t => t.getAttribute('aria-selected') === 'true') || tabs[0]);
  }

  // Problem: pick a Code Area, light up its files in the A-Z list.
  const versus = $('.versus');
  if (versus) {
    const files = $$('.file-list li', versus);
    const pick = btn => {
      versus.classList.add('has-pick');
      for (const b of $$('.areas button', versus)) b.setAttribute('aria-pressed', b === btn);
      for (const f of files) f.classList.toggle('on', f.dataset.area === btn.dataset.area);
    };
    for (const b of $$('.areas button', versus)) {
      b.addEventListener('click', () => pick(b));
      b.addEventListener('mouseenter', () => pick(b));
      b.addEventListener('focus', () => pick(b));
    }
    pick($('.areas button[aria-pressed="true"]', versus));
  }

  // Reveal sections as they scroll in.
  const io = new IntersectionObserver(es => es.forEach(e => {
    if (e.isIntersecting) { e.target.classList.add('in'); io.unobserve(e.target); }
  }), { rootMargin: '0px 0px -8% 0px' });
  $$('.reveal').forEach(el => io.observe(el));

  // Hero: type an install and a real r3 session, then play the captured frames.
  const term = $('#hero-term');
  const pres = { wide: $('.frame.wide', term), narrow: $('.frame.narrow', term) };
  const done = { wide: pres.wide.innerHTML, narrow: pres.narrow.innerHTML };
  const screen = $('.screen', term);
  const chip = $('.keystroke', term);
  const tpl = (set, name) => $(`#hero-frames template[data-set="${set}"][data-frame="${name}"]`);
  const SPIN = ['⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏']; // r3's spinner, 140 ms a frame
  const PALETTES = ['textual-dark', 'tokyo-night', 'catppuccin', 'gruvbox', 'github-light'];
  let palette = 'textual-dark';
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
    if (name === 'textual-dark') { show('done'); colors(); }
    else { show(name); const t = tpl('wide', name); colors(t.dataset.fg, t.dataset.bg); }
    for (const b of $$('.palettes button')) b.setAttribute('aria-pressed', b.dataset.palette === name);
    term.classList.toggle('light', name === 'github-light');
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
    colors(); palette = 'textual-dark'; term.classList.remove('light');
    for (const b of $$('.palettes button')) b.setAttribute('aria-pressed', b.dataset.palette === 'textual-dark');
    clearInterval(spinTimer);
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
    await type('r3 --version'); if (!live()) return;
    lines.push('r3 v0.15.0'); paint(); await sleep(650); if (!live()) return;
    await type('r3 0fff41f'); if (!live()) return;
    paint(false); await sleep(250); if (!live()) return;
    show('before'); await sleep(2200); if (!live()) return;
    press('g'); show('g'); await sleep(1700); if (!live()) return;
    press('g'); show('running'); await sleep(900); chip.innerHTML = ''; await sleep(2000); if (!live()) return;
    show('done');
    await sleep(1200); if (!live()) return;
    press('T'); chip.firstChild.title = 'T cycles the colors';
    await sleep(900); if (live()) chip.innerHTML = '';
  }

  $('#replay').addEventListener('click', play);
  for (const b of $$('.palettes button')) b.addEventListener('click', () => { run++; chip.innerHTML = ''; setPalette(b.dataset.palette); });
  if (!reduced.matches) play();
  else $('#replay').textContent = '▶ play';

  // Keys: press a key (or click it) to see what it does in r3.
  const board = $('#keyboard');
  const caps = $$('.kc', board);
  const kName = $('.keybar-k', board);
  const kDesc = $('.keybar-d', board);
  let boardVisible = false;
  let armed = null;
  new IntersectionObserver(([e]) => { boardVisible = e.isIntersecting; }, { threshold: 0.35 }).observe(board);
  const say = (cap, key) => {
    const twice = cap.dataset.twice;
    caps.forEach(c => c.classList.remove('armed'));
    if (twice && armed !== cap) {
      armed = cap;
      cap.classList.add('armed');
      kName.textContent = key;
      kDesc.textContent = twice;
    } else {
      armed = null;
      kName.textContent = twice ? `${key} ${key}` : key;
      kDesc.textContent = cap.dataset.d;
    }
    cap.classList.remove('hit'); void cap.offsetWidth; cap.classList.add('hit');
    setTimeout(() => cap.classList.remove('hit'), 160);
  };
  for (const c of caps) c.addEventListener('click', () => say(c, c.dataset.k.split(' ')[0].replace(/^ $/, 'space').replace('Enter', 'enter').replace('Escape', 'esc')));

  document.addEventListener('keydown', e => {
    if (e.metaKey || e.ctrlKey || e.altKey || typing(e.target)) return;
    if ((e.key === 'Enter' || e.key === ' ') && e.target.closest('button, a, summary')) return; // let the focused control act
    if (e.key === 'T' && !boardVisible) { // T anywhere cycles the hero's colors, like in r3
      run++; chip.innerHTML = '';
      setPalette(PALETTES[(PALETTES.indexOf(palette) + 1) % PALETTES.length]);
      return;
    }
    if (!boardVisible) return;
    const cap = caps.find(c => c.dataset.k.split(' ').includes(e.key) || (c.dataset.k === ' ' && e.key === ' '));
    if (!cap) { armed = null; caps.forEach(c => c.classList.remove('armed')); return; }
    if (e.key === ' ' && e.target === document.body) e.preventDefault(); // space shows the key instead of scrolling
    const label = { ' ': 'space', Enter: 'enter', Escape: 'esc' }[e.key] || e.key;
    say(cap, label);
    if (e.key === 'T') setPalette(PALETTES[(PALETTES.indexOf(palette) + 1) % PALETTES.length]);
  });
})();

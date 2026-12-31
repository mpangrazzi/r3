(() => {
  'use strict';

  function storageGet(key) {
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  }

  function storageSet(key, value) {
    try {
      localStorage.setItem(key, value);
    } catch {
      // Storage may be unavailable in restricted contexts.
    }
  }

  const ui = {
    state: null,
    bootError: '',
    prTab: 'map',
    mapSelectedIdx: 0,
    diffFocus: 'tree',
    treeCursor: null,
    codeLineCursor: 0,
    codeSide: 'RIGHT',
    visualAnchor: null,
    diffMode: storageGet('r3_diff_mode') === 'split' ? 'split' : 'unified',
    sidebarCollapsed: storageGet('r3_sidebar_collapsed') === '1' || window.innerWidth <= 900,
    inboxTab: 'prs',
    inboxFilter: '',
    inboxData: null,
    inboxLoading: false,
    inboxSelectedIdx: 0,
    openTargetValue: '',
    openingTarget: '',
    diffFilter: '',
    unreviewedOnly: false,
    openAreas: new Set([0]),
    activeChangeId: null,
    changeCache: null,
    changeLoading: false,
    changeError: '',
    draft: { comments: [], summary: '' },
    inlineDraft: null,
    inlineReply: null,
    inlineReplyBody: '',
    drawerOpen: false,
    drawerSelectedIdx: 0,
    drawerEditIdx: -1,
    drawerEditBody: '',
    drawerEditWas: undefined,
    drawerEditSuggestion: null,
    drawerEditUseSuggestion: false,
    summarySaveTimer: null,
    summaryBase: '',
    summarySaving: Promise.resolve(),
    deletingDraft: false,
    approving: false,
    armedKey: null,
    armedTimer: null,
    toastTimer: null,
    helpOpen: false,
    lastFocusBeforeOverlay: null,
    openError: '',
    noticeDismissedKey: '',
    goalExpanded: false,
    sseDisconnected: false,
    pendingScrollLine: null,
    sse: null,
    refreshingState: false,
    queuedRefresh: false,
    startingOverview: false,
    changeStale: false,
    changeAbort: null,
    areaByChange: new Map(),
    areaByIdx: new Map(),
    hasVisualRange: false,
    prevRangeMin: -1,
    prevRangeMax: -1,
    renderedGoal: null,
    goalExpandRaf: 0,
    areaBriefOpen: false,
  };

  const els = {};

  // visible is analysis.Visible for the text the page builds itself: file
  // names, comments, errors. Diff lines arrive already visible.
  const hiddenRe = /[\0-\x08\x0b-\x1f\x7f-\x9f\xad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180b-\u180f\u200b\u2028-\u202e\u2060-\u206f\u3164\ufe00-\ufe0d\ufeff\uffa0\ufff9-\ufffb\u{e0000}-\u{e0fff}]|(?<=[A-Za-z0-9_])[\u200c-\u200f]|(?<=(?!\u2139)\p{L})[\ufe0e\ufe0f]/gu;

  function visible(s) {
    return String(s).replace(hiddenRe, (ch, at, all) => {
      const c = ch.codePointAt(0);
      if (ch === '\r' && (at + 1 === all.length || all[at + 1] === '\n')) return '';
      return c < 0x20 ? String.fromCodePoint(0x2400 + c) : c === 0x7f ? '\u2421' : '\u2426';
    });
  }

  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v === null || v === undefined || v === false) continue;
        if (k === 'class') node.className = v;
        else if (k === 'text') node.textContent = visible(v);
        else if (k === 'checked') node.checked = Boolean(v);
        else if (k === 'disabled') node.disabled = Boolean(v);
        else if (k === 'value') node.value = String(v);
        else if (k === 'title') node.title = visible(v);
        else if (k.startsWith('on') && typeof v === 'function') {
          node.addEventListener(k.slice(2), v);
        } else {
          node.setAttribute(k, v === true ? '' : String(v));
        }
      }
    }
    for (const child of children.flat()) {
      if (child === null || child === undefined || child === false) continue;
      node.appendChild(typeof child === 'string' ? document.createTextNode(visible(child)) : child);
    }
    return node;
  }

  function initColorMode() {
    const saved = storageGet('r3_theme');
    const prefersLight = window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;
    const mode = saved === 'light' || saved === 'dark' ? saved : (prefersLight ? 'light' : 'dark');
    document.documentElement.dataset.mode = mode;
  }

  function toggleColorMode() {
    const next = document.documentElement.dataset.mode === 'light' ? 'dark' : 'light';
    document.documentElement.dataset.mode = next;
    storageSet('r3_theme', next);
  }

  function setSidebarWidth(w) {
    const clamped = Math.min(540, Math.max(250, Math.round(w)));
    document.documentElement.style.setProperty('--sidebar-w', clamped + 'px');
    storageSet('r3_sidebar_w', String(clamped));
    if (els.splitHandle) els.splitHandle.setAttribute('aria-valuenow', String(clamped));
  }

  function initSidebar() {
    const saved = Number(storageGet('r3_sidebar_w'));
    if (Number.isFinite(saved) && saved >= 250 && saved <= 540) {
      setSidebarWidth(saved);
    }
    applySidebarCollapsed();
  }

  function applySidebarCollapsed() {
    document.body.dataset.sidebarCollapsed = ui.sidebarCollapsed ? 'true' : 'false';
    if (els.btnToggleSidebar) {
      els.btnToggleSidebar.setAttribute('aria-expanded', String(!ui.sidebarCollapsed));
    }
  }

  function setSidebarCollapsed(collapsed) {
    ui.sidebarCollapsed = Boolean(collapsed);
    storageSet('r3_sidebar_collapsed', ui.sidebarCollapsed ? '1' : '0');
    applySidebarCollapsed();
  }

  function toggleSidebar() {
    setSidebarCollapsed(!ui.sidebarCollapsed);
    if (ui.sidebarCollapsed && ui.prTab === 'diff' && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId) {
      ui.diffFocus = 'code';
      document.body.dataset.diffFocus = 'code';
    }
    renderKeybar();
  }

  function showToast(msg, kind) {
    els.toastMsg.textContent = msg;
    const isErr = kind === 'error';
    els.toast.className = 'toast' + (isErr ? ' is-error' : kind === 'ok' ? ' is-ok' : '');
    els.toast.setAttribute('role', isErr ? 'alert' : 'status');
    els.toast.setAttribute('aria-live', isErr ? 'assertive' : 'polite');
    els.toastDismiss.hidden = !isErr;
    els.toast.hidden = false;
    clearTimeout(ui.toastTimer);
    ui.toastTimer = setTimeout(() => {
      els.toast.hidden = true;
    }, isErr ? 5600 : 3200);
  }

  async function api(path, options) {
    const opts = Object.assign({ headers: {} }, options);
    if (opts.body && typeof opts.body !== 'string') {
      opts.headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(opts.body);
    }
    const resp = await fetch(path, opts);
    const text = await resp.text();
    let data = null;
    try {
      data = text ? JSON.parse(text) : null;
    } catch {
      data = null;
    }
    if (!resp.ok) {
      const msg = (data && data.error) || text || resp.statusText;
      const err = new Error(msg);
      err.status = resp.status;
      throw err;
    }
    return data;
  }

  function formatRelative(iso) {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    const secs = Math.max(0, Math.round((Date.now() - d.getTime()) / 1000));
    if (secs < 60) return 'just now';
    const mins = Math.round(secs / 60);
    if (mins < 60) return mins + 'm ago';
    const hrs = Math.round(mins / 60);
    if (hrs < 24) return hrs + 'h ago';
    const days = Math.round(hrs / 24);
    return days + 'd ago';
  }

  function fuzzyMatch(q, s) {
    if (!q) return true;
    const ql = q.toLowerCase();
    const sl = s.toLowerCase();
    let j = 0;
    for (let i = 0; i < ql.length; i++) {
      const idx = sl.indexOf(ql[i], j);
      if (idx < 0) return false;
      j = idx + 1;
    }
    return true;
  }

  function renderProgress(done, total) {
    const fill = el('span', { class: 'progress-fill' });
    const pct = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
    fill.style.width = pct + '%';
    return el('span', { class: 'progress-wrap' },
      el('span', { class: 'progress-track' }, fill),
      el('span', { text: `${done}/${total}` })
    );
  }

  function splitPath(path) {
    const idx = path.lastIndexOf('/');
    if (idx < 0) return { dir: '', base: path };
    return { dir: path.slice(0, idx + 1), base: path.slice(idx + 1) };
  }

  const richMarkRe = /<good>(.*?)<\/good>|<warn>(.*?)<\/warn>|<risk>(.*?)<\/risk>|\*\*([^\s*](?:(?:[^*]|\*[^*])*?\*?[^\s*])?)\*\*|`([^`\n]+)`/g;
  const richRes = [];
  const wordCharRe = /[\p{L}\p{N}_]/u;

  function renderRich(text, depth = 0) {
    const frag = document.createDocumentFragment();
    if (!text) return frag;
    const s = String(text);
    let re = richRes[depth];
    if (!re) {
      re = new RegExp(richMarkRe.source, 'g');
      richRes[depth] = re;
    }
    re.lastIndex = 0;
    let plain = 0;
    let m;
    while ((m = re.exec(s)) !== null) {
      const start = m.index;
      const end = start + m[0].length;
      if (m[4] !== undefined) {
        const before = start > 0 ? s[start - 1] : '';
        const after = end < s.length ? s[end] : '';
        if ((before && wordCharRe.test(before)) || (after && wordCharRe.test(after))) {
          re.lastIndex = start + 2;
          continue;
        }
      }
      if (plain < start) {
        frag.appendChild(document.createTextNode(s.slice(plain, start)));
      }
      if (m[1] !== undefined) {
        frag.appendChild(el('span', { class: 'rich-good' }, renderRich(m[1], depth + 1)));
      } else if (m[2] !== undefined) {
        frag.appendChild(el('span', { class: 'rich-warn' }, renderRich(m[2], depth + 1)));
      } else if (m[3] !== undefined) {
        frag.appendChild(el('span', { class: 'rich-risk' }, renderRich(m[3], depth + 1)));
      } else if (m[4] !== undefined) {
        frag.appendChild(el('strong', null, renderRich(m[4], depth + 1)));
      } else {
        frag.appendChild(el('code', { class: 'rich-code', text: m[5] }));
      }
      plain = end;
    }
    if (plain < s.length) {
      frag.appendChild(document.createTextNode(s.slice(plain)));
    }
    return frag;
  }

  function disarmKey() {
    ui.armedKey = null;
    clearTimeout(ui.armedTimer);
    ui.armedTimer = null;
  }

  function clearArmedKey() {
    if (!ui.armedKey) return;
    disarmKey();
    if (ui.state) renderTopbar(ui.state);
    renderKeybar();
  }

  function armKey(key) {
    disarmKey();
    ui.armedKey = key;
    if (ui.state) renderTopbar(ui.state);
    renderKeybar();
    ui.armedTimer = setTimeout(() => {
      disarmKey();
      if (ui.state) renderTopbar(ui.state);
      renderKeybar();
    }, 5000);
  }

  function sparkleIcon() {
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('class', 'overview-icon');
    svg.setAttribute('viewBox', '0 0 16 16');
    svg.setAttribute('width', '13');
    svg.setAttribute('height', '13');
    svg.setAttribute('aria-hidden', 'true');
    const p = document.createElementNS(ns, 'path');
    p.setAttribute('fill', 'currentColor');
    p.setAttribute('d', 'M8 1.5l1.35 3.65L13 6.5l-3.65 1.35L8 11.5 6.65 7.85 3 6.5l3.65-1.35L8 1.5zM12.5 10.5l.65 1.75 1.75.65-1.75.65-.65 1.75-.65-1.75-1.75-.65 1.75-.65.65-1.75z');
    svg.appendChild(p);
    return svg;
  }

  function stripRichMarkup(text) {
    if (!text) return '';
    return String(text)
      .replace(/<\/?(?:good|warn|risk)>/g, '')
      .replace(/\*\*([^\s*](?:(?:[^*]|\*[^*])*?\*?[^\s*])?)\*\*/g, '$1')
      .replace(/`([^`\n]+)`/g, '$1')
      .trim();
  }

  function areaSignature(st) {
    if (!st || !st.areas) return '';
    return st.areas.map((a) => `${a.index}:${a.title}`).join('|');
  }

  function areaDisplayNum(areaIdx, st) {
    if (!st || !st.areas) return '';
    let n = 0;
    for (const a of st.areas) {
      if (!a.noise) n++;
      if (a.index === areaIdx) return a.noise ? 'N' : String(n);
    }
    return '';
  }

  function isOverviewRunning(st) {
    return Boolean(st && st.overview_running);
  }

  function isOverviewOff(st) {
    return Boolean(st && st.overview_status && (st.overview_status.startsWith('AI off') || st.overview_status.startsWith('Overview off')));
  }

  function isOverviewFailure(st) {
    return Boolean(st && !isOverviewRunning(st) && st.overview_status && /fail|error/i.test(st.overview_status));
  }

  function canWriteOverview(st) {
    return Boolean(st && st.screen === 'pr' && st.llm_enabled && !st.parsing && !isOverviewRunning(st) && !ui.startingOverview && !st.overview_ready && !isOverviewOff(st));
  }

  function isMapCalloutVisible(st) {
    return Boolean(
      st && st.screen === 'pr' && ui.prTab === 'map'
      && (st.overview_ask || isOverviewRunning(st) || ui.startingOverview || isOverviewFailure(st))
      && st.llm_enabled && !st.parsing && !st.overview_ready && !isOverviewOff(st)
    );
  }

  function initPRTree(st) {
    ui.openAreas = new Set();
    if (st.areas && st.areas.length > 0) ui.openAreas.add(st.areas[0].index);
    ui.activeChangeId = firstVisibleChangeId(st);
    if (ui.activeChangeId) {
      ui.treeCursor = { kind: 'change', areaIdx: areaOfChange(ui.activeChangeId), changeId: ui.activeChangeId };
    } else if (st.areas && st.areas.length > 0) {
      ui.treeCursor = { kind: 'area', areaIdx: st.areas[0].index };
      ui.diffFocus = 'tree';
      document.body.dataset.diffFocus = 'tree';
    } else {
      ui.treeCursor = null;
      ui.diffFocus = 'tree';
      document.body.dataset.diffFocus = 'tree';
    }
  }

  function reconcileTreeCursor(ensureActiveOpen) {
    const st = ui.state;
    if (!st || st.screen !== 'pr') return;
    const areas = st.areas || [];
    if (areas.length === 0) {
      ui.treeCursor = null;
      ui.activeChangeId = null;
      ui.diffFocus = 'tree';
      document.body.dataset.diffFocus = 'tree';
      return;
    }

    if (ui.treeCursor && ui.treeCursor.kind === 'change') {
      const nextAreaIdx = areaOfChange(ui.treeCursor.changeId);
      if (nextAreaIdx >= 0 && st.changes && st.changes[ui.treeCursor.changeId]) {
        if (ui.treeCursor.areaIdx !== nextAreaIdx) {
          ui.treeCursor = { kind: 'change', areaIdx: nextAreaIdx, changeId: ui.treeCursor.changeId };
          ui.openAreas.add(nextAreaIdx);
        }
        ui.activeChangeId = ui.treeCursor.changeId;
      } else {
        ui.treeCursor = null;
        ui.diffFocus = 'tree';
        document.body.dataset.diffFocus = 'tree';
      }
    } else if (ui.treeCursor && ui.treeCursor.kind === 'area') {
      if (!areas.some((a) => a.index === ui.treeCursor.areaIdx)) {
        ui.treeCursor = null;
        ui.diffFocus = 'tree';
        document.body.dataset.diffFocus = 'tree';
      }
    }

    if (ensureActiveOpen) {
      const targetAreaIdx = ui.treeCursor && ui.treeCursor.areaIdx >= 0
        ? ui.treeCursor.areaIdx
        : (ui.activeChangeId ? areaOfChange(ui.activeChangeId) : -1);
      ui.openAreas.add(targetAreaIdx >= 0 ? targetAreaIdx : areas[0].index);
    }

    const rows = visibleTreeRows();
    if (rows.length === 0) return;

    const stillVisible = ui.treeCursor && rows.some((r) => (
      ui.treeCursor.kind === 'area'
        ? (r.kind === 'area' && r.areaIdx === ui.treeCursor.areaIdx)
        : (r.kind === 'change' && r.changeId === ui.treeCursor.changeId)
    ));
    if (!stillVisible) {
      const firstChange = rows.find((r) => r.kind === 'change');
      const fallback = firstChange || rows[0];
      if (fallback.kind === 'change') {
        ui.treeCursor = { kind: 'change', areaIdx: fallback.areaIdx, changeId: fallback.changeId };
        ui.activeChangeId = fallback.changeId;
        ui.openAreas.add(fallback.areaIdx);
      } else {
        ui.treeCursor = { kind: 'area', areaIdx: fallback.areaIdx };
        ui.diffFocus = 'tree';
        document.body.dataset.diffFocus = 'tree';
      }
    }
  }

  function applyState(st) {
    const prev = ui.state;
    if (prev && st && typeof st.version === 'number' && typeof prev.version === 'number' && st.version < prev.version) {
      return null;
    }
    const prevScreen = prev ? prev.screen : '';
    const prevRepo = prev ? prev.repo : '';
    const prevPR = prev && prev.pr ? prev.pr.number : 0;
    const prevHead = prev ? prev.head_sha : '';
    const nextScreen = st ? st.screen : '';
    const nextRepo = st ? st.repo : '';
    const nextPR = st && st.pr ? st.pr.number : 0;
    const nextHead = st ? st.head_sha : '';
    const prSwitched = nextScreen !== 'pr' || prevScreen !== nextScreen || prevRepo !== nextRepo || prevPR !== nextPR;
    const changed = prSwitched || prevHead !== nextHead;
    if (prSwitched) {
      clearTimeout(ui.summarySaveTimer);
      ui.summarySaveTimer = null;
      if (ui.changeAbort) {
        ui.changeAbort.abort();
        ui.changeAbort = null;
      }
      ui.diffFilter = '';
      ui.unreviewedOnly = false;
      ui.draft = { comments: [], summary: '' };
      if (els.reviewSummary) setSummary('');
      ui.changeLoading = false;
      ui.pendingScrollLine = null;
      ui.areaBriefOpen = false;
      ui.changeStale = false;
      ui.renderedGoal = null;
    }
    if (changed) {
      disarmKey();
      ui.mapSelectedIdx = 0;
      ui.diffFocus = 'tree';
      document.body.dataset.diffFocus = 'tree';
      ui.treeCursor = null;
      ui.codeLineCursor = 0;
      ui.codeSide = 'RIGHT';
      ui.visualAnchor = null;
      ui.hasVisualRange = false;
      ui.prevRangeMin = -1;
      ui.prevRangeMax = -1;
      ui.inlineDraft = null;
      ui.inlineReply = null;
      ui.inlineReplyBody = '';
      ui.drawerEditIdx = -1;
      ui.drawerEditBody = '';
      ui.drawerEditSuggestion = null;
      ui.drawerEditUseSuggestion = false;
      ui.drawerSelectedIdx = 0;
      ui.changeCache = null;
      ui.changeError = '';
      ui.changeStale = false;
      ui.noticeDismissedKey = '';
      ui.goalExpanded = false;
    }
    if (prev && st && prev.goal !== st.goal) {
      ui.goalExpanded = false;
    }
    const areaByChange = new Map();
    const areaByIdx = new Map();
    if (st && st.areas) {
      for (const a of st.areas) {
        areaByIdx.set(a.index, a);
        if (a.change_ids) {
          for (const id of a.change_ids) {
            areaByChange.set(id, a.index);
          }
        }
      }
    }
    ui.areaByChange = areaByChange;
    ui.areaByIdx = areaByIdx;
    ui.state = st;
    ui.bootError = '';
    return changed;
  }

  function reconcileAfterStateUpdate(st, prevParsing, prevAreaCount, prevOverviewRunning, prevOverviewReady, prevAreaSig) {
    const overviewLanded = (!prevOverviewReady && Boolean(st.overview_ready))
      || (prevOverviewRunning && !isOverviewRunning(st) && Boolean(st.overview_ready));
    const nextAreaSig = areaSignature(st);
    const areasRegrouped = overviewLanded || (!prevParsing && !st.parsing && prevAreaSig !== '' && prevAreaSig !== nextAreaSig);

    if (areasRegrouped) {
      if (ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId && st.changes[ui.activeChangeId]) {
        const newAreaIdx = areaOfChange(ui.activeChangeId);
        ui.openAreas = new Set(newAreaIdx >= 0 ? [newAreaIdx] : (st.areas.length > 0 ? [st.areas[0].index] : []));
        ui.treeCursor = newAreaIdx >= 0
          ? { kind: 'change', areaIdx: newAreaIdx, changeId: ui.activeChangeId }
          : null;
        if (!ui.treeCursor) {
          ui.diffFocus = 'tree';
          document.body.dataset.diffFocus = 'tree';
        }
      } else {
        const visAreas = visibleTreeRows().filter((r) => r.kind === 'area');
        const firstArea = visAreas.length > 0 ? visAreas[0].area : (st.areas.length > 0 ? st.areas[0] : null);
        ui.openAreas = new Set(firstArea ? [firstArea.index] : []);
        ui.mapSelectedIdx = 0;
        ui.activeChangeId = firstArea && firstArea.change_ids && firstArea.change_ids.length > 0
          ? firstArea.change_ids[0]
          : firstVisibleChangeId(st);
        ui.treeCursor = firstArea ? { kind: 'area', areaIdx: firstArea.index } : null;
        ui.diffFocus = 'tree';
        document.body.dataset.diffFocus = 'tree';
      }
      if (overviewLanded && prevOverviewRunning) {
        const nonNoise = (st.areas || []).filter((a) => !a.noise).length;
        showToast(`Overview ready · ${nonNoise} Code Area${nonNoise === 1 ? '' : 's'}`, 'ok');
      }
    }

    if (!ui.activeChangeId || !st.changes[ui.activeChangeId]) {
      ui.activeChangeId = firstVisibleChangeId(st);
      ui.changeCache = null;
      if (ui.activeChangeId) {
        ui.treeCursor = { kind: 'change', areaIdx: areaOfChange(ui.activeChangeId), changeId: ui.activeChangeId };
      }
    }
    const becameReady = (prevParsing && !st.parsing) || (prevAreaCount === 0 && st.areas.length > 0);
    reconcileTreeCursor(becameReady || areasRegrouped);
    return areasRegrouped;
  }

  function isInlineEditing() {
    return Boolean(ui.inlineDraft || ui.inlineReply);
  }

  // typedWords reports whether closing the open editor would lose something.
  function typedWords() {
    const d = ui.inlineDraft;
    if (d && (d.codeTyped || (d.body || '').trim() && d.body !== (d.was || ''))) return true;
    if (ui.inlineReply && ui.inlineReplyBody.trim()) return true;
    return ui.drawerEditIdx >= 0 && Boolean(ui.drawerCodeTyped || ui.drawerEditBody.trim() && ui.drawerEditBody !== ui.drawerEditWas);
  }

  // keepsWords stops a click or key that would close an editor with words in it.
  function keepsWords() {
    if (!typedWords()) return false;
    showToast('Save or cancel what you typed first');
    return true;
  }

  function closeDrawer() {
    if (!keepsWords()) setDrawerOpen(false);
  }

  // deleteOnSecondClick arms a Delete button on its first click.
  function deleteOnSecondClick(btn, index) {
    if (btn.dataset.armed) {
      deleteDraftComment(index);
      return;
    }
    btn.dataset.armed = '1';
    btn.textContent = 'Really delete?';
  }

  function cancelInlineEdit() {
    ui.inlineDraft = null;
    ui.inlineReply = null;
    ui.inlineReplyBody = '';
    if (ui.changeStale && ui.activeChangeId) {
      ui.changeStale = false;
      loadChange(ui.activeChangeId, true);
    } else {
      renderCodePane();
    }
  }

  async function refreshState() {
    if (ui.refreshingState) {
      ui.queuedRefresh = true;
      return;
    }
    ui.refreshingState = true;
    try {
      const prevParsing = ui.state ? ui.state.parsing : false;
      const prevAreaCount = ui.state && ui.state.areas ? ui.state.areas.length : 0;
      const prevOverviewRunning = isOverviewRunning(ui.state);
      const prevOverviewReady = Boolean(ui.state && ui.state.overview_ready);
      const prevAreaSig = areaSignature(ui.state);
      const prevActiveId = ui.activeChangeId;
      const st = await api('/api/state');
      const prChanged = applyState(st);
      if (prChanged === null) return;

      if (st.screen === 'pr') {
        let areasRegrouped = false;
        if (prChanged) {
          initPRTree(st);
        } else {
          areasRegrouped = reconcileAfterStateUpdate(st, prevParsing, prevAreaCount, prevOverviewRunning, prevOverviewReady, prevAreaSig);
        }
        await loadDraft();
        render({ preserveCodePane: !prChanged && isInlineEditing(), preserveDrawerEdit: !prChanged && ui.drawerEditIdx >= 0 });
        if (areasRegrouped && ui.prTab === 'diff') {
          scrollSidebarToCursor();
        }
        if (ui.prTab === 'diff' && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId) {
          if (isInlineEditing()) {
            ui.changeStale = true;
          } else {
            await loadChange(ui.activeChangeId, !prChanged && ui.activeChangeId === prevActiveId);
          }
        }
      } else {
        setDrawerOpen(false);
        render();
        if (!ui.inboxData && !ui.inboxLoading) {
          await fetchInbox();
        }
      }
    } catch (err) {
      if (!ui.state) {
        ui.bootError = err.message;
        renderBootError();
      } else {
        showToast(err.message, 'error');
      }
    } finally {
      ui.refreshingState = false;
      if (ui.queuedRefresh) {
        ui.queuedRefresh = false;
        refreshState();
      }
    }
  }

  function renderBootError() {
    els.viewBoot.hidden = false;
    els.viewBoot.textContent = '';
    els.viewBoot.appendChild(el('div', { class: 'boot-inner' },
      el('div', { class: 'empty-state' },
        el('h2', { class: 'empty-title', text: 'Could not connect to r3 serve' }),
        el('p', { class: 'empty-body', text: ui.bootError || 'Local review server did not respond.' }),
        el('button', { type: 'button', class: 'btn btn-primary btn-sm', onclick: () => refreshState() }, 'Retry')
      )
    ));
  }

  async function loadDraft() {
    if (!ui.state || ui.state.screen !== 'pr' || ui.state.is_commit) {
      ui.draft = { comments: [], summary: '' };
      return;
    }
    try {
      const d = await api('/api/pr/draft');
      ui.draft = {
        comments: Array.isArray(d.comments) ? d.comments : [],
        summary: d.summary || '',
      };
    } catch {
      ui.draft = { comments: [], summary: '' };
    }
  }

  async function fetchInbox() {
    ui.inboxLoading = true;
    renderInbox();
    try {
      ui.inboxData = await api('/api/inbox');
      ui.inboxSelectedIdx = 0;
    } catch (err) {
      ui.inboxData = { has_repo: false, bare: false, sections: [], commits: [], error: err.message };
    } finally {
      ui.inboxLoading = false;
      renderInbox();
      renderKeybar();
    }
  }

  function defaultCursorRow(detail) {
    if (!detail) return 0;
    if (ui.diffMode === 'split') {
      const rows = detail.split_rows || [];
      const firstChanged = rows.findIndex((r) => (r.left && r.left.kind !== ' ') || (r.right && r.right.kind !== ' '));
      return firstChanged >= 0 ? firstChanged : 0;
    }
    const lines = detail.lines || [];
    const firstChanged = lines.findIndex((l) => l.kind !== ' ');
    return firstChanged >= 0 ? firstChanged : 0;
  }

  function rowCountForDetail(detail) {
    if (!detail) return 0;
    return ui.diffMode === 'split' ? (detail.split_rows || []).length : (detail.lines || []).length;
  }

  function rowIndexForLineIndex(detail, lineIndex) {
    if (!detail || lineIndex === null || lineIndex === undefined) return 0;
    if (ui.diffMode === 'split') {
      const idx = (detail.split_rows || []).findIndex((r) => (r.left && r.left.index === lineIndex) || (r.right && r.right.index === lineIndex));
      return idx >= 0 ? idx : 0;
    }
    const idx = (detail.lines || []).findIndex((l) => l.index === lineIndex);
    return idx >= 0 ? idx : 0;
  }

  async function loadChange(id, preserveScroll) {
    if (ui.changeAbort) {
      ui.changeAbort.abort();
      ui.changeAbort = null;
    }
    if (!id) {
      ui.changeCache = null;
      ui.changeLoading = false;
      ui.changeError = '';
      renderCodePane();
      return;
    }
    const controller = new AbortController();
    ui.changeAbort = controller;
    const switching = !ui.changeCache || ui.changeCache.id !== id;
    ui.changeError = '';
    if (switching) {
      disarmKey();
      ui.changeLoading = true;
      ui.codeSide = 'RIGHT';
      ui.visualAnchor = null;
      renderCodePane();
    }
    try {
      const detail = await api('/api/change?id=' + encodeURIComponent(id), { signal: controller.signal });
      if (ui.activeChangeId !== id || controller.signal.aborted) return;
      const curScroll = preserveScroll && els.codePane.querySelector('.diff-scroll');
      const scrollTop = curScroll ? curScroll.scrollTop : 0;
      ui.changeCache = detail;
      ui.changeLoading = false;
      ui.changeError = '';
      ui.changeStale = false;
      if (ui.pendingScrollLine !== null) {
        ui.codeLineCursor = rowIndexForLineIndex(detail, ui.pendingScrollLine);
      } else if (switching) {
        ui.codeLineCursor = defaultCursorRow(detail);
      } else {
        const maxRow = Math.max(0, rowCountForDetail(detail) - 1);
        ui.codeLineCursor = Math.min(ui.codeLineCursor, maxRow);
      }
      renderCodePane();
      if (ui.pendingScrollLine !== null) {
        const target = els.codePane.querySelector(`[data-row-idx="${ui.codeLineCursor}"]`);
        if (target) target.scrollIntoView({ block: 'center' });
        ui.pendingScrollLine = null;
      } else if (preserveScroll) {
        const sc = els.codePane.querySelector('.diff-scroll');
        if (sc) sc.scrollTop = scrollTop;
      }
    } catch (err) {
      if (err && err.name === 'AbortError') return;
      if (ui.activeChangeId !== id) return;
      ui.pendingScrollLine = null;
      ui.changeLoading = false;
      ui.changeError = err.message;
      renderCodePane();
      showToast(err.message, 'error');
    } finally {
      if (ui.changeAbort === controller) ui.changeAbort = null;
    }
  }

  function connectEvents() {
    if (ui.sse) ui.sse.close();
    const es = new EventSource('/api/events');
    ui.sse = es;
    es.onopen = () => {
      if (ui.sseDisconnected) {
        ui.sseDisconnected = false;
        if (ui.state) renderNotice(ui.state);
      }
    };
    es.onerror = () => {
      if (es.readyState === EventSource.CLOSED || es.readyState === EventSource.CONNECTING) {
        if (!ui.sseDisconnected) {
          ui.sseDisconnected = true;
          if (ui.state) renderNotice(ui.state);
        }
      }
    };
    es.addEventListener('update', (ev) => {
      if (ui.sseDisconnected) {
        ui.sseDisconnected = false;
        if (ui.state) renderNotice(ui.state);
      }
      try {
        const payload = JSON.parse(ev.data);
        if (!ui.state || payload.version > ui.state.version) {
          refreshState();
        }
      } catch {
        refreshState();
      }
    });
  }

  function firstVisibleChangeId(st) {
    if (!st || !st.areas) return null;
    for (const area of st.areas) {
      if (area.noise) continue;
      if (area.change_ids && area.change_ids.length > 0) return area.change_ids[0];
    }
    for (const area of st.areas) {
      if (area.change_ids && area.change_ids.length > 0) return area.change_ids[0];
    }
    return null;
  }

  function visibleTreeRows() {
    const st = ui.state;
    if (!st || !st.areas) return [];
    const q = ui.diffFilter.trim().toLowerCase();
    const rows = [];
    let displayNum = 0;
    for (const area of st.areas) {
      const items = area.change_ids
        .map((id) => st.changes[id])
        .filter((c) => {
          if (!c) return false;
          if (ui.unreviewedOnly && (c.reviewed || area.noise || c.noise)) return false;
          if (q && !fuzzyMatch(q, `${c.symbol} ${c.file} ${area.title}`)) return false;
          return true;
        });
      if (items.length === 0) continue;
      if (!area.noise) displayNum++;
      const open = q ? true : ui.openAreas.has(area.index);
      rows.push({ kind: 'area', areaIdx: area.index, area, items, open, numLabel: area.noise ? 'N' : String(displayNum) });
      if (open) {
        for (const c of items) {
          rows.push({ kind: 'change', areaIdx: area.index, changeId: c.id, change: c });
        }
      }
    }
    return rows;
  }

  function areaOfChange(changeId) {
    if (!changeId || !ui.areaByChange) return -1;
    const idx = ui.areaByChange.get(changeId);
    return idx === undefined ? -1 : idx;
  }

  function syncDocumentTitle(st) {
    if (st && st.screen === 'pr' && st.pr) {
      const label = st.is_commit ? st.pr.head_ref : `#${st.pr.number}`;
      document.title = `${label} ${st.pr.title} · r3`;
    } else if (st && st.repo) {
      document.title = `${st.repo} Inbox · r3`;
    } else {
      document.title = 'r3 review';
    }
  }

  function syncScrim() {
    const show = ui.drawerOpen || ui.helpOpen;
    els.overlayScrim.hidden = !show;
  }

  function setDrawerOpen(open) {
    const wasOpen = ui.drawerOpen;
    ui.drawerOpen = Boolean(open);
    if (ui.drawerOpen && !wasOpen) {
      ui.helpOpen = false;
      ui.drawerSelectedIdx = 0;
      ui.lastFocusBeforeOverlay = document.activeElement;
      setDrawerError('');
      els.drawerSuccess.hidden = true;
    } else if (!ui.drawerOpen && wasOpen) {
      ui.drawerEditIdx = -1;
      ui.drawerEditBody = '';
      ui.drawerEditSuggestion = null;
      ui.drawerEditUseSuggestion = false;
    }
    renderDrawer();
    els.helpPopover.hidden = !ui.helpOpen;
    els.btnHelp.setAttribute('aria-expanded', String(ui.helpOpen));
    els.btnReview.setAttribute('aria-expanded', String(ui.drawerOpen));
    syncScrim();
    renderKeybar();
    if (ui.drawerOpen && !wasOpen) {
      els.btnCloseDrawer.focus();
    } else if (!ui.drawerOpen && wasOpen && ui.lastFocusBeforeOverlay && ui.lastFocusBeforeOverlay.focus) {
      ui.lastFocusBeforeOverlay.focus();
      ui.lastFocusBeforeOverlay = null;
    }
  }

  // sortHelp puts the keys of the view in focus first. A row says in data-in
  // which views it is for; one that says nothing goes with the others.
  function sortHelp() {
    const st = ui.state;
    const view = !st || st.screen === 'inbox' ? 'inbox' : ui.prTab === 'map' ? 'map' : ui.diffFocus === 'code' ? 'code' : 'tree';
    const grid = els.helpPopover.querySelector('.shortcut-grid');
    const rows = Array.from(grid.querySelectorAll('dt'), (dt) => [dt, dt.nextElementSibling]);
    if (!ui.helpRows) ui.helpRows = rows; // the order in index.html
    const here = ([dt]) => (dt.dataset.in || '').split(' ').includes(view);
    grid.append(...ui.helpRows.filter(here).flat(), ...ui.helpRows.filter((r) => !here(r)).flat());
  }

  function setHelpOpen(open) {
    const wasOpen = ui.helpOpen;
    ui.helpOpen = Boolean(open);
    if (ui.helpOpen && !wasOpen) {
      ui.drawerOpen = false;
      ui.lastFocusBeforeOverlay = document.activeElement;
      sortHelp();
    }
    renderDrawer();
    els.helpPopover.hidden = !ui.helpOpen;
    els.btnHelp.setAttribute('aria-expanded', String(ui.helpOpen));
    els.btnReview.setAttribute('aria-expanded', String(ui.drawerOpen));
    syncScrim();
    renderKeybar();
    if (ui.helpOpen && !wasOpen) {
      els.btnCloseHelp.focus();
    } else if (!ui.helpOpen && wasOpen && ui.lastFocusBeforeOverlay && ui.lastFocusBeforeOverlay.focus) {
      ui.lastFocusBeforeOverlay.focus();
      ui.lastFocusBeforeOverlay = null;
    }
  }

  function render(opts) {
    const st = ui.state;
    if (!st) return;
    const o = opts || {};

    const onInbox = st.screen === 'inbox';
    document.body.dataset.view = onInbox ? 'inbox' : ui.prTab;
    document.body.dataset.diffFocus = ui.diffFocus;

    els.viewBoot.hidden = true;
    syncDocumentTitle(st);
    renderTopbar(st);
    renderGoalBar(st);
    renderNotice(st);

    els.viewInbox.hidden = !onInbox;
    els.viewMap.hidden = onInbox || ui.prTab !== 'map';
    els.viewDiff.hidden = onInbox || ui.prTab !== 'diff';

    if (onInbox) {
      renderInbox();
    } else if (ui.prTab === 'map') {
      renderMap();
    } else {
      renderSidebar();
      if (!o.preserveCodePane) renderCodePane();
    }
    if (!o.preserveDrawerEdit) renderDrawer();
    els.helpPopover.hidden = !ui.helpOpen;
    els.btnHelp.setAttribute('aria-expanded', String(ui.helpOpen));
    els.btnReview.setAttribute('aria-expanded', String(ui.drawerOpen));
    syncScrim();
    renderKeybar();
  }

  // openAbout shows the PR's description, its conversation and the threads the
  // diff has no place for, to read only.
  async function openAbout() {
    const text = (s) => el('p', { class: 'about-text', text: s });
    const title = (s) => el('h3', { class: 'elsewhere-title', text: s });
    els.aboutBody.replaceChildren(text('Loading...'));
    els.about.showModal();
    try {
      const a = await api('/api/pr/about');
      els.aboutBody.replaceChildren(title('Description'), text(a.description || 'none'));
      if (ui.state && ui.state.is_commit) return;
      els.aboutBody.append(title('Conversation'));
      if (a.error) els.aboutBody.append(text('Could not read it: ' + a.error));
      if (a.omitted > 0) els.aboutBody.append(text(`${a.omitted} older not shown: read them on GitHub`));
      if (!a.error && a.remarks.length === 0) els.aboutBody.append(text('none'));
      for (const m of a.remarks) {
        els.aboutBody.append(el('div', { class: 'thread-comment' },
          el('span', { class: 'inline-card-author', text: ['@' + m.author, m.verdict, formatRelative(m.at)].filter(Boolean).join(' · ') }),
          m.body ? text(m.body) : null
        ));
      }
      if (a.threads.length > 0) els.aboutBody.append(title('Review threads on files outside the diff'));
      for (const t of a.threads) {
        const where = [t.line ? `${t.path}:${t.line}` : t.path, t.resolved && 'resolved', t.outdated && 'outdated'];
        els.aboutBody.append(el('div', { class: 'inline-card' },
          el('div', { class: 'inline-card-head' }, where.filter(Boolean).join(' · ')),
          ...t.comments.map((c) => el('div', { class: 'thread-comment' },
            el('span', { class: 'inline-card-author', text: '@' + c.author }), text(c.body)))
        ));
      }
    } catch (err) {
      els.aboutBody.replaceChildren(text(err.message));
    }
  }

  // approvalNotes lists what speaks against approving now.
  function approvalNotes(st) {
    const notes = (st.status || []).filter((f) => f.against).map((f) => f.text);
    if (st.parsing || Object.keys(st.changes || {}).length === 0) {
      notes.push('unread Changes not counted yet');
    } else if (st.unread > 0) {
      notes.push(`${st.unread} unread` + (st.noise_unread > 0 ? ` (${st.noise_unread} Noise)` : ''));
    }
    return notes;
  }

  function renderKeybar() {
    const st = ui.state;
    els.keybar.textContent = '';
    els.keybar.className = 'keybar';
    if (!st) return;

    if (ui.armedKey === 'g') {
      els.keybar.className = 'keybar is-armed';
      els.keybar.appendChild(el('span', { text: 'Press g again to Map with AI (Goal, Code Areas, Watch for notes, Change roles). Any other key cancels.' }));
      return;
    }
    if (ui.armedKey === 'Y') {
      els.keybar.className = 'keybar is-armed';
      const against = approvalNotes(st).map((n) => ' · ' + n).join('');
      els.keybar.appendChild(el('span', { text: `Press Y again to approve #${st.pr ? st.pr.number : ''} on GitHub (any other key cancels)${against}` }));
      return;
    }
    if (ui.armedKey === 'Escape' || ui.armedKey === 'x') {
      els.keybar.className = 'keybar is-armed';
      els.keybar.appendChild(el('span', { text: ui.armedKey === 'x'
        ? 'Press x again to delete the selected Draft Comment (any other key cancels)'
        : 'Press Escape again to throw away what you typed' }));
      return;
    }
    if (ui.armedKey === 'X') {
      els.keybar.className = 'keybar is-armed';
      els.keybar.appendChild(el('span', { text: 'Press X again to delete the Draft Comment at cursor (any other key cancels)' }));
      return;
    }

    const hint = (keys, label, primary) => el('span', { class: 'keybar-item' + (primary ? ' is-primary' : '') },
      el('span', { class: 'keybar-key', text: keys }),
      el('span', { text: label })
    );

    const hints = [];
    let modeLabel = '';

    if (ui.drawerOpen) {
      modeLabel = 'Pending Review';
      hints.push(
        hint('↑↓', 'select'),
        hint('e/Enter', 'edit', true),
        hint('x', 'delete'),
        hint('s', 'summary'),
        hint('Cmd+Enter', 'submit', true),
        hint('Esc', 'close')
      );
    } else if (st.screen === 'inbox') {
      modeLabel = ui.inboxTab === 'prs' ? 'Inbox · PRs' : 'Inbox · Commits';
      hints.push(
        hint('↑↓', 'select'),
        hint('Enter', 'open', true),
        hint('Tab', 'PRs / Commits'),
        hint('/', 'filter'),
        hint('T', 'colors'),
        hint('?', 'help')
      );
    } else if (ui.prTab === 'map') {
      modeLabel = 'Map';
      hints.push(
        hint('↑↓', 'Code Area'),
        hint('Enter/→', 'open', true),
        hint('Tab', 'Diff'),
        hint('n/N', 'unreviewed'),
        hint('>', 'thread'),
        canWriteOverview(st) ? hint('g g', 'Map with AI', true) : null,
        !st.is_commit ? hint('P', 'Review') : null,
        !st.is_commit && st.pr && !st.pr.viewer_did_author ? hint('Y Y', 'approve', true) : null,
        hint('?', 'help')
      );
    } else if (ui.diffFocus === 'code') {
      if (ui.visualAnchor !== null) {
        modeLabel = 'Diff · Visual Range';
        hints.push(
          hint('↑↓', 'extend range', true),
          hint('c', 'comment range', true),
          hint('S', 'suggest range'),
          hint('Esc', 'cancel range')
        );
      } else {
        modeLabel = `Diff · Code (${ui.diffMode})`;
        hints.push(
          hint('↑↓', 'line'),
          hint('←/Esc', 'tree'),
          !st.is_commit ? hint('c', 'comment', true) : null,
          !st.is_commit ? hint('S', 'suggest') : null,
          !st.is_commit ? hint('v', 'range') : null,
          !st.is_commit ? hint('r/R', 'thread') : null,
          hint('x', 'reviewed', true),
          hint('n/N', 'next'),
          hint('s', 'split'),
          hint('z', 'zoom'),
          hint('Tab', 'Map')
        );
      }
    } else {
      const onArea = ui.treeCursor && ui.treeCursor.kind === 'area';
      modeLabel = onArea ? 'Diff · Code Area' : 'Diff · Tree';
      hints.push(
        hint('↑↓', 'move'),
        hint('→/Enter', onArea ? 'expand / enter' : 'code', true),
        hint('←', onArea ? 'collapse' : 'parent area'),
        onArea ? null : hint('x', 'reviewed', true),
        hint('n/N', 'unreviewed', onArea),
        hint('>', 'thread'),
        hint('u', 'unreviewed only'),
        hint('z', 'zoom'),
        hint('[/]', 'area'),
        hint('Tab', 'Map'),
        canWriteOverview(st) ? hint('g g', 'Map with AI', true) : null,
        !st.is_commit ? hint('P', 'Review') : null
      );
    }

    const left = el('div', { class: 'keybar-hints' }, hints);
    els.keybar.append(left, el('span', { class: 'keybar-mode', text: modeLabel }));
  }

  function renderTopbar(st) {
    els.topbarMeta.textContent = '';
    els.topbarMeta.appendChild(el('span', { class: 'repo-crumb', text: st.repo || 'Local review' }));

    const onPR = st.screen === 'pr' && st.pr;
    const showMapCallout = isMapCalloutVisible(st);
    const showOverviewBtn = Boolean(onPR && st.llm_enabled && !st.overview_ready && !isOverviewOff(st) && !showMapCallout);

    els.btnInbox.hidden = !onPR;
    els.topbarPRNav.hidden = !onPR;
    els.btnToggleSidebar.hidden = !onPR || ui.prTab !== 'diff';
    els.btnAbout.hidden = !onPR;
    els.btnRefresh.hidden = !onPR || st.is_commit;
    els.btnOverview.hidden = !showOverviewBtn;
    els.btnReview.hidden = !onPR || st.is_commit;
    els.btnApprove.hidden = !onPR || st.is_commit;

    if (onPR) {
      const label = st.is_commit ? st.pr.head_ref : `#${st.pr.number}`;
      els.topbarMeta.appendChild(el('span', { class: 'pr-title-text', text: `${label} ${st.pr.title}`, title: st.pr.title }));
      if (!st.is_commit && st.pr.base_ref && st.pr.head_ref) {
        els.topbarMeta.appendChild(el('span', {
          class: 'pr-branch',
          text: `${st.pr.base_ref} <- ${st.pr.head_ref}`,
          title: `Base ${st.pr.base_ref}, head ${st.pr.head_ref}`,
        }));
      }
      if (st.pr.author) {
        els.topbarMeta.appendChild(el('span', { class: 'pr-author', text: '@' + st.pr.author }));
      }
      els.topbarMeta.appendChild(el('span', { class: 'stat-pair' },
        el('span', { class: 'stat-add', text: `+${st.pr.additions}` }),
        el('span', { class: 'stat-del', text: `-${st.pr.deletions}` })
      ));

      els.tabMap.setAttribute('aria-selected', String(ui.prTab === 'map'));
      els.tabDiff.setAttribute('aria-selected', String(ui.prTab === 'diff'));

      const running = isOverviewRunning(st) || ui.startingOverview;
      const failed = isOverviewFailure(st);
      els.btnOverview.disabled = st.parsing || running;
      els.btnOverview.textContent = '';
      if (running) {
        els.btnOverview.className = 'btn btn-accent-soft btn-sm is-writing';
        els.btnOverview.title = 'Mapping...';
        els.btnOverview.append(el('span', { class: 'spinner' }), ' Mapping...');
      } else if (failed) {
        els.btnOverview.className = 'btn btn-danger btn-sm';
        els.btnOverview.title = 'Retry mapping Code Areas with AI (g g)';
        els.btnOverview.append('Retry Map with AI ', el('kbd', { class: 'btn-kbd', text: 'g g' }));
      } else {
        els.btnOverview.className = 'btn btn-accent-soft btn-sm';
        els.btnOverview.title = 'Group Changes by intent and add Goal, Area summaries, Watch for notes, and Change roles (g g)';
        els.btnOverview.append(sparkleIcon(), ' Map with AI ', el('kbd', { class: 'btn-kbd', text: 'g g' }));
      }

      els.draftBadge.textContent = String(st.draft_count || 0);
      els.draftBadge.className = 'badge-count' + (st.draft_count > 0 ? ' has-items' : '');

      const isAuthor = Boolean(st.pr.viewer_did_author);
      els.btnApprove.disabled = isAuthor || ui.approving;
      if (isAuthor) {
        els.btnApprove.title = 'GitHub does not let the author approve their own PR';
        els.btnApprove.textContent = 'Approve';
        els.btnApprove.className = 'btn btn-primary btn-sm';
      } else if (ui.armedKey === 'Y') {
        els.btnApprove.title = ['Click again or press Y to approve this PR on GitHub', ...approvalNotes(st)].join(' · ');
        els.btnApprove.textContent = 'Confirm Approve?';
        els.btnApprove.className = 'btn btn-confirm btn-sm';
      } else {
        els.btnApprove.title = st.draft_count > 0
          ? `Approve with ${st.draft_count} Draft Comment${st.draft_count === 1 ? '' : 's'} (Y Y)`
          : 'Approve this PR on GitHub (Y Y)';
        els.btnApprove.textContent = 'Approve';
        els.btnApprove.className = 'btn btn-primary btn-sm';
      }
    }
  }

  function syncGoalExpand() {
    if (!els.goalBar || els.goalBar.hidden || !els.goalText || !els.btnGoalExpand) return;
    const overflows = els.goalText.scrollHeight > els.goalText.clientHeight + 4;
    els.btnGoalExpand.hidden = !ui.goalExpanded && !overflows;
    els.btnGoalExpand.textContent = ui.goalExpanded ? 'Less' : 'More';
    els.btnGoalExpand.setAttribute('aria-expanded', String(ui.goalExpanded));
  }

  function scheduleSyncGoalExpand() {
    if (ui.goalExpandRaf) cancelAnimationFrame(ui.goalExpandRaf);
    ui.goalExpandRaf = requestAnimationFrame(() => {
      ui.goalExpandRaf = 0;
      syncGoalExpand();
    });
  }

  function renderGoalBar(st) {
    if (st.screen !== 'pr') {
      if (ui.goalExpandRaf) {
        cancelAnimationFrame(ui.goalExpandRaf);
        ui.goalExpandRaf = 0;
      }
      ui.renderedGoal = null;
      els.goalBar.hidden = true;
      els.goalBar.classList.remove('is-writing');
      return;
    }
    const running = isOverviewRunning(st) || ui.startingOverview;
    const wasHidden = els.goalBar.hidden;
    els.goalBar.hidden = false;
    els.goalBar.classList.toggle('is-writing', running);
    const nextGoalKey = st.goal ? `g:${st.goal}` : `t:${st.pr ? st.pr.title : ''}`;
    const goalChanged = ui.renderedGoal !== nextGoalKey;
    if (goalChanged) {
      els.goalText.textContent = '';
      els.goalText.appendChild(st.goal ? renderRich(st.goal) : document.createTextNode(st.pr ? st.pr.title : ''));
      ui.renderedGoal = nextGoalKey;
    }
    const prevExpanded = els.goalText.classList.contains('is-expanded');
    els.goalText.classList.toggle('is-expanded', ui.goalExpanded);

    if (goalChanged || prevExpanded !== ui.goalExpanded || wasHidden) {
      scheduleSyncGoalExpand();
    }

    els.goalStatus.textContent = '';
    els.goalStatus.className = 'goal-status' + (running ? ' is-writing' : '');
    if (st.parsing) {
      els.goalStatus.append(el('span', { class: 'spinner' }), ' Parsing symbols...');
    } else if (running) {
      els.goalStatus.append(el('span', { class: 'spinner' }), ' ' + (st.overview_status || 'Mapping Goal, Code Areas, and Change roles...'));
    } else if (st.overview_ready) {
      els.goalStatus.appendChild(el('span', { class: 'pill pill-accent' }, sparkleIcon(), ' AI-mapped'));
    } else if (isOverviewOff(st)) {
      els.goalStatus.appendChild(el('span', { class: 'pill', text: 'AI off', title: st.overview_status }));
    } else if (st.overview_ask) {
      els.goalStatus.appendChild(el('span', { class: 'pill', text: 'File-grouped' }));
    } else if (st.overview_status && !isOverviewFailure(st)) {
      els.goalStatus.appendChild(el('span', { class: 'pill pill-mono', text: st.overview_status }));
    }
    if (st.making_worktree) {
      els.goalStatus.appendChild(el('span', { class: 'pill', text: 'making the worktree...', title: 'You can read and review now. The model waits for it.' }));
    } else if (st.worktree_error) {
      els.goalStatus.appendChild(el('span', { class: 'pill pill-warn', text: 'no worktree', title: 'r3 could not make it, so the model cannot run. Refresh tries again: ' + st.worktree_error }));
    }
    for (const f of (st.status || [])) {
      els.goalStatus.appendChild(el('span', { class: 'pill' + (f.against ? ' pill-risk' : ''), text: f.text }));
    }
    if (!st.parsing && !running && ui.prTab === 'map' && st.progress && st.progress.total > 0) {
      els.goalStatus.appendChild(renderProgress(st.progress.done, st.progress.total));
    }
  }

  function renderNotice(st) {
    let text = '';
    let isErr = false;
    let key = '';
    if (ui.sseDisconnected) {
      text = 'Live updates disconnected. Reconnecting to local server...';
      isErr = false;
      key = 'sse';
    } else if (st.screen === 'pr' && st.error) {
      text = st.error;
      isErr = true;
      key = 'err:' + st.error;
    } else if (st.screen === 'pr' && isOverviewFailure(st)) {
      text = st.overview_status;
      isErr = true;
      key = 'ovf:' + st.overview_status;
    } else if (st.screen === 'pr' && st.overview_notice) {
      text = st.overview_notice;
      isErr = false;
      key = 'ovn:' + st.overview_notice;
    }
    if (!text || (key !== 'sse' && ui.noticeDismissedKey === key)) {
      els.noticeBar.hidden = true;
      return;
    }
    els.noticeText.textContent = text;
    els.noticeBar.className = 'notice-bar' + (isErr ? ' is-error' : '');
    els.noticeBar.setAttribute('role', isErr ? 'alert' : 'status');
    els.btnDismissNotice.hidden = key === 'sse';
    els.noticeBar.dataset.noticeKey = key;
    els.noticeBar.hidden = false;
  }

  async function openPRTarget(target, fromForm) {
    const clean = String(target || '').trim();
    if (!clean || ui.openingTarget) return;
    ui.openingTarget = clean;
    ui.openError = '';
    renderInbox();
    try {
      const next = await api('/api/open', { method: 'POST', body: { target: clean } });
      if (applyState(next) === null) return;
      ui.openTargetValue = '';
      ui.prTab = 'map';
      initPRTree(next);
      render();
      if (next.screen === 'pr') loadDraft();
    } catch (err) {
      if (fromForm) {
        ui.openError = err.message;
      } else {
        showToast(err.message, 'error');
      }
      renderInbox();
    } finally {
      ui.openingTarget = '';
      if (ui.state && ui.state.screen === 'inbox') renderInbox();
    }
  }

  function renderInbox() {
    els.viewInbox.textContent = '';
    const inner = el('div', { class: 'inbox-inner' });

    const errorId = 'open-target-error';
    const targetInput = el('input', {
      type: 'text',
      class: 'input',
      id: 'open-target-input',
      value: ui.openTargetValue,
      placeholder: 'Paste a GitHub PR URL or owner/repo#123...',
      'aria-describedby': ui.openError ? errorId : null,
      'aria-invalid': ui.openError ? 'true' : null,
      disabled: Boolean(ui.openingTarget),
      oninput: (ev) => {
        ui.openTargetValue = ev.target.value;
      },
    });
    const openBtn = el('button', {
      type: 'submit',
      class: 'btn btn-primary',
      disabled: Boolean(ui.openingTarget),
    }, ui.openingTarget ? [el('span', { class: 'spinner' }), 'Opening...'] : 'Open');

    const openForm = el('form', {
      class: 'open-form',
      onsubmit: (ev) => {
        ev.preventDefault();
        openPRTarget(targetInput.value, true);
      },
    }, targetInput, openBtn);

    inner.appendChild(el('div', { class: 'open-bar' },
      el('h1', { class: 'open-heading', text: ui.state && ui.state.repo ? `${ui.state.repo} Inbox` : 'Open a pull request' }),
      el('label', {
        class: 'open-sub',
        for: 'open-target-input',
        text: ui.state && ui.state.repo
          ? 'Pick an open PR or local commit below, or paste any GitHub PR URL to review without cloning.'
          : 'r3 runs outside a clone, so these are the PRs of every repository. Pick one, or paste any GitHub PR URL or owner/repo#N.',
      }),
      openForm,
      ui.openError ? el('div', { class: 'open-error', id: errorId, role: 'alert', text: ui.openError }) : null
    ));

    const data = ui.inboxData;
    if (!data) {
      inner.appendChild(el('div', { class: 'boot-inner' },
        el('div', { class: 'skeleton skeleton-row' }),
        el('div', { class: 'skeleton skeleton-row' }),
        el('div', { class: 'skeleton skeleton-row' }),
        el('div', { class: 'skeleton skeleton-row' })
      ));
      els.viewInbox.appendChild(inner);
      return;
    }

    const listWrap = el('div', { id: 'inbox-list-panel', role: 'tabpanel' });

    const filterInput = el('input', {
      type: 'search',
      id: 'inbox-filter',
      class: 'input input-sm inbox-filter',
      value: ui.inboxFilter,
      placeholder: 'Filter PRs or commits (/)',
      'aria-label': 'Filter Inbox',
      oninput: (ev) => {
        ui.inboxFilter = ev.target.value;
        ui.inboxSelectedIdx = 0;
        renderInboxListOnly(listWrap);
      },
    });

    const tabs = el('div', { class: 'segmented', role: 'tablist', 'aria-label': 'Inbox source' },
      el('button', {
        type: 'button',
        role: 'tab',
        class: 'seg-btn',
        'aria-selected': String(ui.inboxTab === 'prs'),
        'aria-controls': 'inbox-list-panel',
        onclick: () => { ui.inboxTab = 'prs'; ui.inboxSelectedIdx = 0; renderInbox(); renderKeybar(); },
      }, 'Pull Requests'),
      !data.bare ? el('button', {
        type: 'button',
        role: 'tab',
        class: 'seg-btn',
        'aria-selected': String(ui.inboxTab === 'commits'),
        'aria-controls': 'inbox-list-panel',
        onclick: () => { ui.inboxTab = 'commits'; ui.inboxSelectedIdx = 0; renderInbox(); renderKeybar(); },
      }, 'Commits') : null
    );

    const refreshInboxBtn = el('button', {
      type: 'button',
      class: 'btn btn-flat btn-sm',
      disabled: ui.inboxLoading,
      onclick: () => fetchInbox(),
    }, ui.inboxLoading ? [el('span', { class: 'spinner' }), 'Reloading...'] : 'Reload');

    inner.appendChild(el('div', { class: 'inbox-toolbar' },
      tabs,
      el('div', { class: 'inline-actions' }, filterInput, refreshInboxBtn)
    ));

    if (data.error && ui.inboxTab === 'prs') {
      inner.appendChild(el('div', { class: 'drawer-error', role: 'alert', text: data.error }));
    }

    inner.appendChild(listWrap);
    renderInboxListOnly(listWrap);
    els.viewInbox.appendChild(inner);
  }

  function renderInboxListOnly(container) {
    container.textContent = '';
    const data = ui.inboxData;
    const q = ui.inboxFilter.trim();
    let flatIdx = 0;

    if (ui.inboxTab === 'commits' && !data.bare) {
      const commits = (data.commits || []).filter((c) => !q || fuzzyMatch(q, `${c.short_sha} ${c.subject} @${c.author}`));
      if (commits.length === 0) {
        container.appendChild(el('div', { class: 'empty-state' },
          el('h2', { class: 'empty-title', text: 'No matching commits' }),
          el('p', { class: 'empty-body', text: 'Clear the filter or paste a commit SHA above.' }),
          q ? el('button', { type: 'button', class: 'btn btn-secondary btn-sm', onclick: () => { ui.inboxFilter = ''; renderInbox(); } }, 'Clear filter') : null
        ));
        return;
      }
      ui.inboxSelectedIdx = Math.min(Math.max(0, ui.inboxSelectedIdx), commits.length - 1);
      const list = el('div', { class: 'inbox-list' });
      for (const c of commits) {
        const idx = flatIdx++;
        const busy = ui.openingTarget === c.sha;
        list.appendChild(el('button', {
          type: 'button',
          class: 'inbox-row' + (ui.inboxSelectedIdx === idx ? ' is-selected' : ''),
          'data-inbox-target': c.sha,
          disabled: Boolean(ui.openingTarget),
          onclick: () => openPRTarget(c.sha, false),
        },
        el('div', { class: 'inbox-row-main' },
          el('div', { class: 'inbox-row-top' },
            el('span', { class: 'inbox-num', text: c.short_sha }),
            el('span', { class: 'inbox-title', text: c.subject }),
            c.merge ? el('span', { class: 'pill', text: 'merge' }) : null
          ),
          el('div', { class: 'inbox-row-meta' },
            el('span', { text: c.author }),
            el('span', { text: formatRelative(c.date) })
          )
        ),
        busy ? el('span', { class: 'spinner' }) : null));
      }
      container.appendChild(list);
      return;
    }

    let totalItems = 0;
    const filteredSections = [];
    for (const sec of (data.sections || [])) {
      const items = (sec.items || []).filter((it) => !q || fuzzyMatch(q, `${it.repo}#${it.number} ${it.title} @${it.author} ${it.status} ${it.is_bot ? 'bot' : ''}`));
      if (items.length === 0) continue;
      totalItems += items.length;
      filteredSections.push({ sec, items });
    }
    if (totalItems > 0) {
      ui.inboxSelectedIdx = Math.min(Math.max(0, ui.inboxSelectedIdx), totalItems - 1);
    }

    for (const { sec, items } of filteredSections) {
      const list = el('div', { class: 'inbox-list' });
      for (const it of items) {
        const idx = flatIdx++;
        const targetStr = it.repo ? `${it.repo}#${it.number}` : String(it.number);
        const busy = ui.openingTarget === targetStr;
        const statusPill = it.status ? el('span', {
          class: 'pill ' + (it.status === 'approved' ? 'pill-add' : it.status === 'changes req' ? 'pill-risk' : it.status === 'draft' ? '' : 'pill-info'),
          text: it.status,
        }) : null;

        list.appendChild(el('button', {
          type: 'button',
          class: 'inbox-row' + (ui.inboxSelectedIdx === idx ? ' is-selected' : ''),
          'data-inbox-target': targetStr,
          disabled: Boolean(ui.openingTarget),
          onclick: () => openPRTarget(targetStr, false),
        },
        el('div', { class: 'inbox-row-main' },
          el('div', { class: 'inbox-row-top' },
            el('span', { class: 'inbox-num', text: `${it.repo}#${it.number}` }),
            el('span', { class: 'inbox-title', text: it.title }),
            statusPill,
            it.is_bot ? el('span', { class: 'pill', text: 'bot' }) : null
          ),
          el('div', { class: 'inbox-row-meta' },
            el('span', { text: '@' + it.author }),
            el('span', { text: formatRelative(it.created) })
          )
        ),
        el('div', { class: 'inbox-row-right' },
          busy ? el('span', { class: 'spinner' }) : null,
          it.progress ? renderProgress(it.progress.done, it.progress.total) : null,
          el('span', { class: 'stat-pair' },
            el('span', { class: 'stat-add', text: '+' + it.additions }),
            el('span', { class: 'stat-del', text: '-' + it.deletions })
          )
        )));
      }
      container.appendChild(el('div', { class: 'inbox-section' },
        el('div', { class: 'inbox-section-head' + (sec.highlight ? ' is-highlight' : '') },
          el('span', { text: sec.title }),
          el('span', { class: 'pill pill-mono', text: String(items.length) })
        ),
        list
      ));
    }

    if (totalItems === 0) {
      container.appendChild(el('div', { class: 'empty-state' },
        el('h2', { class: 'empty-title', text: q ? 'No matching pull requests' : 'No open pull requests' }),
        el('p', {
          class: 'empty-body',
          text: q
            ? 'Clear the filter to see all open pull requests in this repository.'
            : 'Paste any GitHub PR URL or owner/repo#N above to review another repository.',
        }),
        q ? el('button', { type: 'button', class: 'btn btn-secondary btn-sm', onclick: () => { ui.inboxFilter = ''; renderInbox(); } }, 'Clear filter') : null
      ));
    }
  }

  function stepInbox(delta) {
    const rows = Array.from(els.viewInbox.querySelectorAll('.inbox-row'));
    if (rows.length === 0) return;
    ui.inboxSelectedIdx = Math.min(rows.length - 1, Math.max(0, ui.inboxSelectedIdx + delta));
    rows.forEach((row, i) => row.classList.toggle('is-selected', i === ui.inboxSelectedIdx));
    rows[ui.inboxSelectedIdx].scrollIntoView({ block: 'nearest' });
  }

  function areaDelta(area, st) {
    let add = 0;
    let del = 0;
    let openThreads = 0;
    for (const id of (area.change_ids || [])) {
      const c = st.changes && st.changes[id];
      if (!c) continue;
      add += c.add || 0;
      del += c.del || 0;
      if (c.unresolved_count > 0) openThreads += c.unresolved_count;
    }
    return { add, del, openThreads };
  }

  function edgesByAreaMap(st) {
    const map = new Map();
    for (const e of (st.graph || [])) {
      if (!map.has(e.from)) map.set(e.from, []);
      map.get(e.from).push({ dir: 'out', edge: e });
      if (!map.has(e.to)) map.set(e.to, []);
      map.get(e.to).push({ dir: 'in', edge: e });
    }
    return map;
  }

  function buildAreaEdgeChips(links, st, className, maxShown, stopPropagation, labelText) {
    const chips = el('div', { class: className });
    if (labelText) {
      chips.appendChild(el('span', { class: 'area-chips-label', text: labelText }));
    }
    const shown = links.slice(0, maxShown);
    for (const item of shown) {
      const otherIdx = item.dir === 'out' ? item.edge.to : item.edge.from;
      const otherArea = ui.areaByIdx.get(otherIdx);
      if (!otherArea) continue;
      const arrow = item.dir === 'out' ? '→' : '←';
      const txt = `${arrow} ${item.edge.kind} ${otherArea.title} (${item.edge.count})`;
      chips.appendChild(el('button', {
        type: 'button',
        class: 'chip-link' + (item.edge.semantic ? ' is-semantic' : ''),
        title: item.edge.label || txt,
        onclick: (ev) => {
          if (stopPropagation) ev.stopPropagation();
          openAreaInDiff(otherArea.index);
        },
      }, txt));
    }
    if (links.length > shown.length) {
      chips.appendChild(el('span', { class: 'pill pill-mono', text: `+${links.length - shown.length} more` }));
    }
    return chips;
  }

  function renderMap() {
    els.viewMap.textContent = '';
    const st = ui.state;
    const inner = el('div', { class: 'map-inner' });

    if (!st.areas || st.areas.length === 0) {
      if (st.parsing) {
        inner.appendChild(el('div', { class: 'map-header' },
          el('div', { class: 'map-header-left' },
            el('h1', { class: 'map-title', text: 'Analyzing pull request...' }),
            el('p', { class: 'map-subtitle', text: 'Extracting symbols, Signals, and Code Areas.' })
          )
        ));
        inner.appendChild(el('div', { class: 'boot-inner' },
          el('div', { class: 'skeleton skeleton-row' }),
          el('div', { class: 'skeleton skeleton-row' }),
          el('div', { class: 'skeleton skeleton-row' })
        ));
      } else {
        inner.appendChild(el('div', { class: 'empty-state' },
          el('h2', { class: 'empty-title', text: 'No Changes in this pull request' }),
          el('p', { class: 'empty-body', text: 'There are no modified files or hunks to review.' })
        ));
      }
      els.viewMap.appendChild(inner);
      return;
    }

    const nonNoise = st.areas.filter((a) => !a.noise);
    const noiseAreas = st.areas.filter((a) => a.noise);
    if (nonNoise.length > 0) {
      ui.mapSelectedIdx = Math.min(Math.max(0, ui.mapSelectedIdx), nonNoise.length - 1);
    }

    const headerMeta = [];
    if (st.pr && st.pr.files > 0) {
      headerMeta.push(`${st.pr.files} file${st.pr.files === 1 ? '' : 's'}`);
    }
    if (st.progress && st.progress.total > 0) {
      headerMeta.push(`${st.progress.done}/${st.progress.total} Reviewed`);
    }
    if (st.noise_unread > 0) headerMeta.push(`${st.noise_unread} Noise unread`);
    if (st.unresolved_count > 0) {
      headerMeta.push(`${st.unresolved_count} unresolved thread${st.unresolved_count === 1 ? '' : 's'}`);
    } else if (st.threads_count > 0) {
      headerMeta.push(`${st.threads_count} thread${st.threads_count === 1 ? '' : 's'}`);
    }

    const hasUnreviewed = st.progress && st.progress.done < st.progress.total;
    const startBtn = el('button', {
      type: 'button',
      class: 'btn btn-primary btn-sm',
      onclick: () => {
        if (hasUnreviewed && !st.parsing) {
          stepUnreviewed(1, true);
        } else {
          const first = firstVisibleChangeId(st);
          if (first) jumpToChange(areaOfChange(first), first, 'tree');
        }
      },
    }, !hasUnreviewed && !st.parsing ? 'Open first Change' : hasUnreviewed && st.progress.done > 0 ? 'Next unreviewed' : 'Start reviewing');

    inner.appendChild(el('div', { class: 'map-header' },
      el('div', { class: 'map-header-left' },
        el('h1', { class: 'map-title', text: `${nonNoise.length} Code Area${nonNoise.length === 1 ? '' : 's'}` }),
        el('p', { class: 'map-subtitle', text: headerMeta.join(' · ') })
      ),
      el('div', { class: 'map-header-actions' }, startBtn)
    ));

    if (isMapCalloutVisible(st)) {
      const running = isOverviewRunning(st) || ui.startingOverview;
      const failed = isOverviewFailure(st) && !running;
      inner.appendChild(el('div', { class: 'overview-callout' + (failed ? ' is-error' : '') },
        el('div', { class: 'overview-callout-main' },
          el('span', { class: 'overview-callout-icon', 'aria-hidden': 'true' },
            running ? el('span', { class: 'spinner' }) : sparkleIcon()
          ),
          el('div', { class: 'overview-callout-copy' },
            el('span', {
              class: 'overview-callout-title',
              text: running ? 'Mapping...' : failed ? 'Overview failed' : 'Group Code Areas by intent',
            }),
            el('span', {
              class: 'overview-callout-sub',
              text: running
                ? (st.overview_status || 'Mapping Goal, Code Areas, and Change roles...')
                : failed
                  ? st.overview_status
                  : 'Currently grouped by file and symbol. Map with AI for Goal, Area summaries, Watch for notes, and Change roles.',
            })
          )
        ),
        el('button', {
          type: 'button',
          class: failed ? 'btn btn-danger btn-sm' : 'btn btn-accent-surface btn-sm' + (running ? ' is-writing' : ''),
          disabled: running,
          title: failed
            ? 'Retry mapping Code Areas with AI (g g)'
            : 'Group Changes by intent and add Goal, Area summaries, Watch for notes, and Change roles (g g)',
          onclick: () => triggerOverview(),
        }, running
          ? [el('span', { class: 'spinner' }), ' Mapping...']
          : failed
            ? ['Retry Map with AI ', el('kbd', { class: 'btn-kbd', text: 'g g' })]
            : [sparkleIcon(), ' Map with AI ', el('kbd', { class: 'btn-kbd', text: 'g g' })])
      ));
    }

    const edgesByArea = edgesByAreaMap(st);
    const areaList = el('div', { class: 'area-list' });
    nonNoise.forEach((area, displayIdx) => {
      areaList.appendChild(buildAreaRow(area, displayIdx + 1, edgesByArea.get(area.index) || [], st, displayIdx === ui.mapSelectedIdx, displayIdx));
    });
    inner.appendChild(areaList);

    if (noiseAreas.length > 0) {
      const noiseCount = noiseAreas.reduce((sum, a) => sum + a.change_ids.length, 0);
      const details = el('details', { class: 'noise-details' },
        el('summary', { text: `Noise (${noiseCount} Change${noiseCount === 1 ? '' : 's'} set aside)` })
      );
      const noiseList = el('div', { class: 'area-list' });
      for (const area of noiseAreas) {
        noiseList.appendChild(buildAreaRow(area, 'N', [], st, false, -1));
      }
      details.appendChild(noiseList);
      inner.appendChild(details);
    }

    els.viewMap.appendChild(inner);
  }

  function buildAreaRow(area, numLabel, links, st, isSelected, mapIdx) {
    const delta = areaDelta(area, st);
    const doneAll = !area.noise && area.total > 0 && area.done === area.total;
    const areaState = doneAll
      ? 'done'
      : area.noise
        ? 'noise'
        : 'default';
    const openArea = () => {
      if (mapIdx >= 0) ui.mapSelectedIdx = mapIdx;
      openAreaInDiff(area.index);
    };
    const row = el('div', {
      class: 'area-row' + (isSelected ? ' is-selected' : ''),
      'data-area-state': areaState,
      'data-map-idx': mapIdx >= 0 ? String(mapIdx) : null,
      onclick: (ev) => {
        if (ev.target && ev.target.closest('button')) return;
        openArea();
      },
    },
      el('div', { class: 'area-row-head' },
        el('button', {
          type: 'button',
          class: 'area-title-btn',
          onclick: openArea,
        },
        el('span', { class: 'area-index', text: doneAll ? '✓' : String(numLabel) }),
        el('span', { class: 'area-name', text: area.title })
        ),
        el('div', { class: 'area-meta' },
          area.risky ? el('span', { class: 'pill pill-risk', text: 'risk' }) : null,
          area.raised_signals > 0 ? el('span', { class: 'pill pill-warn pill-mono', text: `▲${area.raised_signals} over` }) : null,
          delta.openThreads > 0 ? el('span', {
            class: 'pill pill-info pill-mono',
            text: `${delta.openThreads} open`,
            title: `${delta.openThreads} unresolved thread${delta.openThreads === 1 ? '' : 's'}`,
          }) : null,
          (delta.add > 0 || delta.del > 0) ? el('span', { class: 'stat-pair' },
            el('span', { class: 'stat-add', text: '+' + delta.add }),
            el('span', { class: 'stat-del', text: '-' + delta.del })
          ) : null,
          !area.noise && !st.parsing && area.total > 0
            ? renderProgress(area.done, area.total)
            : el('span', { class: 'pill pill-mono', text: `${area.change_ids.length} change${area.change_ids.length === 1 ? '' : 's'}` }),
          el('span', { class: 'area-open-cue', 'aria-hidden': 'true', text: 'Open →' })
        )
      ),
      area.summary ? el('div', { class: 'area-row-body' },
        el('p', { class: 'area-summary' }, renderRich(area.summary))
      ) : null,
      area.why ? el('p', { class: 'area-why' },
        el('span', { class: 'area-why-label', text: '⚑ Watch for' }),
        el('span', { class: 'area-why-text' }, renderRich(area.why))
      ) : null
    );

    if (links.length > 0) {
      row.appendChild(buildAreaEdgeChips(links, st, 'area-chips', 8, true, 'Connects'));
    }
    return row;
  }

  function stepMapArea(delta) {
    const st = ui.state;
    if (!st || !st.areas) return;
    const nonNoise = st.areas.filter((a) => !a.noise);
    if (nonNoise.length === 0) return;
    const nextIdx = Math.min(nonNoise.length - 1, Math.max(0, ui.mapSelectedIdx + delta));
    if (nextIdx === ui.mapSelectedIdx) {
      const cur = els.viewMap.querySelector(`[data-map-idx="${nextIdx}"]`);
      if (cur) cur.scrollIntoView({ block: 'nearest' });
      return;
    }
    const prev = els.viewMap.querySelector(`[data-map-idx="${ui.mapSelectedIdx}"]`);
    if (prev) prev.classList.remove('is-selected');
    ui.mapSelectedIdx = nextIdx;
    const sel = els.viewMap.querySelector(`[data-map-idx="${ui.mapSelectedIdx}"]`);
    if (sel) {
      sel.classList.add('is-selected');
      sel.scrollIntoView({ block: 'nearest' });
    }
  }

  function openAreaInDiff(areaIdx) {
    const st = ui.state;
    if (!st) return;
    const area = (st.areas || []).find((a) => a.index === areaIdx);
    if (!area) return;
    clearArmedKey();
    if (ui.sidebarCollapsed) setSidebarCollapsed(false);
    ui.prTab = 'diff';
    ui.diffFocus = 'tree';
    document.body.dataset.diffFocus = 'tree';
    ui.openAreas.add(areaIdx);
    ui.treeCursor = { kind: 'area', areaIdx };
    if (area.change_ids && area.change_ids.length > 0) {
      ui.activeChangeId = area.change_ids[0];
    }
    render();
    scrollSidebarToCursor();
  }

  function stepAreaHeader(delta) {
    const areaRows = visibleTreeRows().filter((r) => r.kind === 'area');
    if (areaRows.length === 0) return;
    const curAreaIdx = ui.treeCursor ? ui.treeCursor.areaIdx : -1;
    let pos = areaRows.findIndex((r) => r.areaIdx === curAreaIdx);
    if (pos < 0) pos = delta > 0 ? 0 : areaRows.length - 1;
    else pos = (pos + delta + areaRows.length) % areaRows.length;
    const target = areaRows[pos];
    clearArmedKey();
    ui.visualAnchor = null;
    ui.openAreas.add(target.areaIdx);
    ui.treeCursor = { kind: 'area', areaIdx: target.areaIdx };
    ui.diffFocus = 'tree';
    document.body.dataset.diffFocus = 'tree';
    render();
    const grp = els.sidebarTree.querySelector(`.tree-group[data-group-area-idx="${target.areaIdx}"]`);
    if (grp) grp.scrollIntoView({ block: 'start' });
  }

  function jumpToChange(areaIdx, changeId, focusMode) {
    if (keepsWords()) return;
    clearArmedKey();
    ui.prTab = 'diff';
    ui.diffFocus = focusMode || 'tree';
    if (areaIdx >= 0) ui.openAreas.add(areaIdx);
    if (changeId) {
      ui.activeChangeId = changeId;
      ui.treeCursor = { kind: 'change', areaIdx: areaIdx >= 0 ? areaIdx : areaOfChange(changeId), changeId };
    }
    ui.inlineDraft = null;
    ui.inlineReply = null;
    ui.inlineReplyBody = '';
    ui.visualAnchor = null;
    render();
    scrollSidebarToCursor();
    if (ui.activeChangeId) loadChange(ui.activeChangeId, false);
  }

  function scrollSidebarToCursor() {
    if (!ui.treeCursor) return;
    const sel = ui.treeCursor.kind === 'area'
      ? els.sidebarTree.querySelector(`[data-area-idx="${ui.treeCursor.areaIdx}"]`)
      : els.sidebarTree.querySelector(`[data-change-id="${CSS.escape(ui.treeCursor.changeId)}"]`);
    if (sel) sel.scrollIntoView({ block: 'nearest' });
  }

  function renderSidebar() {
    const st = ui.state;
    els.diffFilter.value = ui.diffFilter;
    els.toggleUnreviewed.checked = ui.unreviewedOnly;
    els.sidebarFocusPill.textContent = ui.diffFocus === 'tree' ? 'Focused' : '← to focus';

    els.sidebarProgress.textContent = '';
    if (st.parsing) {
      els.sidebarProgress.textContent = 'Parsing...';
    } else if (st.progress && st.progress.total > 0) {
      els.sidebarProgress.appendChild(renderProgress(st.progress.done, st.progress.total));
    }
    if (!st.parsing && st.noise_unread > 0) {
      els.sidebarProgress.append(el('span', { text: `${st.noise_unread} Noise unread` }));
    }

    const running = isOverviewRunning(st) || ui.startingOverview;
    els.sidebarOverviewStrip.textContent = '';
    els.sidebarOverviewStrip.hidden = !running;
    if (running) {
      els.sidebarOverviewStrip.append(
        el('span', { class: 'spinner' }),
        el('span', { text: 'Mapping PR · re-grouping Code Areas...' })
      );
    }

    els.sidebarTree.textContent = '';
    const rows = visibleTreeRows();
    const areaRows = rows.filter((r) => r.kind === 'area');

    els.sidebarAreaRail.textContent = '';
    els.sidebarAreaRail.hidden = areaRows.length < 2;
    if (areaRows.length >= 2) {
      for (const r of areaRows) {
        const a = r.area;
        const isCurrent = Boolean(ui.treeCursor && ui.treeCursor.areaIdx === a.index);
        const isDone = !a.noise && a.total > 0 && a.done === a.total;
        const hasRisk = Boolean(a.risky);
        const tip = `${r.numLabel}. ${a.title} (${a.noise ? r.items.length : `${a.done}/${a.total}`})`
          + (a.risky ? ' · risk' : '')
          + (a.raised_signals > 0 ? ` · ▲${a.raised_signals} over` : '');
        els.sidebarAreaRail.appendChild(el('button', {
          type: 'button',
          class: 'area-rail-btn'
            + (isCurrent ? ' is-current' : '')
            + (isDone ? ' is-done' : '')
            + (hasRisk ? ' has-risk' : ''),
          title: tip,
          'aria-label': tip,
          'aria-current': isCurrent ? 'true' : null,
          onclick: (ev) => {
            clearArmedKey();
            if (ev.shiftKey) {
              ui.openAreas = new Set([a.index]);
            } else {
              ui.openAreas.add(a.index);
            }
            ui.treeCursor = { kind: 'area', areaIdx: a.index };
            ui.diffFocus = 'tree';
            document.body.dataset.diffFocus = 'tree';
            render();
            const grp = els.sidebarTree.querySelector(`.tree-group[data-group-area-idx="${a.index}"]`);
            if (grp) grp.scrollIntoView({ block: 'start' });
          },
        }, r.numLabel));
      }
    }

    const canBulkToggle = !ui.diffFilter.trim() && areaRows.length > 1;
    els.btnToggleAreas.hidden = !canBulkToggle;
    if (canBulkToggle) {
      const allOpen = areaRows.every((r) => ui.openAreas.has(r.areaIdx));
      els.btnToggleAreas.textContent = allOpen ? 'Collapse all' : 'Expand all';
    }
    if (rows.length === 0) {
      els.sidebarTree.appendChild(el('div', { class: 'empty-state is-compact' },
        el('p', {
          class: 'empty-body',
          text: ui.unreviewedOnly && !ui.diffFilter.trim() ? 'All Changes are marked Reviewed.' : 'No Changes match this filter.',
        }),
        el('button', {
          type: 'button',
          class: 'btn btn-secondary btn-xs',
          onclick: () => {
            ui.diffFilter = '';
            ui.unreviewedOnly = false;
            const prevId = ui.activeChangeId;
            reconcileTreeCursor(false);
            renderSidebar();
            if (ui.prTab === 'diff' && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId && ui.activeChangeId !== prevId) {
              loadChange(ui.activeChangeId, false);
            }
          },
        }, 'Clear filters')
      ));
      return;
    }

    let currentGroup = null;
    let currentList = null;

    for (const row of rows) {
      if (row.kind === 'area') {
        const a = row.area;
        const activeArea = ui.treeCursor && ui.treeCursor.kind === 'area' && ui.treeCursor.areaIdx === a.index;
        const currentParent = ui.treeCursor && ui.treeCursor.kind === 'change' && ui.treeCursor.areaIdx === a.index;
        const doneAll = !a.noise && a.total > 0 && a.done === a.total;
        currentGroup = el('div', {
          class: 'tree-group'
            + (row.open ? ' is-open' : '')
            + (a.noise ? ' is-noise' : '')
            + (activeArea ? ' is-cursor' : '')
            + (currentParent ? ' is-current-area' : ''),
          'data-group-area-idx': String(a.index),
        });
        const hasSub = a.risky || a.raised_signals > 0;
        const plainSummary = stripRichMarkup(a.summary);
        const pct = !a.noise && a.total > 0 ? Math.min(100, Math.round((a.done / a.total) * 100)) : 0;
        const barFill = pct > 0 ? el('span', { class: 'tree-area-bar-fill' }) : null;
        if (barFill) barFill.style.width = pct + '%';

        const areaBtn = el('button', {
          type: 'button',
          class: 'tree-area-btn',
          'data-area-idx': String(a.index),
          title: plainSummary || a.title,
          'aria-expanded': String(row.open),
          'aria-current': activeArea ? 'true' : null,
          onclick: () => {
            ui.diffFocus = 'tree';
            document.body.dataset.diffFocus = 'tree';
            if (activeArea) {
              if (ui.openAreas.has(a.index)) ui.openAreas.delete(a.index);
              else ui.openAreas.add(a.index);
            } else {
              ui.openAreas.add(a.index);
              ui.treeCursor = { kind: 'area', areaIdx: a.index };
            }
            render();
          },
        },
        el('span', { class: 'tree-area-top' },
          el('span', { class: 'tree-area-left' },
            el('span', { class: 'tree-area-idx', text: row.numLabel }),
            el('span', { class: 'tree-caret', text: row.open ? '▾' : '▸' }),
            el('span', { class: 'tree-area-title', text: a.title })
          ),
          el('span', { class: 'tree-area-badges' },
            el('span', {
              class: 'tree-area-count' + (doneAll ? ' is-done' : ''),
              text: a.noise ? String(row.items.length) : `${a.done}/${a.total}`,
            })
          )
        ),
        hasSub ? el('span', { class: 'tree-area-sub' },
          a.risky ? el('span', { class: 'pill pill-risk', text: 'risk' }) : null,
          a.raised_signals > 0 ? el('span', { class: 'pill pill-warn pill-mono', text: `▲${a.raised_signals} over` }) : null
        ) : null,
        barFill ? el('span', { class: 'tree-area-bar', 'aria-hidden': 'true' }, barFill) : null);

        currentGroup.appendChild(areaBtn);
        currentList = row.open ? el('div', { class: 'tree-change-list' }) : null;
        if (currentList) currentGroup.appendChild(currentList);
        els.sidebarTree.appendChild(currentGroup);
      } else if (currentList) {
        const c = row.change;
        const active = ui.treeCursor && ui.treeCursor.kind === 'change' && ui.treeCursor.changeId === c.id;
        const parts = splitPath(c.file || '');
        currentList.appendChild(el('button', {
          type: 'button',
          class: 'tree-change-btn' + (active ? ' is-active' : '') + (c.reviewed ? ' is-reviewed' : ''),
          'data-change-id': c.id,
          'aria-current': active ? 'true' : null,
          onclick: () => jumpToChange(row.areaIdx, c.id, 'tree'),
        },
        el('span', { class: 'tree-cursor-glyph', 'aria-hidden': 'true', text: active && ui.diffFocus === 'tree' ? '▶' : '' }),
        el('span', { class: 'tree-change-main' },
          el('span', { class: 'tree-change-sym', text: c.symbol || parts.base || c.file }),
          el('span', { class: 'tree-change-file', title: c.file },
            parts.dir ? el('span', { class: 'tree-file-dir', text: parts.dir }) : null,
            el('span', { class: 'tree-file-base', text: parts.base })
          )
        ),
        el('span', { class: 'tree-change-badges' },
          (c.add > 0 || c.del > 0) ? el('span', { class: 'tree-delta', text: `+${c.add}/-${c.del}` }) : null,
          c.risk ? el('span', { class: 'risk-dot', title: 'Risk: ' + c.risk },
            el('span', { class: 'sr-only', text: 'Risk: ' + c.risk })
          ) : null,
          c.raised_signals > 0 ? el('span', { class: 'pill pill-warn pill-mono', text: '▲' + c.raised_signals, title: `${c.raised_signals} raised Signal${c.raised_signals === 1 ? '' : 's'}` }) : null,
          c.threads_count > 0 ? el('span', {
            class: 'pill pill-mono ' + (c.unresolved_count > 0 ? 'pill-info' : ''),
            text: String(c.threads_count),
            title: `${c.threads_count} thread${c.threads_count === 1 ? '' : 's'} (${c.unresolved_count} unresolved)`,
          }) : null,
          c.reviewed ? el('span', { class: 'check-mark', text: '✓', title: 'Reviewed', 'aria-label': 'Reviewed' }) : changedMark(c)
        )));
      }
    }
  }

  // changedMark tags a Change that changed since it was Reviewed.
  function changedMark(c) {
    return c.changed ? el('span', { class: 'pill pill-warn', text: '↻', title: 'Changed since you reviewed it', 'aria-label': 'Changed since you reviewed it' }) : null;
  }

  function renderAreaOverview(area) {
    const st = ui.state;
    const delta = areaDelta(area, st);
    const links = edgesByAreaMap(st).get(area.index) || [];
    const numLabel = areaDisplayNum(area.index, st);
    const areaChanges = (area.change_ids || []).map((id) => st.changes[id]).filter(Boolean);
    const firstUnreviewed = areaChanges.find((c) => !c.reviewed);
    const primaryTarget = firstUnreviewed || areaChanges[0];

    const card = el('div', { class: 'area-overview-card' },
      el('div', { class: 'area-overview-top' },
        el('div', { class: 'area-overview-heading' },
          numLabel ? el('span', { class: 'area-index', text: numLabel }) : null,
          el('h2', { class: 'area-overview-title', text: area.title })
        ),
        el('div', { class: 'area-meta' },
          area.risky ? el('span', { class: 'pill pill-risk', text: 'risk' }) : null,
          area.raised_signals > 0 ? el('span', { class: 'pill pill-warn pill-mono', text: `▲${area.raised_signals} over` }) : null,
          el('span', { class: 'stat-pair' },
            el('span', { class: 'stat-add', text: '+' + delta.add }),
            el('span', { class: 'stat-del', text: '-' + delta.del })
          ),
          !area.noise && !st.parsing && area.total > 0 ? renderProgress(area.done, area.total) : null,
          primaryTarget ? el('button', {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            onclick: () => jumpToChange(area.index, primaryTarget.id, 'code'),
          }, !firstUnreviewed ? 'Open first Change →' : area.done > 0 ? 'Next unreviewed →' : 'Review Changes →') : null
        )
      ),
      area.summary ? el('p', { class: 'overview-summary' }, renderRich(area.summary)) : null,
      area.why ? el('p', { class: 'area-why' },
        el('span', { class: 'area-why-label', text: '⚑ Watch for' }),
        el('span', { class: 'area-why-text' }, renderRich(area.why))
      ) : null
    );

    if (links.length > 0) {
      card.appendChild(buildAreaEdgeChips(links, st, 'related-row', 10, false, 'Connects'));
    }

    const changeList = el('div', { class: 'overview-changes-list' });
    for (const id of (area.change_ids || [])) {
      const c = st.changes[id];
      if (!c) continue;
      changeList.appendChild(el('button', {
        type: 'button',
        class: 'overview-change-row' + (c.reviewed ? ' is-reviewed' : ''),
        onclick: () => jumpToChange(area.index, c.id, 'code'),
      },
      el('span', { class: 'overview-change-main' },
        el('span', { class: 'tree-change-sym', text: c.symbol || c.file }),
        el('span', { class: 'change-file', text: c.file }),
        c.role ? el('span', { class: 'change-role' }, renderRich(c.role)) : null
      ),
      el('span', { class: 'tree-change-badges' },
        c.risk ? el('span', { class: 'pill pill-risk', text: c.risk }) : null,
        c.raised_signals > 0 ? el('span', { class: 'pill pill-warn pill-mono', text: '▲' + c.raised_signals }) : null,
        el('span', { class: 'stat-pair' },
          el('span', { class: 'stat-add', text: '+' + c.add }),
          el('span', { class: 'stat-del', text: '-' + c.del })
        ),
        c.reviewed ? el('span', { class: 'check-mark', text: '✓' }) : changedMark(c)
      )));
    }

    els.codePane.appendChild(el('div', { class: 'area-overview' },
      el('div', { class: 'area-overview-inner' },
        card,
        el('div', { class: 'pane-title', text: `Changes (${(area.change_ids || []).length})` }),
        changeList
      )
    ));
  }

  function renderCodePane() {
    const prevScroll = els.codePane.querySelector('.diff-scroll');
    const prevChangeId = els.codePane.dataset.changeId || '';
    const prevScrollTop = prevScroll ? prevScroll.scrollTop : 0;
    const prevScrollLeft = prevScroll ? prevScroll.scrollLeft : 0;
    els.codePane.textContent = '';
    const st = ui.state;

    if (ui.treeCursor && ui.treeCursor.kind === 'area') {
      const area = ui.areaByIdx.get(ui.treeCursor.areaIdx);
      if (area) {
        delete els.codePane.dataset.changeId;
        ui.hasVisualRange = false;
        ui.prevRangeMin = -1;
        ui.prevRangeMax = -1;
        renderAreaOverview(area);
        return;
      }
    }

    const detail = ui.changeCache;

    if (!ui.activeChangeId) {
      delete els.codePane.dataset.changeId;
      ui.hasVisualRange = false;
      ui.prevRangeMin = -1;
      ui.prevRangeMax = -1;
      els.codePane.appendChild(el('div', { class: 'empty-state is-compact' },
        el('h2', { class: 'empty-title', text: 'Select a Change' }),
        el('p', { class: 'empty-body', text: 'Choose a Change from the sidebar to inspect its diff and Signals.' })
      ));
      return;
    }

    if (ui.changeError && (!detail || detail.id !== ui.activeChangeId)) {
      delete els.codePane.dataset.changeId;
      ui.hasVisualRange = false;
      ui.prevRangeMin = -1;
      ui.prevRangeMax = -1;
      els.codePane.appendChild(el('div', { class: 'empty-state is-compact' },
        el('h2', { class: 'empty-title', text: 'Failed to load Change diff' }),
        el('p', { class: 'empty-body', text: ui.changeError }),
        el('button', {
          type: 'button',
          class: 'btn btn-primary btn-sm',
          onclick: () => loadChange(ui.activeChangeId, false),
        }, 'Retry')
      ));
      return;
    }

    if (ui.changeLoading || !detail || detail.id !== ui.activeChangeId) {
      delete els.codePane.dataset.changeId;
      ui.hasVisualRange = false;
      ui.prevRangeMin = -1;
      ui.prevRangeMax = -1;
      const wrap = el('div', { class: 'diff-skeleton-wrap' });
      wrap.appendChild(el('div', { class: 'skeleton skeleton-title' }));
      for (let i = 0; i < 12; i++) {
        wrap.appendChild(el('div', { class: 'skeleton skeleton-code' }));
      }
      els.codePane.appendChild(wrap);
      return;
    }

    els.codePane.dataset.changeId = detail.id;
    const sameChange = prevScroll !== null && prevChangeId === detail.id;

    const revBtn = el('button', {
      type: 'button',
      class: 'btn btn-sm btn-reviewed' + (detail.reviewed ? ' is-active' : ''),
      'aria-pressed': String(Boolean(detail.reviewed)),
      disabled: st.parsing,
      title: st.parsing ? 'Waiting for symbols' : 'Toggle Reviewed (x)',
      onclick: () => toggleReviewed(detail.id, !detail.reviewed, revBtn),
    }, detail.reviewed ? '✓ Reviewed' : st.changes[detail.id] && st.changes[detail.id].changed ? '↻ Changed since you reviewed it · Mark Reviewed' : 'Mark Reviewed');

    const modeSwitch = el('div', { class: 'segmented', role: 'group', 'aria-label': 'Diff layout' },
      el('button', {
        type: 'button',
        class: 'seg-btn',
        'aria-pressed': String(ui.diffMode === 'unified'),
        onclick: () => setDiffMode('unified'),
      }, 'Unified'),
      el('button', {
        type: 'button',
        class: 'seg-btn',
        'aria-pressed': String(ui.diffMode === 'split'),
        onclick: () => setDiffMode('split'),
      }, 'Split')
    );

    const focusBadge = el('span', {
      id: 'code-focus-badge',
      class: 'pill ' + (ui.diffFocus === 'code' ? 'pill-accent' : ''),
      text: ui.diffFocus === 'code' ? 'Code' : '← tree',
    });

    const parentAreaIdx = areaOfChange(detail.id);
    const parentArea = ui.areaByIdx.get(parentAreaIdx);
    const parentAreaNum = parentArea ? areaDisplayNum(parentArea.index, st) : '';
    const parentDelta = parentArea ? areaDelta(parentArea, st) : null;
    const hasBrief = Boolean(parentArea && (parentArea.summary || parentArea.why));

    if (parentArea) {
      const hasWatch = Boolean(parentArea.why);
      const briefPreview = stripRichMarkup(parentArea.why || parentArea.summary);
      const briefTitle = hasWatch
        ? (briefPreview ? `Watch for: ${briefPreview}` : 'Toggle Watch for note')
        : (briefPreview ? `Area brief: ${briefPreview}` : 'Toggle Area brief');
      const briefLabel = hasWatch
        ? (ui.areaBriefOpen ? '⚑ Watch for ▴' : '⚑ Watch for ▾')
        : (ui.areaBriefOpen ? 'Area brief ▴' : 'Area brief ▾');
      const briefBtn = hasBrief ? el('button', {
        type: 'button',
        class: 'btn btn-xs area-brief-toggle' + (hasWatch ? ' has-watch' : ''),
        title: briefTitle,
        'aria-expanded': String(ui.areaBriefOpen),
        'aria-controls': 'area-brief-panel',
        onclick: () => {
          ui.areaBriefOpen = !ui.areaBriefOpen;
          const panel = document.getElementById('area-brief-panel');
          if (panel) panel.hidden = !ui.areaBriefOpen;
          briefBtn.setAttribute('aria-expanded', String(ui.areaBriefOpen));
          briefBtn.textContent = hasWatch
            ? (ui.areaBriefOpen ? '⚑ Watch for ▴' : '⚑ Watch for ▾')
            : (ui.areaBriefOpen ? 'Area brief ▴' : 'Area brief ▾');
        },
      }, briefLabel) : null;
      els.codePane.appendChild(el('div', { class: 'area-context-bar' },
        el('div', { class: 'area-context-left' },
          el('button', {
            type: 'button',
            class: 'area-context-btn',
            title: `Open Code Area overview: ${parentArea.title}`,
            onclick: () => openAreaInDiff(parentArea.index),
          },
          parentAreaNum ? el('span', { class: 'area-context-idx', text: parentAreaNum }) : null,
          el('span', { class: 'area-context-title', text: parentArea.title })),
          el('span', {
            class: 'area-context-count',
            text: !parentArea.noise && !st.parsing && parentArea.total > 0
              ? `${parentArea.done}/${parentArea.total}`
              : `${parentArea.change_ids.length} change${parentArea.change_ids.length === 1 ? '' : 's'}`,
          }),
          parentArea.risky ? el('span', { class: 'pill pill-risk', text: 'risk' }) : null,
          parentArea.raised_signals > 0 ? el('span', { class: 'pill pill-warn pill-mono', text: `▲${parentArea.raised_signals} over` }) : null,
          parentDelta && parentDelta.openThreads > 0 ? el('span', {
            class: 'pill pill-info pill-mono',
            text: `${parentDelta.openThreads} open`,
            title: `${parentDelta.openThreads} unresolved thread${parentDelta.openThreads === 1 ? '' : 's'}`,
          }) : null
        ),
        el('div', { class: 'area-context-right' },
          briefBtn,
          el('button', {
            type: 'button',
            class: 'btn btn-flat btn-xs area-context-step',
            title: 'Previous Code Area ([)',
            'aria-label': 'Previous Code Area',
            onclick: () => stepAreaHeader(-1),
          }, '‹'),
          el('button', {
            type: 'button',
            class: 'btn btn-flat btn-xs area-context-step',
            title: 'Next Code Area (])',
            'aria-label': 'Next Code Area',
            onclick: () => stepAreaHeader(1),
          }, '›'),
          focusBadge
        )
      ));

      if (hasBrief) {
        els.codePane.appendChild(el('div', { class: 'area-brief-panel', id: 'area-brief-panel', hidden: !ui.areaBriefOpen },
          parentArea.summary ? el('p', { class: 'area-brief-summary' }, renderRich(parentArea.summary)) : null,
          parentArea.why ? el('p', { class: 'area-why' },
            el('span', { class: 'area-why-label', text: '⚑ Watch for' }),
            el('span', { class: 'area-why-text' }, renderRich(parentArea.why))
          ) : null
        ));
      }
    }

    const header = el('div', { class: 'change-header' },
      el('div', { class: 'change-header-top' },
        el('div', { class: 'change-title-group' },
          el('h2', { class: 'change-symbol', text: detail.symbol || detail.file, title: detail.symbol || detail.file }),
          el('span', { class: 'change-file', text: detail.file, title: detail.file }),
          el('span', { class: 'stat-pair' },
            el('span', { class: 'stat-add', text: '+' + detail.add }),
            el('span', { class: 'stat-del', text: '-' + detail.del })
          ),
          detail.mode ? el('span', { class: 'pill', text: detail.mode }) : null,
          detail.risk ? el('span', { class: 'pill pill-risk', text: 'risk: ' + detail.risk }) : null,
          detail.noise ? el('span', { class: 'pill', text: detail.noise }) : null
        ),
        el('div', { class: 'change-actions' }, !parentArea ? focusBadge : null, modeSwitch, revBtn)
      ),
      detail.role ? el('p', { class: 'change-role' }, renderRich(detail.role)) : null
    );

    if (detail.signals && detail.signals.length > 0) {
      const sigRow = el('div', { class: 'signals-row' });
      for (const s of detail.signals) {
        const arrowText = s.before === 0 ? `${s.label} ${s.after}` : `${s.label} ${s.before}→${s.after}`;
        const fullText = s.over ? `${arrowText} (threshold ${s.threshold})` : arrowText;
        const tip = `${s.tool || s.metric}: threshold ${s.threshold}. ${s.how || ''} ${s.source || ''}`.trim();
        sigRow.appendChild(el('span', {
          class: 'pill pill-mono ' + (s.raised ? 'pill-warn' : ''),
          text: fullText,
          title: tip,
          'aria-label': `${fullText}. ${tip}`,
        }));
      }
      header.appendChild(sigRow);
    }

    const relIn = detail.related_in || [];
    const relOut = detail.related_out || [];
    if (relIn.length > 0 || relOut.length > 0) {
      const relRow = el('div', { class: 'related-row' });
      if (relIn.length > 0) {
        relRow.appendChild(el('span', { class: 'related-label', text: '← used by' }));
        for (const lk of relIn.slice(0, 5)) {
          relRow.appendChild(el('button', {
            type: 'button',
            class: 'chip-link is-semantic',
            title: `${lk.kind}: ${lk.file}`,
            onclick: () => jumpToChange(lk.area_index, lk.change_id, 'tree'),
          }, lk.symbol || lk.file));
        }
      }
      if (relOut.length > 0) {
        relRow.appendChild(el('span', { class: 'related-label', text: '→ uses' }));
        for (const lk of relOut.slice(0, 5)) {
          relRow.appendChild(el('button', {
            type: 'button',
            class: 'chip-link is-semantic',
            title: `${lk.kind}: ${lk.file}`,
            onclick: () => jumpToChange(lk.area_index, lk.change_id, 'tree'),
          }, lk.symbol || lk.file));
        }
      }
      header.appendChild(relRow);
    }

    els.codePane.appendChild(header);

    const scroll = el('div', { class: 'diff-scroll' });
    if (!detail.lines || detail.lines.length === 0) {
      ui.hasVisualRange = false;
      ui.prevRangeMin = -1;
      ui.prevRangeMax = -1;
      scroll.appendChild(el('div', { class: 'empty-state is-compact' },
        el('p', { class: 'empty-body', text: `No text diff lines (${detail.kind}${detail.mode ? ', ' + detail.mode : ''}).` })
      ));
      els.codePane.appendChild(scroll);
      return;
    }

    const draftsByLine = new Map();
    for (const d of (detail.drafts || [])) {
      if (!draftsByLine.has(d.line_index)) draftsByLine.set(d.line_index, []);
      draftsByLine.get(d.line_index).push(d);
    }
    const threadsByLine = new Map();
    const elsewhereThreads = [];
    for (const t of (detail.threads || [])) {
      if (t.line_index < 0) {
        elsewhereThreads.push(t);
      } else {
        if (!threadsByLine.has(t.line_index)) threadsByLine.set(t.line_index, []);
        threadsByLine.get(t.line_index).push(t);
      }
    }

    const rangeMin = ui.visualAnchor !== null ? Math.min(ui.visualAnchor, ui.codeLineCursor) : -1;
    const rangeMax = ui.visualAnchor !== null ? Math.max(ui.visualAnchor, ui.codeLineCursor) : -1;

    const table = el('table', { class: 'diff-table ' + (ui.diffMode === 'split' ? 'is-split' : 'is-unified') });
    const tbody = el('tbody');
    const colSpan = ui.diffMode === 'split' ? 9 : 6;

    if (ui.diffMode === 'unified') {
      detail.lines.forEach((line, rowIdx) => {
        const isCursor = ui.diffFocus === 'code' && rowIdx === ui.codeLineCursor;
        const inRange = ui.diffFocus === 'code' && rangeMin >= 0 && rowIdx >= rangeMin && rowIdx <= rangeMax;
        const kindCls = line.kind === '+' ? 'kind-add' : line.kind === '-' ? 'kind-del' : '';
        const signCls = line.kind === '+' ? 'is-add' : line.kind === '-' ? 'is-del' : '';
        const side = line.kind === '-' ? 'LEFT' : 'RIGHT';
        const lineNum = side === 'LEFT' ? line.old : line.new;
        const codeCell = el('td', { class: 'code-cell' });
        codeCell.innerHTML = line.html || ' ';

        tbody.appendChild(el('tr', {
          class: `diff-line-row ${kindCls}${isCursor ? ' is-cursor' : ''}${inRange ? ' is-in-range' : ''}`.trim(),
          'data-row-idx': String(rowIdx),
          onclick: (ev) => {
            if (ev.target && ev.target.closest('button')) return;
            setCodeCursor(rowIdx, false);
          },
        },
          el('td', { class: 'gutter-cursor', 'aria-hidden': 'true', text: isCursor ? '▸' : '' }),
          el('td', { class: 'gutter-num', text: line.old ? String(line.old) : '' }),
          el('td', { class: 'gutter-num', text: line.new ? String(line.new) : '' }),
          el('td', { class: 'gutter-act' },
            !st.is_commit && lineNum > 0 ? el('button', {
              type: 'button',
              class: 'add-comment-btn',
              title: 'Add Draft Comment (c)',
              'aria-label': `Add Draft Comment on line ${lineNum}`,
              onclick: () => openInlineComposer({ path: detail.file, side, line: lineNum, lineIndex: line.index, index: -1, body: '', suggestion: null }),
            }, '+') : null
          ),
          el('td', { class: `gutter-sign ${signCls}`.trim(), 'aria-hidden': 'true', text: line.kind === '+' || line.kind === '-' ? line.kind : ' ' }),
          codeCell
        ));

        appendAnnotations(tbody, colSpan, detail, line.index, draftsByLine.get(line.index), threadsByLine.get(line.index));
      });
    } else {
      (detail.split_rows || []).forEach((row, rowIdx) => {
        const isCursor = ui.diffFocus === 'code' && rowIdx === ui.codeLineCursor;
        const inRange = ui.diffFocus === 'code' && rangeMin >= 0 && rowIdx >= rangeMin && rowIdx <= rangeMax;
        const tr = el('tr', {
          class: `diff-line-row${isCursor ? ' is-cursor' : ''}${inRange ? ' is-in-range' : ''}`,
          'data-row-idx': String(rowIdx),
          onclick: (ev) => {
            if (ev.target && ev.target.closest('button')) return;
            const sideCell = ev.target && ev.target.closest('[data-side]');
            setCodeCursor(rowIdx, false, sideCell ? sideCell.dataset.side : undefined);
          },
        });
        const lineIndices = [];
        if (row.left) lineIndices.push(row.left.index);
        if (row.right && (!row.left || row.right.index !== row.left.index)) lineIndices.push(row.right.index);

        tr.appendChild(el('td', { class: 'gutter-cursor', 'aria-hidden': 'true', text: isCursor ? '▸' : '' }));
        appendSplitHalf(tr, row.left, detail.file, 'LEFT', st.is_commit, false);
        appendSplitHalf(tr, row.right, detail.file, 'RIGHT', st.is_commit, true);
        tbody.appendChild(tr);

        for (const li of lineIndices) {
          appendAnnotations(tbody, colSpan, detail, li, draftsByLine.get(li), threadsByLine.get(li));
        }
      });
    }

    const hasRenderedRange = ui.diffFocus === 'code' && rangeMin >= 0;
    ui.hasVisualRange = hasRenderedRange;
    ui.prevRangeMin = hasRenderedRange ? rangeMin : -1;
    ui.prevRangeMax = hasRenderedRange ? rangeMax : -1;

    table.appendChild(tbody);
    scroll.appendChild(table);

    if (elsewhereThreads.length > 0) {
      const box = el('div', { class: 'elsewhere-box' },
        el('h3', { class: 'elsewhere-title', text: 'Threads elsewhere in this file' })
      );
      for (const t of elsewhereThreads) {
        box.appendChild(buildThreadCard(t));
      }
      scroll.appendChild(box);
    }

    els.codePane.appendChild(scroll);
    if (sameChange) {
      scroll.scrollTop = prevScrollTop;
      scroll.scrollLeft = prevScrollLeft;
    }
  }

  function syncCodeCursorDom() {
    const prev = els.codePane.querySelector('tr.is-cursor');
    if (prev) {
      prev.classList.remove('is-cursor');
      const g = prev.querySelector('.gutter-cursor');
      if (g) g.textContent = '';
    }
    const next = els.codePane.querySelector(`tr[data-row-idx="${ui.codeLineCursor}"]`);
    if (next) {
      next.classList.add('is-cursor');
      const g = next.querySelector('.gutter-cursor');
      if (g) g.textContent = '▸';
    }
    if (ui.visualAnchor !== null) {
      const rangeMin = Math.min(ui.visualAnchor, ui.codeLineCursor);
      const rangeMax = Math.max(ui.visualAnchor, ui.codeLineCursor);
      if (!ui.hasVisualRange || ui.prevRangeMin !== rangeMin || ui.prevRangeMax !== rangeMax) {
        if (ui.hasVisualRange) {
          const lo = Math.min(ui.prevRangeMin, rangeMin);
          const hi = Math.max(ui.prevRangeMax, rangeMax);
          for (let r = lo; r <= hi; r++) {
            const tr = els.codePane.querySelector(`tr[data-row-idx="${r}"]`);
            if (tr) tr.classList.toggle('is-in-range', r >= rangeMin && r <= rangeMax);
          }
        } else {
          for (let r = rangeMin; r <= rangeMax; r++) {
            const tr = els.codePane.querySelector(`tr[data-row-idx="${r}"]`);
            if (tr) tr.classList.add('is-in-range');
          }
        }
        ui.hasVisualRange = true;
        ui.prevRangeMin = rangeMin;
        ui.prevRangeMax = rangeMax;
      }
    } else if (ui.hasVisualRange) {
      for (let r = ui.prevRangeMin; r <= ui.prevRangeMax; r++) {
        const tr = els.codePane.querySelector(`tr[data-row-idx="${r}"]`);
        if (tr) tr.classList.remove('is-in-range');
      }
      ui.hasVisualRange = false;
      ui.prevRangeMin = -1;
      ui.prevRangeMax = -1;
    }
  }

  function setCodeCursor(rowIdx, scrollIntoView, side) {
    const detail = ui.changeCache;
    if (!detail) return;
    const total = rowCountForDetail(detail);
    if (total === 0) return;
    const clamped = Math.min(total - 1, Math.max(0, rowIdx));
    if (clamped !== ui.codeLineCursor) {
      clearArmedKey();
    }
    if (side === 'LEFT' || side === 'RIGHT') {
      ui.codeSide = side;
    }
    const focusChanged = ui.diffFocus !== 'code';
    ui.diffFocus = 'code';
    document.body.dataset.diffFocus = 'code';
    ui.codeLineCursor = clamped;

    if (focusChanged) {
      const badge = document.getElementById('code-focus-badge');
      if (badge) {
        badge.className = 'pill pill-accent';
        badge.textContent = 'Code';
      }
      if (els.sidebarFocusPill) {
        els.sidebarFocusPill.textContent = '← to focus';
      }
      const activeGlyph = els.sidebarTree.querySelector('.tree-change-btn.is-active .tree-cursor-glyph');
      if (activeGlyph) activeGlyph.textContent = '';
      syncCodeCursorDom();
      renderKeybar();
    } else {
      syncCodeCursorDom();
    }
    if (scrollIntoView) {
      const target = els.codePane.querySelector(`tr[data-row-idx="${clamped}"]`);
      if (target) target.scrollIntoView({ block: 'nearest' });
    }
  }

  function activeLineAtCursor(preferSide) {
    const detail = ui.changeCache;
    if (!detail) return null;
    if (ui.diffMode === 'split') {
      const row = (detail.split_rows || [])[ui.codeLineCursor];
      if (!row) return null;
      const want = preferSide || ui.codeSide;
      const line = want === 'LEFT' ? (row.left || row.right) : (row.right || row.left);
      if (!line) return null;
      let side;
      if (line.kind === '-') side = 'LEFT';
      else if (line.kind === '+') side = 'RIGHT';
      else if (line === row.left && (!row.right || want === 'LEFT')) side = 'LEFT';
      else side = 'RIGHT';
      const num = side === 'LEFT' ? line.old : line.new;
      return { line, side, num, lineIndex: line.index };
    }
    const line = (detail.lines || [])[ui.codeLineCursor];
    if (!line) return null;
    const side = line.kind === '-' ? 'LEFT' : 'RIGHT';
    const num = side === 'LEFT' ? line.old : line.new;
    return { line, side, num, lineIndex: line.index };
  }

  function lineForSideAtRow(detail, rowIdx, side) {
    if (ui.diffMode === 'split') {
      const row = (detail.split_rows || [])[rowIdx];
      if (!row) return null;
      return side === 'LEFT' ? row.left : row.right;
    }
    return (detail.lines || [])[rowIdx] || null;
  }

  function activeRangeAtCursor(preferSide) {
    const detail = ui.changeCache;
    const single = activeLineAtCursor(preferSide);
    if (!single || ui.visualAnchor === null) return single ? Object.assign({ start: 0 }, single) : null;

    let side = single.side;
    const anchorLine = lineForSideAtRow(detail, ui.visualAnchor, preferSide || ui.codeSide)
      || lineForSideAtRow(detail, ui.visualAnchor, side === 'LEFT' ? 'RIGHT' : 'LEFT');
    if (!anchorLine) return { error: 'No commentable line at range start' };
    if (ui.diffMode === 'unified' && !preferSide && single.line.kind === ' ' && anchorLine.kind === '-') {
      side = 'LEFT';
    }
    if (preferSide === 'RIGHT' && (anchorLine.kind === '-' || single.line.kind === '-')) {
      return { error: 'Suggestions only apply to added or context (RIGHT) lines' };
    }
    if (ui.diffMode === 'split') {
      if (!lineForSideAtRow(detail, ui.visualAnchor, side) || !lineForSideAtRow(detail, ui.codeLineCursor, side)) {
        return { error: 'Range must stay on the same side (LEFT or RIGHT)' };
      }
    }

    const lo = Math.min(ui.visualAnchor, ui.codeLineCursor);
    const hi = Math.max(ui.visualAnchor, ui.codeLineCursor);
    const nums = [];
    let endLineIndex = single.lineIndex;
    let prevNum = null;
    for (let r = lo; r <= hi; r++) {
      const l = lineForSideAtRow(detail, r, side);
      if (!l) {
        if (ui.diffMode === 'unified') {
          return { error: 'Range cannot cross between deleted (LEFT) and added (RIGHT) lines' };
        }
        continue;
      }
      if ((side === 'LEFT' && l.kind === '+') || (side === 'RIGHT' && l.kind === '-')) {
        return { error: 'Range cannot cross between deleted (LEFT) and added (RIGHT) lines' };
      }
      const n = side === 'LEFT' ? l.old : l.new;
      if (n <= 0) {
        return { error: 'Range must stay on the same side (LEFT or RIGHT)' };
      }
      if (prevNum !== null && n !== prevNum + 1) {
        return { error: 'Range cannot cross a hunk break' };
      }
      prevNum = n;
      nums.push(n);
      endLineIndex = l.index;
    }
    if (nums.length === 0) return { error: 'No commentable lines in range' };
    const start = nums[0];
    const end = nums[nums.length - 1];
    return {
      line: single.line,
      side,
      start: start === end ? 0 : start,
      num: end,
      lineIndex: endLineIndex,
    };
  }

  function appendSplitHalf(tr, line, file, defaultSide, isCommit, isRightHalf) {
    const midCls = isRightHalf ? ' split-mid' : '';
    const activeCls = isRightHalf ? 'split-right-active' : 'split-left-active';
    const btnSideCls = isRightHalf ? 'split-right-btn' : 'split-left-btn';
    const enter = () => tr.classList.add(activeCls);
    const leave = () => tr.classList.remove(activeCls);

    if (!line) {
      tr.append(
        el('td', { class: 'gutter-num split-cell-empty' + midCls }),
        el('td', { class: 'gutter-act split-cell-empty' }),
        el('td', { class: 'gutter-sign split-cell-empty' }),
        el('td', { class: 'split-code-cell split-cell-empty' })
      );
      return;
    }
    const cls = line.kind === '+' ? 'split-kind-add' : line.kind === '-' ? 'split-kind-del' : '';
    const signCls = line.kind === '+' ? 'is-add' : line.kind === '-' ? 'is-del' : '';
    const side = line.kind === '-' ? 'LEFT' : (line.kind === '+' ? 'RIGHT' : defaultSide);
    const num = side === 'LEFT' ? line.old : line.new;
    const codeTd = el('td', { class: `split-code-cell ${cls}`.trim(), 'data-side': side, onmouseenter: enter, onmouseleave: leave });
    codeTd.innerHTML = line.html || ' ';

    tr.append(
      el('td', { class: `gutter-num ${cls}${midCls}`.trim(), 'data-side': side, onmouseenter: enter, onmouseleave: leave, text: num ? String(num) : '' }),
      el('td', { class: `gutter-act ${cls}`.trim(), 'data-side': side, onmouseenter: enter, onmouseleave: leave },
        !isCommit && num > 0 ? el('button', {
          type: 'button',
          class: `add-comment-btn ${btnSideCls}`,
          title: 'Add Draft Comment (c)',
          'aria-label': `Add Draft Comment on ${side.toLowerCase()} line ${num}`,
          onclick: () => openInlineComposer({ path: file, side, line: num, lineIndex: line.index, index: -1, body: '', suggestion: null }),
        }, '+') : null
      ),
      el('td', { class: `gutter-sign ${cls} ${signCls}`.trim(), 'data-side': side, 'aria-hidden': 'true', onmouseenter: enter, onmouseleave: leave, text: line.kind === '+' || line.kind === '-' ? line.kind : ' ' }),
      codeTd
    );
  }

  function appendAnnotations(tbody, colSpan, detail, lineIndex, drafts, threads) {
    if (drafts) {
      for (const d of drafts) {
        if (ui.inlineDraft && ui.inlineDraft.index === d.index) continue;
        tbody.appendChild(el('tr', { class: 'inline-row' },
          el('td', { colspan: colSpan }, buildDraftCard(d, detail.file, lineIndex))
        ));
      }
    }
    if (ui.inlineDraft && ui.inlineDraft.lineIndex === lineIndex && ui.inlineDraft.path === detail.file) {
      tbody.appendChild(el('tr', { class: 'inline-row' },
        el('td', { colspan: colSpan }, buildDraftComposer(ui.inlineDraft))
      ));
    }
    if (threads) {
      for (const t of threads) {
        tbody.appendChild(el('tr', { class: 'inline-row' },
          el('td', { colspan: colSpan }, buildThreadCard(t))
        ));
      }
    }
  }

  function buildDraftCard(d, file, lineIndex) {
    const label = d.suggestion !== undefined && d.suggestion !== null ? 'Draft suggestion' : 'Draft Comment';
    return el('div', { class: 'inline-card is-draft' },
      el('div', { class: 'inline-card-head' },
        el('span', {},
          el('span', { class: 'inline-card-author', text: label }),
          ` · ${d.side} line ${d.start ? d.start + '-' : ''}${d.line}`
        ),
        el('div', { class: 'inline-actions' },
          el('button', {
            type: 'button',
            class: 'btn btn-flat btn-sm',
            onclick: () => openInlineComposer({
              path: file,
              side: d.side,
              start: d.start || 0,
              line: d.line,
              lineIndex,
              index: d.index,
              body: d.body || '',
              suggestion: d.suggestion !== undefined ? d.suggestion : null,
            }),
          }, 'Edit'),
          el('button', {
            type: 'button',
            class: 'btn btn-danger btn-sm',
            onclick: (ev) => deleteOnSecondClick(ev.currentTarget, d.index),
          }, 'Delete')
        )
      ),
      d.body ? el('p', { class: 'inline-card-body', text: d.body }) : null,
      d.suggestion !== undefined && d.suggestion !== null ? el('pre', { class: 'inline-suggestion', text: d.suggestion || '(delete line)' }) : null
    );
  }

  function openInlineComposer(draft) {
    if (keepsWords()) return;
    ui.inlineReply = null;
    ui.inlineReplyBody = '';
    ui.visualAnchor = null;
    ui.inlineDraft = Object.assign({ start: 0, useSuggestion: draft.suggestion !== null && draft.suggestion !== undefined, was: draft.index >= 0 ? draft.body : undefined }, draft, ui.changeCache ? { head: ui.changeCache.head_sha, base: ui.changeCache.base_sha } : {});
    renderCodePane();
    const ta = els.codePane.querySelector(draft.focusSuggestion ? '#inline-draft-suggestion' : '#inline-draft-body');
    if (ta) {
      ta.focus();
      ta.scrollIntoView({ block: 'nearest' });
    }
  }

  function buildDraftComposer(d) {
    const canSuggest = d.side === 'RIGHT';
    const errNode = el('div', { class: 'inline-error', role: 'alert', hidden: true });
    const submitDraft = async () => {
      const body = bodyArea.value;
      const hasSug = d.useSuggestion && canSuggest;
      if (!body.trim() && !hasSug) {
        errNode.textContent = 'Write a comment or include a code suggestion.';
        errNode.hidden = false;
        bodyArea.focus();
        return;
      }
      errNode.hidden = true;
      const payload = {
        index: d.index >= 0 ? d.index : -1,
        path: d.path,
        side: d.side,
        start: d.start || 0,
        line: d.line,
        body,
        was: d.was,
        head: d.head,
        base: d.base,
      };
      if (hasSug) payload.suggestion = sugArea.value;
      saveBtn.disabled = true;
      try {
        const updated = await api('/api/pr/draft/comment', { method: 'POST', body: payload });
        ui.draft = { comments: updated.comments || [], summary: updated.summary || '' };
        ui.inlineDraft = null;
        ui.changeStale = false;
        showToast('Draft Comment saved', 'ok');
        await refreshState();
      } catch (err) {
        errNode.textContent = err.message;
        errNode.hidden = false;
      } finally {
        saveBtn.disabled = false;
      }
    };

    const onModEnter = (ev) => {
      if ((ev.metaKey || ev.ctrlKey) && ev.key === 'Enter') {
        ev.preventDefault();
        submitDraft();
      }
    };

    const bodyArea = el('textarea', {
      id: 'inline-draft-body',
      class: 'textarea',
      rows: 3,
      value: d.body || '',
      placeholder: 'Write a Draft Comment (held locally until you submit your Review)...',
      oninput: (ev) => { d.body = ev.target.value; },
      onkeydown: onModEnter,
    });
    const sugArea = el('textarea', {
      id: 'inline-draft-suggestion',
      class: 'textarea textarea-mono',
      rows: 2,
      value: d.suggestion || '',
      placeholder: 'Replacement code for this line...',
      oninput: (ev) => { d.suggestion = ev.target.value; d.codeTyped = true; },
      onkeydown: onModEnter,
    });
    const sugWrap = el('div', { hidden: !d.useSuggestion },
      el('label', { class: 'field-label', for: 'inline-draft-suggestion', text: 'Suggestion replacement' }),
      sugArea
    );
    const sugCheck = canSuggest ? el('label', { class: 'toggle-label' },
      el('input', {
        type: 'checkbox',
        checked: Boolean(d.useSuggestion),
        onchange: (ev) => {
          d.useSuggestion = ev.target.checked;
          sugWrap.hidden = !d.useSuggestion;
        },
      }),
      el('span', { text: 'Include suggestion' })
    ) : null;

    const saveBtn = el('button', {
      type: 'button',
      class: 'btn btn-primary btn-sm',
      onclick: submitDraft,
    }, d.index >= 0 ? 'Update Draft' : 'Save Draft');

    const lineRange = d.start ? `${d.start}-${d.line}` : String(d.line);
    return el('div', { class: 'inline-card is-draft' },
      el('div', { class: 'inline-card-head' },
        el('label', {
          for: 'inline-draft-body',
          class: 'inline-card-author',
          text: `${d.index >= 0 ? 'Edit Draft Comment' : 'New Draft Comment'} · ${d.side} line ${lineRange}`,
        }),
        sugCheck
      ),
      bodyArea,
      sugWrap,
      errNode,
      el('div', { class: 'inline-actions' },
        saveBtn,
        el('button', {
          type: 'button',
          class: 'btn btn-flat btn-sm',
          onclick: () => cancelInlineEdit(),
        }, 'Cancel'),
        el('span', { class: 'shortcut-hint', text: 'Cmd/Ctrl+Enter to save' })
      )
    );
  }

  function buildThreadCard(t) {
    const replying = ui.inlineReply === t.id;
    const resolveBtn = el('button', {
      type: 'button',
      class: 'btn btn-flat btn-sm',
      onclick: () => setThreadResolved(t.id, !t.resolved, resolveBtn),
    }, t.resolved ? 'Unresolve' : 'Resolve');

    const card = el('div', { class: 'inline-card' + (t.resolved ? ' is-resolved' : '') },
      el('div', { class: 'inline-card-head' },
        el('span', {},
          `Review thread · ${t.side} line ${t.line}`,
          t.outdated ? ' · outdated' : '',
          t.resolved ? ' · resolved' : ''
        ),
        el('div', { class: 'inline-actions' },
          el('button', {
            type: 'button',
            class: 'btn btn-flat btn-sm',
            onclick: () => {
              if (keepsWords()) return;
              ui.inlineDraft = null;
              ui.inlineReply = replying ? null : t.id;
              ui.inlineReplyBody = '';
              renderCodePane();
              if (!replying) {
                const ta = els.codePane.querySelector('#inline-reply-body');
                if (ta) ta.focus();
              }
            },
          }, 'Reply'),
          resolveBtn
        )
      )
    );
    for (const c of (t.comments || [])) {
      card.appendChild(el('div', { class: 'thread-comment' },
        el('span', { class: 'inline-card-author', text: c.author ? '@' + c.author : 'Reviewer' }),
        el('p', { class: 'inline-card-body', text: c.body })
      ));
    }
    if (replying) {
      const submitReply = async () => {
        const body = ta.value.trim();
        if (!body) return;
        sendBtn.disabled = true;
        try {
          const st = await api('/api/pr/threads/reply', { method: 'POST', body: { thread_id: t.id, body } });
          applyState(st);
          ui.inlineReply = null;
          ui.inlineReplyBody = '';
          ui.changeStale = false;
          showToast('Reply posted', 'ok');
          await loadChange(ui.activeChangeId, true);
        } catch (err) {
          showToast(err.message, 'error');
        } finally {
          sendBtn.disabled = false;
        }
      };

      const ta = el('textarea', {
        id: 'inline-reply-body',
        class: 'textarea',
        rows: 2,
        value: ui.inlineReplyBody,
        placeholder: 'Write a reply to this thread...',
        oninput: (ev) => { ui.inlineReplyBody = ev.target.value; },
        onkeydown: (ev) => {
          if ((ev.metaKey || ev.ctrlKey) && ev.key === 'Enter') {
            ev.preventDefault();
            submitReply();
          }
        },
      });
      const sendBtn = el('button', {
        type: 'button',
        class: 'btn btn-primary btn-sm',
        onclick: submitReply,
      }, 'Post Reply');
      card.appendChild(el('div', { class: 'thread-comment' },
        el('label', { class: 'sr-only', for: 'inline-reply-body', text: 'Reply to thread' }),
        ta,
        el('div', { class: 'inline-actions' },
          sendBtn,
          el('button', {
            type: 'button',
            class: 'btn btn-flat btn-sm',
            onclick: () => cancelInlineEdit(),
          }, 'Cancel'),
          el('span', { class: 'shortcut-hint', text: 'Cmd/Ctrl+Enter to post' })
        )
      ));
    }
    return card;
  }

  async function setThreadResolved(threadId, resolved, btn) {
    if (btn) btn.disabled = true;
    try {
      const st = await api('/api/pr/threads/resolve', { method: 'POST', body: { thread_id: threadId, resolved } });
      applyState(st);
      showToast(resolved ? 'Thread resolved' : 'Thread reopened', 'ok');
      await loadChange(ui.activeChangeId, true);
    } catch (err) {
      showToast(err.message, 'error');
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  async function deleteDraftComment(index, toSummary) {
    if (ui.deletingDraft) return;
    ui.deletingDraft = true;
    try {
      const d = ui.draft.comments[index];
      const updated = await api('/api/pr/draft/comment?' + new URLSearchParams({ index, path: d.path, was: d.body, side: d.side, start: d.start || 0, line: d.line, to: toSummary ? 'summary' : '' }), { method: 'DELETE' });
      ui.draft = { comments: updated.comments || [], summary: updated.summary || '' };
      if (ui.inlineDraft) {
        if (ui.inlineDraft.index === index) ui.inlineDraft = null;
        else if (ui.inlineDraft.index > index) ui.inlineDraft.index--;
      }
      if (ui.drawerEditIdx === index) ui.drawerEditIdx = -1;
      else if (ui.drawerEditIdx > index) ui.drawerEditIdx--;
      showToast(toSummary ? 'Moved to the summary' : 'Draft Comment deleted', 'ok');
      await refreshState();
    } catch (err) {
      showToast(err.message, 'error');
    } finally {
      ui.deletingDraft = false;
    }
  }

  async function toggleReviewed(changeId, reviewed, btn) {
    if (btn) btn.disabled = true;
    try {
      const st = await api('/api/pr/reviewed', { method: 'POST', body: { change_id: changeId, reviewed } });
      if (applyState(st) === null) return;
      if (ui.changeCache && ui.changeCache.id === changeId) {
        ui.changeCache.reviewed = reviewed;
      }
      render();
      if (reviewed && ui.unreviewedOnly) {
        stepUnreviewed(1);
      }
    } catch (err) {
      showToast(err.message, 'error');
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  function setDiffMode(mode) {
    if (ui.diffMode === mode) return;
    const prevLine = activeLineAtCursor();
    const prevLineIndex = prevLine ? prevLine.lineIndex : null;
    const prevSide = prevLine ? prevLine.side : ui.codeSide;
    ui.diffMode = mode;
    storageSet('r3_diff_mode', mode);
    ui.visualAnchor = null;
    ui.codeSide = prevSide;
    if (ui.changeCache) {
      if (prevLineIndex !== null) {
        ui.codeLineCursor = rowIndexForLineIndex(ui.changeCache, prevLineIndex);
      } else {
        ui.codeLineCursor = Math.min(ui.codeLineCursor, Math.max(0, rowCountForDetail(ui.changeCache) - 1));
      }
    }
    renderCodePane();
    if (ui.changeCache) {
      const target = els.codePane.querySelector(`tr[data-row-idx="${ui.codeLineCursor}"]`);
      if (target) target.scrollIntoView({ block: 'nearest' });
    }
    renderKeybar();
  }

  function updateSummaryHint(savedText) {
    if (savedText) {
      els.summaryHint.textContent = savedText;
      return;
    }
    const checked = els.reviewDrawer.querySelector('input[name="review-event"]:checked');
    const event = checked ? checked.value : 'COMMENT';
    const hasComments = ui.draft.comments.length > 0;
    if (event === 'REQUEST_CHANGES') {
      els.summaryHint.textContent = 'Required for request changes';
    } else if (event === 'COMMENT' && !hasComments) {
      els.summaryHint.textContent = 'Required with no Draft Comments';
    } else {
      els.summaryHint.textContent = 'Optional';
    }
  }

  function syncDrawerSelectionDom() {
    const items = els.drawerBody.querySelectorAll('.drawer-item');
    items.forEach((node, i) => node.classList.toggle('is-selected', i === ui.drawerSelectedIdx));
    const sel = items[ui.drawerSelectedIdx];
    if (sel) sel.scrollIntoView({ block: 'nearest' });
  }

  function startDrawerEdit(idx) {
    const d = ui.draft.comments[idx];
    if (!d || keepsWords()) return;
    ui.drawerSelectedIdx = idx;
    ui.drawerEditIdx = idx;
    ui.drawerCodeTyped = false;
    ui.drawerEditBody = ui.drawerEditWas = d.body || '';
    ui.drawerEditSuggestion = d.suggestion !== undefined && d.suggestion !== null ? d.suggestion : '';
    ui.drawerEditUseSuggestion = d.suggestion !== undefined && d.suggestion !== null;
    renderDrawer();
    const ta = els.drawerBody.querySelector('textarea');
    if (ta) ta.focus();
  }

  function renderDrawer() {
    const st = ui.state;
    const show = ui.drawerOpen && st && st.screen === 'pr' && !st.is_commit;
    const prevScroll = show && !els.reviewDrawer.hidden ? els.drawerBody.scrollTop : 0;
    els.reviewDrawer.hidden = !show;
    if (!show) return;

    const count = ui.draft.comments.length;
    if (count > 0) {
      ui.drawerSelectedIdx = Math.min(Math.max(0, ui.drawerSelectedIdx), count - 1);
    } else {
      ui.drawerSelectedIdx = 0;
    }
    const lost = ui.draft.comments.filter((d) => d.lost).length;
    els.drawerSub.textContent = lost > 0
      ? `${lost} of ${count} Draft Comment${count === 1 ? '' : 's'} lost in a push: move or delete ${lost === 1 ? 'it' : 'them'} to submit`
      : `${count} Draft Comment${count === 1 ? '' : 's'} ready to submit`;
    if (els.reviewSummary.value === ui.summaryBase) { // else what was typed is on its way
      setSummary(ui.draft.summary || '');
    }

    const isAuthor = Boolean(st.pr && st.pr.viewer_did_author);
    els.verdictApprove.disabled = isAuthor;
    els.verdictApproveWrap.className = 'verdict-opt' + (isAuthor ? ' is-disabled' : '');
    if (isAuthor && els.verdictApprove.checked) {
      const fallback = els.reviewDrawer.querySelector('input[name="review-event"][value="COMMENT"]');
      if (fallback) fallback.checked = true;
    }
    updateSummaryHint();

    els.drawerBody.textContent = '';
    if (count === 0) {
      els.drawerBody.appendChild(el('div', { class: 'empty-state is-compact' },
        el('p', { class: 'empty-body', text: 'No Draft Comments yet. Enter a Change in Diff view and press c (or click + on a line) to add one.' })
      ));
      return;
    }

    ui.draft.comments.forEach((d, idx) => {
      if (ui.drawerEditIdx === idx) {
        const canSuggest = d.side === 'RIGHT';
        const submitEdit = async () => {
          const body = bodyTa.value;
          const hasSug = ui.drawerEditUseSuggestion && canSuggest;
          if (!body.trim() && !hasSug) {
            setDrawerError('Write a comment or include a code suggestion.');
            bodyTa.focus();
            return;
          }
          setDrawerError('');
          save.disabled = true;
          try {
            const payload = {
              index: idx,
              path: d.path,
              side: d.side,
              start: d.start || 0,
              line: d.line,
              body,
              was: ui.drawerEditWas,
              head: d.head,
              base: d.base,
            };
            if (hasSug) payload.suggestion = sugTa.value;
            const updated = await api('/api/pr/draft/comment', { method: 'POST', body: payload });
            ui.draft = { comments: updated.comments || [], summary: updated.summary || '' };
            ui.drawerEditIdx = -1;
            ui.drawerEditBody = '';
            ui.drawerEditSuggestion = null;
            ui.drawerEditUseSuggestion = false;
            renderDrawer();
            if (ui.prTab === 'diff' && ui.activeChangeId) loadChange(ui.activeChangeId, true);
          } catch (err) {
            setDrawerError(err.message);
          } finally {
            save.disabled = false;
          }
        };
        const onEditKeydown = (ev) => {
          if ((ev.metaKey || ev.ctrlKey) && ev.key === 'Enter') {
            ev.preventDefault();
            submitEdit();
          }
        };
        const bodyTa = el('textarea', {
          class: 'textarea',
          rows: 3,
          value: ui.drawerEditBody,
          oninput: (ev) => { ui.drawerEditBody = ev.target.value; },
          onkeydown: onEditKeydown,
        });
        const sugTa = el('textarea', {
          class: 'textarea textarea-mono',
          rows: 2,
          value: ui.drawerEditSuggestion || '',
          placeholder: 'Replacement code for this line...',
          oninput: (ev) => { ui.drawerEditSuggestion = ev.target.value; ui.drawerCodeTyped = true; },
          onkeydown: onEditKeydown,
        });
        const sugWrap = el('div', { hidden: !ui.drawerEditUseSuggestion },
          el('label', { class: 'field-label', text: 'Suggestion replacement' }),
          sugTa
        );
        const sugToggle = canSuggest ? el('label', { class: 'toggle-label' },
          el('input', {
            type: 'checkbox',
            checked: ui.drawerEditUseSuggestion,
            onchange: (ev) => {
              ui.drawerEditUseSuggestion = ev.target.checked;
              sugWrap.hidden = !ui.drawerEditUseSuggestion;
            },
          }),
          el('span', { text: 'Include suggestion' })
        ) : null;

        const save = el('button', {
          type: 'button',
          class: 'btn btn-primary btn-sm',
          onclick: submitEdit,
        }, 'Save');
        els.drawerBody.appendChild(el('div', { class: 'drawer-item is-selected' },
          el('span', { class: 'inline-card-author', text: `${d.path}:${d.line} (${d.side})` }),
          bodyTa,
          sugToggle,
          sugWrap,
          el('div', { class: 'inline-actions' },
            save,
            el('button', { type: 'button', class: 'btn btn-flat btn-sm', onclick: () => { ui.drawerEditIdx = -1; setDrawerError(''); renderDrawer(); } }, 'Cancel'),
            el('span', { class: 'shortcut-hint', text: 'Cmd/Ctrl+Enter to save' })
          )
        ));
        return;
      }

      els.drawerBody.appendChild(el('div', {
        class: 'drawer-item' + (ui.drawerSelectedIdx === idx ? ' is-selected' : ''),
        onclick: () => {
          if (ui.drawerEditIdx >= 0) return;
          ui.drawerSelectedIdx = idx;
          syncDrawerSelectionDom();
        },
      },
        el('div', { class: 'inline-card-head' },
          el('button', {
            type: 'button',
            class: 'drawer-item-loc',
            onclick: (ev) => { ev.stopPropagation(); jumpToDraft(d); },
          }, `${d.path}:${d.start ? d.start + '-' : ''}${d.line} · ${d.side}`),
          d.lost ? el('span', { class: 'pill pill-warn', text: 'lost in a push', title: 'The lines it was on changed or left the diff. Move it to the summary, or delete it.' }) : null,
          el('div', { class: 'inline-actions' },
            d.lost ? el('button', {
              type: 'button',
              class: 'btn btn-flat btn-sm',
              onclick: (ev) => { ev.stopPropagation(); deleteDraftComment(idx, true); },
            }, 'Move to summary') : null,
            el('button', {
              type: 'button',
              class: 'btn btn-flat btn-sm',
              onclick: (ev) => { ev.stopPropagation(); startDrawerEdit(idx); },
            }, 'Edit'),
            el('button', {
              type: 'button',
              class: 'btn btn-danger btn-sm',
              onclick: (ev) => { ev.stopPropagation(); deleteOnSecondClick(ev.currentTarget, idx); },
            }, 'Delete')
          )
        ),
        d.lost && d.text ? el('pre', { class: 'inline-suggestion', text: 'was on:\n' + d.text.join('\n') }) : null,
        d.body ? el('p', { class: 'inline-card-body', text: d.body }) : null,
        d.suggestion !== undefined && d.suggestion !== null ? el('pre', { class: 'inline-suggestion', text: d.suggestion || '(delete line)' }) : null
      ));
    });
    els.drawerBody.scrollTop = prevScroll;
  }

  async function jumpToDraft(d) {
    const st = ui.state;
    if (!st) return;
    const candidates = Object.values(st.changes || {}).filter((c) => c.file === d.path);
    if (candidates.length === 0) return;
    let matchedChange = candidates[0];
    let matchedDetail = null;
    const dStart = d.start || 0;
    for (const c of candidates) {
      try {
        const detail = await api('/api/change?id=' + encodeURIComponent(c.id));
        const drafts = detail.drafts || [];
        const hit = drafts.find((x) => x.path === d.path && x.line === d.line && x.side === d.side && (x.start || 0) === dStart)
          || drafts.find((x) => x.path === d.path && x.line === d.line && x.side === d.side);
        if (hit) {
          matchedChange = c;
          matchedDetail = detail;
          ui.pendingScrollLine = hit.line_index;
          break;
        }
      } catch {
        continue;
      }
    }
    if (keepsWords()) return;
    setDrawerOpen(false);
    const areaIdx = areaOfChange(matchedChange.id);
    const targetArea = (st.areas || []).find((a) => a.index === areaIdx);
    const q = ui.diffFilter.trim().toLowerCase();
    if (q && targetArea && !fuzzyMatch(q, `${matchedChange.symbol} ${matchedChange.file} ${targetArea.title}`)) {
      ui.diffFilter = '';
    }
    if (ui.unreviewedOnly && (matchedChange.reviewed || (targetArea && targetArea.noise) || matchedChange.noise)) {
      ui.unreviewedOnly = false;
    }
    ui.inlineDraft = null;
    ui.inlineReply = null;
    ui.inlineReplyBody = '';
    ui.visualAnchor = null;
    ui.prTab = 'diff';
    ui.diffFocus = 'code';
    ui.activeChangeId = matchedChange.id;
    ui.treeCursor = { kind: 'change', areaIdx, changeId: matchedChange.id };
    if (areaIdx >= 0) ui.openAreas.add(areaIdx);
    if (matchedDetail) {
      ui.changeCache = matchedDetail;
      ui.changeLoading = false;
      ui.changeError = '';
      ui.changeStale = false;
      if (ui.pendingScrollLine !== null) {
        ui.codeLineCursor = rowIndexForLineIndex(matchedDetail, ui.pendingScrollLine);
      }
    }
    render();
    scrollSidebarToCursor();
    if (matchedDetail) {
      if (ui.pendingScrollLine !== null) {
        const row = els.codePane.querySelector(`[data-row-idx="${ui.codeLineCursor}"]`);
        if (row) row.scrollIntoView({ block: 'center' });
        ui.pendingScrollLine = null;
      }
    } else {
      await loadChange(matchedChange.id, false);
    }
  }

  function setDrawerError(msg) {
    els.drawerSuccess.hidden = true;
    els.drawerError.textContent = msg;
    els.drawerError.hidden = !msg;
  }

  function setDrawerSuccess(msg) {
    els.drawerError.hidden = true;
    els.drawerSuccess.textContent = msg;
    els.drawerSuccess.hidden = !msg;
  }

  // setSummary puts text r3 holds in the box, keeping the caret. summaryBase is
  // the last text both held, so that r3 can tell what was typed since.
  function setSummary(text) {
    ui.summaryBase = text;
    const box = els.reviewSummary;
    if (box.value === text) return;
    const caret = box.selectionStart;
    box.value = text;
    box.setSelectionRange(caret, caret);
  }

  // saveSummary sends what was typed, one request at a time.
  function saveSummary() {
    clearTimeout(ui.summarySaveTimer);
    ui.summarySaveTimer = null;
    const pr = prKey();
    ui.summarySaving = ui.summarySaving.then(() => (pr === prKey() ? putSummary(pr) : undefined));
    return ui.summarySaving;
  }

  function prKey() {
    const st = ui.state;
    return st && st.pr ? `${st.repo}#${st.pr.number}` : '';
  }

  async function putSummary(pr) {
    if (!ui.state || ui.state.screen !== 'pr' || ui.state.is_commit) return;
    const next = els.reviewSummary.value;
    if (next === ui.summaryBase) return;
    try {
      const updated = await api('/api/pr/draft/summary', { method: 'PUT', body: { summary: next, was: ui.summaryBase } });
      if (pr !== prKey()) return;
      ui.draft = { comments: updated.comments || [], summary: updated.summary || '' };
      if (els.reviewSummary.value === next) setSummary(ui.draft.summary);
      else ui.summaryBase = next;
      updateSummaryHint('Saved');
    } catch (err) {
      setDrawerError(err.message);
    }
  }

  async function submitReview() {
    if (els.btnSubmitReview.disabled) return;
    els.btnSubmitReview.disabled = true;
    const seen = els.reviewSummary.value;
    await saveSummary(); // r3 submits only the summary it holds
    els.btnSubmitReview.disabled = false;
    if (els.reviewSummary.value !== seen) {
      setDrawerError('The summary changed since you last saw it: read it, then submit again.');
      return;
    }
    const st = ui.state;
    if (!st || !st.pr) return;
    const checked = els.reviewDrawer.querySelector('input[name="review-event"]:checked');
    const event = checked ? checked.value : 'COMMENT';
    const summary = els.reviewSummary.value.trim();
    if (event === 'REQUEST_CHANGES' && !summary) {
      setDrawerError('Write a Review summary when requesting changes.');
      els.reviewSummary.focus();
      return;
    }
    if (event === 'COMMENT' && !summary && ui.draft.comments.length === 0) {
      setDrawerError('Add a Review summary or at least one Draft Comment.');
      els.reviewSummary.focus();
      return;
    }
    els.btnSubmitReview.disabled = true;
    els.btnSubmitReview.textContent = '';
    els.btnSubmitReview.append(el('span', { class: 'spinner' }), ' Submitting...');
    setDrawerError('');
    try {
      const res = await api('/api/pr/review/submit', {
        method: 'POST',
        body: { head_sha: st.head_sha, event, summary },
      });
      applyState(res.state);
      await loadDraft();
      setSummary(ui.draft.summary);
      setDrawerSuccess('Review submitted to GitHub.');
      showToast('Review submitted' + res.note, 'ok');
      render();
      if (ui.prTab === 'diff' && ui.activeChangeId) loadChange(ui.activeChangeId, true);
    } catch (err) {
      setDrawerError(err.message);
    } finally {
      els.btnSubmitReview.disabled = false;
      els.btnSubmitReview.textContent = 'Submit Review';
    }
  }

  async function handleApproveAction() {
    const st = ui.state;
    if (ui.approving || !st || !st.pr || st.is_commit || st.pr.viewer_did_author) return;
    if (ui.draft.summary.trim() || els.reviewSummary.value.trim()) { // Approve would post it unseen
      disarmKey();
      setDrawerOpen(true);
      showToast('This Review has a summary: read it, then submit it here');
      return;
    }
    if (ui.armedKey !== 'Y') {
      armKey('Y');
      // GitHub may have moved on since the PR opened. Not knowing stops nothing.
      api('/api/pr/status', { method: 'POST' }).then((next) => {
        if (applyState(next) === null) return;
        renderTopbar(next);
        renderGoalBar(next);
        renderKeybar();
      }).catch(() => {});
      return;
    }
    ui.approving = true;
    disarmKey();
    els.btnApprove.disabled = true;
    renderKeybar();
    try {
      const res = await api('/api/pr/approve', {
        method: 'POST',
        body: { head_sha: st.head_sha },
      });
      applyState(res.state);
      await loadDraft();
      showToast(`Approved #${st.pr.number}${res.note}`, 'ok');
      render();
      if (ui.prTab === 'diff' && ui.activeChangeId) loadChange(ui.activeChangeId, true);
    } catch (err) {
      showToast(err.message, 'error');
    } finally {
      ui.approving = false;
      if (ui.state) renderTopbar(ui.state);
      renderKeybar();
    }
  }

  async function triggerOverview() {
    const st = ui.state;
    if (ui.startingOverview || !canWriteOverview(st)) return;
    ui.startingOverview = true;
    if (ui.noticeDismissedKey.startsWith('ovf:')) {
      ui.noticeDismissedKey = '';
    }
    render({ preserveCodePane: isInlineEditing(), preserveDrawerEdit: ui.drawerEditIdx >= 0 });
    try {
      applyState(await api('/api/pr/overview', { method: 'POST' }));
    } catch (err) {
      showToast(err.message, 'error');
    } finally {
      ui.startingOverview = false;
      render({ preserveCodePane: isInlineEditing(), preserveDrawerEdit: ui.drawerEditIdx >= 0 });
    }
  }

  function stepTreeRow(delta) {
    const rows = visibleTreeRows();
    if (rows.length === 0) return;
    let idx = rows.findIndex((r) => {
      if (!ui.treeCursor) return false;
      if (ui.treeCursor.kind === 'area') return r.kind === 'area' && r.areaIdx === ui.treeCursor.areaIdx;
      return r.kind === 'change' && r.changeId === ui.treeCursor.changeId;
    });
    if (idx < 0) idx = 0;
    else idx = Math.min(rows.length - 1, Math.max(0, idx + delta));
    const target = rows[idx];
    if (target.kind === 'area') {
      clearArmedKey();
      ui.treeCursor = { kind: 'area', areaIdx: target.areaIdx };
      ui.diffFocus = 'tree';
      document.body.dataset.diffFocus = 'tree';
      render();
      scrollSidebarToCursor();
    } else {
      jumpToChange(target.areaIdx, target.changeId, 'tree');
    }
  }

  function stepUnreviewed(delta, fromTop = false) {
    const st = ui.state;
    if (!st || st.screen !== 'pr' || st.parsing) return false;
    const all = [];
    for (const area of (st.areas || [])) {
      if (area.noise) continue;
      for (const id of area.change_ids) {
        const c = st.changes[id];
        if (c && !c.noise) all.push({ areaIdx: area.index, id });
      }
    }
    let curIdx = -1;
    if (!fromTop) {
      // On the Map's selected Code Area, or on a Code Area header, the cursor
      // sits before that Code Area's first Change, as in the TUI.
      const headerArea = ui.prTab === 'map'
        ? ((st.areas || []).filter((a) => !a.noise)[ui.mapSelectedIdx] || {}).index
        : (ui.treeCursor && ui.treeCursor.kind === 'area' ? ui.treeCursor.areaIdx : undefined);
      if (headerArea !== undefined) {
        curIdx = all.findIndex((x) => x.areaIdx === headerArea);
        if (curIdx >= 0 && delta > 0) curIdx--;
      } else {
        curIdx = all.findIndex((x) => x.id === ui.activeChangeId);
      }
    }
    for (let step = 1; step <= all.length; step++) {
      const idx = curIdx < 0
        ? (delta > 0 ? step - 1 : all.length - step)
        : (curIdx + delta * step + all.length * 2) % all.length;
      const item = all[idx];
      if (!st.changes[item.id].reviewed) {
        jumpToChange(item.areaIdx, item.id, ui.diffFocus === 'code' ? 'code' : 'tree');
        return true;
      }
    }
    showToast('All Changes are Reviewed', 'ok');
    return false;
  }

  async function jumpToNextUnresolvedThread() {
    const st = ui.state;
    if (!st || st.screen !== 'pr') return;
    if (ui.prTab === 'diff' && ui.activeChangeId && ui.changeCache && ui.changeCache.id === ui.activeChangeId) {
      const curRow = ui.diffFocus === 'code' ? ui.codeLineCursor : -1;
      const later = (ui.changeCache.threads || [])
        .filter((t) => !t.resolved && t.line_index >= 0)
        .map((t) => ({ thread: t, rowIdx: rowIndexForLineIndex(ui.changeCache, t.line_index) }))
        .sort((a, b) => a.rowIdx - b.rowIdx)
        .find((x) => x.rowIdx > curRow);
      if (later) {
        clearArmedKey();
        ui.visualAnchor = null;
        ui.diffFocus = 'code';
        if (later.thread.side === 'LEFT' || later.thread.side === 'RIGHT') ui.codeSide = later.thread.side;
        ui.codeLineCursor = later.rowIdx;
        render();
        const row = els.codePane.querySelector(`[data-row-idx="${ui.codeLineCursor}"]`);
        if (row) row.scrollIntoView({ block: 'center' });
        return;
      }
    }
    const ordered = [];
    for (const area of (st.areas || [])) {
      for (const id of area.change_ids) {
        const c = st.changes[id];
        if (c && c.unresolved_count > 0) ordered.push({ areaIdx: area.index, id });
      }
    }
    if (ordered.length === 0) {
      const others = st.unresolved_count || 0;
      showToast(others > 0 ? `No unresolved threads in the diff, ${others} on files outside it: press i` : 'No unresolved threads in this PR', 'ok');
      return;
    }
    const curIdx = ordered.findIndex((x) => x.id === ui.activeChangeId);
    const next = ordered[(curIdx + 1) % ordered.length];
    try {
      const detail = await api('/api/change?id=' + encodeURIComponent(next.id));
      const thread = (detail.threads || []).find((t) => !t.resolved && t.line_index >= 0);
      clearArmedKey();
      ui.visualAnchor = null;
      ui.prTab = 'diff';
      ui.diffFocus = 'code';
      ui.openAreas.add(next.areaIdx);
      ui.activeChangeId = next.id;
      ui.treeCursor = { kind: 'change', areaIdx: next.areaIdx, changeId: next.id };
      ui.changeCache = detail;
      if (thread && (thread.side === 'LEFT' || thread.side === 'RIGHT')) ui.codeSide = thread.side;
      ui.codeLineCursor = thread ? rowIndexForLineIndex(detail, thread.line_index) : defaultCursorRow(detail);
      render();
      scrollSidebarToCursor();
      const row = els.codePane.querySelector(`[data-row-idx="${ui.codeLineCursor}"]`);
      if (row) row.scrollIntoView({ block: 'center' });
    } catch (err) {
      showToast(err.message, 'error');
    }
  }

  function openComposerAtCursor(asSuggestion) {
    const st = ui.state;
    const detail = ui.changeCache;
    if (!st || st.is_commit || !detail) return;
    const info = activeRangeAtCursor(asSuggestion ? 'RIGHT' : undefined);
    if (!info || info.error) {
      showToast((info && info.error) || 'No commentable line at cursor', 'error');
      return;
    }
    if (info.num <= 0) {
      showToast('No commentable line at cursor', 'error');
      return;
    }
    if (asSuggestion && info.side !== 'RIGHT') {
      showToast('Suggestions only apply to added or context (RIGHT) lines', 'error');
      return;
    }
    const existing = (detail.drafts || []).find((d) => d.line_index === info.lineIndex && d.side === info.side);
    if (existing && ui.visualAnchor === null) {
      openInlineComposer({
        path: detail.file,
        side: existing.side,
        start: existing.start || 0,
        line: existing.line,
        lineIndex: info.lineIndex,
        index: existing.index,
        body: existing.body || '',
        suggestion: existing.suggestion !== undefined ? existing.suggestion : (asSuggestion ? '' : null),
        useSuggestion: asSuggestion || (existing.suggestion !== undefined && existing.suggestion !== null),
        focusSuggestion: asSuggestion,
      });
      return;
    }
    openInlineComposer({
      path: detail.file,
      side: info.side,
      start: info.start || 0,
      line: info.num,
      lineIndex: info.lineIndex,
      index: -1,
      body: '',
      suggestion: asSuggestion ? '' : null,
      useSuggestion: Boolean(asSuggestion),
      focusSuggestion: asSuggestion,
    });
  }

  function itemAtCursor(items) {
    const detail = ui.changeCache;
    if (!detail || !items || items.length === 0) return null;
    if (ui.diffMode === 'split') {
      const row = (detail.split_rows || [])[ui.codeLineCursor];
      if (!row) return null;
      const primary = ui.codeSide === 'LEFT' ? row.left : row.right;
      const secondary = ui.codeSide === 'LEFT' ? row.right : row.left;
      if (primary) {
        const hit = items.find((x) => x.line_index === primary.index);
        if (hit) return hit;
      }
      if (secondary && (!primary || secondary.index !== primary.index)) {
        const hit = items.find((x) => x.line_index === secondary.index);
        if (hit) return hit;
      }
      return null;
    }
    const info = activeLineAtCursor();
    if (!info) return null;
    return items.find((x) => x.line_index === info.lineIndex) || null;
  }

  function threadAtCursor() {
    return itemAtCursor(ui.changeCache && ui.changeCache.threads);
  }

  function draftAtCursor() {
    return itemAtCursor(ui.changeCache && ui.changeCache.drafts);
  }

  function isEditableTarget(node) {
    if (!node) return false;
    const tag = node.tagName;
    if (tag === 'INPUT') {
      const type = (node.type || '').toLowerCase();
      return type !== 'checkbox' && type !== 'radio' && type !== 'button' && type !== 'submit' && type !== 'reset';
    }
    return tag === 'TEXTAREA' || tag === 'SELECT' || node.isContentEditable;
  }

  function isInteractiveControl(node) {
    if (!node) return false;
    const tag = node.tagName;
    if (tag === 'BUTTON' || tag === 'A' || tag === 'SUMMARY') return true;
    if (tag === 'INPUT') {
      const type = (node.type || '').toLowerCase();
      return type === 'checkbox' || type === 'radio' || type === 'button' || type === 'submit' || type === 'reset';
    }
    return false;
  }

  function canHijackTab(node) {
    if (!node || node === document.body || node === document.documentElement) return true;
    return !node.closest('dialog, [role="dialog"], form, button, a, summary, input, textarea, select, [role="separator"], [tabindex]');
  }

  function handleKeydown(ev) {
    if (ev.defaultPrevented) return;
    if (els.about.open) { // the browser closes it on Escape
      if (ev.key === 'i') els.about.close();
      return;
    }
    if (ui.armedKey === 'Escape' && ev.key !== 'Escape') clearArmedKey(); // typing goes on
    if (ev.key === 'Escape') {
      if (typedWords() && !ui.helpOpen) {
        if (ui.armedKey !== 'Escape') {
          armKey('Escape');
          return;
        }
        clearArmedKey();
      }
      if (ui.armedKey) {
        disarmKey();
        if (ui.state) renderTopbar(ui.state);
        renderKeybar();
        return;
      }
      if (ui.helpOpen) {
        setHelpOpen(false);
        return;
      }
      if (ui.inlineDraft || ui.inlineReply) {
        cancelInlineEdit();
        return;
      }
      if (ui.drawerOpen) {
        if (document.activeElement === els.reviewSummary) {
          els.reviewSummary.blur();
        } else if (ui.drawerEditIdx >= 0) {
          ui.drawerEditIdx = -1;
          ui.drawerEditBody = '';
          ui.drawerEditSuggestion = null;
          ui.drawerEditUseSuggestion = false;
          setDrawerError('');
          renderDrawer();
        } else {
          setDrawerOpen(false);
        }
        return;
      }
      if (isEditableTarget(document.activeElement)) {
        document.activeElement.blur();
        return;
      }
      if (ui.state && ui.state.screen === 'pr' && ui.prTab === 'diff') {
        if (ui.visualAnchor !== null) {
          ui.visualAnchor = null;
          syncCodeCursorDom();
          renderKeybar();
          return;
        }
        if (ui.diffFocus === 'code') {
          ui.diffFocus = 'tree';
          if (ui.sidebarCollapsed) setSidebarCollapsed(false);
          render();
          scrollSidebarToCursor();
          return;
        }
      }
      return;
    }

    if (ev.metaKey || ev.ctrlKey || ev.altKey) return;
    if (ev.key === 'Shift' || ev.key === 'CapsLock' || ev.key === 'Meta' || ev.key === 'Control' || ev.key === 'Alt') {
      return;
    }
    if (isEditableTarget(document.activeElement)) return;
    const st = ui.state;
    if (!st) return;

    if (ui.helpOpen) {
      if (ev.key === '?') {
        ev.preventDefault();
        setHelpOpen(false);
      }
      return;
    }

    // Disarm any armed double-press key when a different key is pressed.
    if (ui.armedKey && ev.key !== ui.armedKey) {
      disarmKey();
      renderTopbar(st);
      renderKeybar();
    }

    // Pending Review drawer keyboard navigation.
    if (ui.drawerOpen) {
      if (ui.drawerEditIdx >= 0) return;
      const count = ui.draft.comments.length;
      if (ev.key === 'ArrowDown' || ev.key === 'j') {
        if (count > 0) {
          ev.preventDefault();
          ui.drawerSelectedIdx = Math.min(count - 1, ui.drawerSelectedIdx + 1);
          syncDrawerSelectionDom();
        }
        return;
      }
      if (ev.key === 'ArrowUp' || ev.key === 'k') {
        if (count > 0) {
          ev.preventDefault();
          ui.drawerSelectedIdx = Math.max(0, ui.drawerSelectedIdx - 1);
          syncDrawerSelectionDom();
        }
        return;
      }
      if ((ev.key === 'e' || ev.key === 'Enter') && count > 0) {
        if (ev.key === 'Enter' && isInteractiveControl(document.activeElement)) return;
        ev.preventDefault();
        startDrawerEdit(ui.drawerSelectedIdx);
        return;
      }
      if (ev.key === 'x' && count > 0) {
        ev.preventDefault();
        if (ui.armedKey !== 'x') {
          armKey('x');
          return;
        }
        clearArmedKey();
        deleteDraftComment(ui.drawerSelectedIdx);
        return;
      }
      if (ev.key === 's') {
        ev.preventDefault();
        els.reviewSummary.focus();
        return;
      }
      if (ev.key === 'P' || ev.key === 'p') {
        ev.preventDefault();
        closeDrawer();
        return;
      }
      return;
    }

    if (ev.key === '?') {
      ev.preventDefault();
      setHelpOpen(!ui.helpOpen);
      return;
    }
    if (ev.key === 'T') {
      ev.preventDefault();
      toggleColorMode();
      return;
    }
    if (ev.key === '/') {
      ev.preventDefault();
      if (st.screen === 'inbox') {
        const inp = document.getElementById('inbox-filter');
        if (inp) inp.focus();
      } else {
        ui.prTab = 'diff';
        if (ui.sidebarCollapsed) setSidebarCollapsed(false);
        ui.diffFocus = 'tree';
        render();
        els.diffFilter.focus();
      }
      return;
    }

    if (ev.key === 'i' && st.screen === 'pr') {
      ev.preventDefault();
      openAbout();
      return;
    }

    // Inbox screen navigation.
    if (st.screen === 'inbox') {
      if (ev.key === 'ArrowDown' || ev.key === 'j') {
        ev.preventDefault();
        stepInbox(1);
      } else if (ev.key === 'ArrowUp' || ev.key === 'k') {
        ev.preventDefault();
        stepInbox(-1);
      } else if (ev.key === 'Tab' && !ev.shiftKey && canHijackTab(document.activeElement) && ui.inboxData && ui.inboxData.has_repo && !ui.inboxData.bare) {
        ev.preventDefault();
        ui.inboxTab = ui.inboxTab === 'prs' ? 'commits' : 'prs';
        ui.inboxSelectedIdx = 0;
        renderInbox();
        renderKeybar();
      } else if (ev.key === 'Enter' && !isInteractiveControl(document.activeElement)) {
        const rows = els.viewInbox.querySelectorAll('.inbox-row');
        const sel = rows[ui.inboxSelectedIdx];
        if (sel && sel.dataset.inboxTarget) {
          ev.preventDefault();
          openPRTarget(sel.dataset.inboxTarget, false);
        }
      }
      return;
    }

    // PR global shortcuts (Map and Diff).
    if ((ev.key === 'Tab' && !ev.shiftKey && canHijackTab(document.activeElement)) || ev.key === 'm') {
      ev.preventDefault();
      ui.visualAnchor = null;
      const nonNoise = (st.areas || []).filter((a) => !a.noise);
      if (ui.prTab === 'map') {
        const targetArea = nonNoise[ui.mapSelectedIdx] || (st.areas || [])[0];
        if (targetArea) {
          if (ui.treeCursor && ui.treeCursor.areaIdx === targetArea.index) {
            ui.prTab = 'diff';
            render();
            scrollSidebarToCursor();
            if (ui.treeCursor.kind === 'change' && ui.activeChangeId) {
              loadChange(ui.activeChangeId, true);
            }
          } else {
            openAreaInDiff(targetArea.index);
          }
        } else {
          ui.prTab = 'diff';
          render();
        }
      } else {
        if (ui.treeCursor) {
          const idx = nonNoise.findIndex((a) => a.index === ui.treeCursor.areaIdx);
          if (idx >= 0) ui.mapSelectedIdx = idx;
        }
        ui.prTab = 'map';
        render();
      }
      return;
    }
    if (ev.key === 'g' && canWriteOverview(st)) {
      ev.preventDefault();
      if (ui.armedKey === 'g') {
        disarmKey();
        renderKeybar();
        triggerOverview();
      } else {
        armKey('g');
      }
      return;
    }
    if (ev.key === 'Y' && !st.is_commit && st.pr && !st.pr.viewer_did_author) {
      ev.preventDefault();
      handleApproveAction();
      return;
    }
    if ((ev.key === 'P' || ev.key === 'p') && !st.is_commit) {
      ev.preventDefault();
      setDrawerOpen(!ui.drawerOpen);
      return;
    }
    if (ev.key === 'n') {
      ev.preventDefault();
      stepUnreviewed(1);
      return;
    }
    if (ev.key === 'N') {
      ev.preventDefault();
      stepUnreviewed(-1);
      return;
    }
    if (ev.key === '>') {
      ev.preventDefault();
      jumpToNextUnresolvedThread();
      return;
    }
    if (ev.key === 'u') {
      ev.preventDefault();
      const prevId = ui.activeChangeId;
      ui.unreviewedOnly = !ui.unreviewedOnly;
      ui.prTab = 'diff';
      let jumped = false;
      if (ui.unreviewedOnly && ui.activeChangeId && st.changes[ui.activeChangeId] && st.changes[ui.activeChangeId].reviewed) {
        jumped = stepUnreviewed(1);
      }
      reconcileTreeCursor(false);
      render();
      if (!jumped && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId && ui.activeChangeId !== prevId) {
        loadChange(ui.activeChangeId, false);
      }
      return;
    }

    if (ev.key === 'x' && !st.parsing && (ui.prTab === 'map' || (ui.diffFocus !== 'code' && ui.treeCursor && ui.treeCursor.kind === 'area'))) {
      ev.preventDefault();
      showToast('x marks one Change, not a whole Code Area: n goes to the next unreviewed one');
      return;
    }

    // Map view shortcuts.
    if (ui.prTab === 'map') {
      if (ev.key === 'ArrowDown' || ev.key === 'j') {
        ev.preventDefault();
        stepMapArea(1);
      } else if (ev.key === 'ArrowUp' || ev.key === 'k') {
        ev.preventDefault();
        stepMapArea(-1);
      } else if (ev.key === 'ArrowRight' || ev.key === 'l' || (ev.key === 'Enter' && !isInteractiveControl(document.activeElement))) {
        const nonNoise = (st.areas || []).filter((a) => !a.noise);
        const sel = nonNoise[ui.mapSelectedIdx] || (st.areas || [])[0];
        if (sel) {
          ev.preventDefault();
          openAreaInDiff(sel.index);
        }
      }
      return;
    }

    // Diff view shortcuts.
    if (ev.key === '[') {
      ev.preventDefault();
      stepAreaHeader(-1);
      return;
    }
    if (ev.key === ']') {
      ev.preventDefault();
      stepAreaHeader(1);
      return;
    }
    if (ev.key === 's') {
      ev.preventDefault();
      setDiffMode(ui.diffMode === 'unified' ? 'split' : 'unified');
      return;
    }
    if (ev.key === 'z') {
      ev.preventDefault();
      toggleSidebar();
      return;
    }
    if (ev.key === 'x' && !st.parsing && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId) {
      ev.preventDefault();
      const cur = st.changes[ui.activeChangeId];
      if (cur) toggleReviewed(cur.id, !cur.reviewed);
      return;
    }

    if (ui.diffFocus === 'code') {
      const total = rowCountForDetail(ui.changeCache);
      if (ev.key === 'ArrowDown' || ev.key === 'j') {
        ev.preventDefault();
        if (total > 0) setCodeCursor(ui.codeLineCursor + 1, true);
      } else if (ev.key === 'ArrowUp' || ev.key === 'k') {
        ev.preventDefault();
        if (total > 0) setCodeCursor(ui.codeLineCursor - 1, true);
      } else if (ev.key === 'PageDown') {
        ev.preventDefault();
        if (total > 0) setCodeCursor(ui.codeLineCursor + 15, true);
      } else if (ev.key === 'PageUp') {
        ev.preventDefault();
        if (total > 0) setCodeCursor(ui.codeLineCursor - 15, true);
      } else if (ev.key === 'ArrowLeft' || ev.key === 'h') {
        ev.preventDefault();
        ui.visualAnchor = null;
        if (ui.sidebarCollapsed) setSidebarCollapsed(false);
        ui.diffFocus = 'tree';
        render();
        scrollSidebarToCursor();
      } else if (ev.key === 'v' && !st.is_commit) {
        ev.preventDefault();
        ui.visualAnchor = ui.visualAnchor === null ? ui.codeLineCursor : null;
        syncCodeCursorDom();
        renderKeybar();
      } else if (ev.key === 'c' && !st.is_commit) {
        ev.preventDefault();
        openComposerAtCursor(false);
      } else if (ev.key === 'S' && !st.is_commit) {
        ev.preventDefault();
        openComposerAtCursor(true);
      } else if (ev.key === 'r' && !st.is_commit) {
        const th = threadAtCursor();
        if (th) {
          ev.preventDefault();
          if (keepsWords()) return;
          ui.inlineDraft = null;
          ui.inlineReply = th.id;
          ui.inlineReplyBody = '';
          renderCodePane();
          const ta = els.codePane.querySelector('#inline-reply-body');
          if (ta) ta.focus();
        }
      } else if (ev.key === 'R' && !st.is_commit) {
        const th = threadAtCursor();
        if (th) {
          ev.preventDefault();
          setThreadResolved(th.id, !th.resolved);
        }
      } else if (ev.key === 'X' && !st.is_commit) {
        const dr = draftAtCursor();
        if (dr) {
          ev.preventDefault();
          if (ui.armedKey === 'X') {
            disarmKey();
            renderKeybar();
            deleteDraftComment(dr.index);
          } else {
            armKey('X');
          }
        }
      }
      return;
    }

    // Diff Tree focus shortcuts.
    if (ev.key === 'ArrowDown' || ev.key === 'j') {
      ev.preventDefault();
      stepTreeRow(1);
    } else if (ev.key === 'ArrowUp' || ev.key === 'k') {
      ev.preventDefault();
      stepTreeRow(-1);
    } else if (ev.key === 'ArrowRight' || ev.key === 'l' || (ev.key === 'Enter' && !isInteractiveControl(document.activeElement))) {
      ev.preventDefault();
      if (!ui.treeCursor) {
        stepTreeRow(0);
        return;
      }
      if (ui.treeCursor.kind === 'area') {
        const areaIdx = ui.treeCursor.areaIdx;
        const area = (st.areas || []).find((a) => a.index === areaIdx);
        if (!area) return;
        if (!ui.openAreas.has(areaIdx)) {
          ui.openAreas.add(areaIdx);
          render();
        } else {
          const rows = visibleTreeRows();
          const firstChild = rows.find((r) => r.kind === 'change' && r.areaIdx === areaIdx);
          if (firstChild) {
            jumpToChange(areaIdx, firstChild.changeId, 'tree');
          }
        }
      } else if (ui.activeChangeId) {
        ui.diffFocus = 'code';
        render();
        if (!ui.changeCache || ui.changeCache.id !== ui.activeChangeId) {
          loadChange(ui.activeChangeId, false);
        } else {
          setCodeCursor(ui.codeLineCursor, true);
        }
      }
    } else if (ev.key === 'ArrowLeft' || ev.key === 'h') {
      ev.preventDefault();
      if (!ui.treeCursor) return;
      if (ui.treeCursor.kind === 'change') {
        ui.treeCursor = { kind: 'area', areaIdx: ui.treeCursor.areaIdx };
        ui.diffFocus = 'tree';
        document.body.dataset.diffFocus = 'tree';
        render();
        scrollSidebarToCursor();
      } else {
        ui.openAreas.delete(ui.treeCursor.areaIdx);
        render();
      }
    } else if ((ev.key === 'c' || ev.key === 'S') && !st.is_commit && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId) {
      ev.preventDefault();
      const targetId = ui.activeChangeId;
      const asSuggestion = ev.key === 'S';
      ui.diffFocus = 'code';
      render();
      if (!ui.changeCache || ui.changeCache.id !== targetId) {
        loadChange(targetId, false).then(() => {
          if (ui.activeChangeId === targetId && ui.changeCache && ui.changeCache.id === targetId && !ui.changeError) {
            openComposerAtCursor(asSuggestion);
          }
        });
      } else {
        openComposerAtCursor(asSuggestion);
      }
    }
  }

  function wireSidebarResize() {
    let dragging = false;
    els.splitHandle.addEventListener('pointerdown', (ev) => {
      dragging = true;
      els.splitHandle.classList.add('is-dragging');
      els.splitHandle.setPointerCapture(ev.pointerId);
    });
    els.splitHandle.addEventListener('pointermove', (ev) => {
      if (!dragging) return;
      setSidebarWidth(ev.clientX);
    });
    const end = () => {
      dragging = false;
      els.splitHandle.classList.remove('is-dragging');
    };
    els.splitHandle.addEventListener('pointerup', end);
    els.splitHandle.addEventListener('pointercancel', end);
    els.splitHandle.addEventListener('dblclick', () => setSidebarWidth(330));
    els.splitHandle.addEventListener('keydown', (ev) => {
      const cur = Number(els.splitHandle.getAttribute('aria-valuenow')) || 330;
      if (ev.key === 'ArrowLeft') {
        ev.preventDefault();
        ev.stopPropagation();
        setSidebarWidth(cur - 20);
      } else if (ev.key === 'ArrowRight') {
        ev.preventDefault();
        ev.stopPropagation();
        setSidebarWidth(cur + 20);
      } else if (ev.key === 'Home') {
        ev.preventDefault();
        ev.stopPropagation();
        setSidebarWidth(250);
      } else if (ev.key === 'End') {
        ev.preventDefault();
        ev.stopPropagation();
        setSidebarWidth(540);
      }
    });
  }

  function bindElements() {
    els.topbarMeta = document.getElementById('topbar-meta');
    els.topbarPRNav = document.getElementById('topbar-pr-nav');
    els.btnBrand = document.getElementById('btn-brand');
    els.btnInbox = document.getElementById('btn-inbox');
    els.btnToggleSidebar = document.getElementById('btn-toggle-sidebar');
    els.tabMap = document.getElementById('tab-map');
    els.tabDiff = document.getElementById('tab-diff');
    els.btnRefresh = document.getElementById('btn-refresh');
    els.btnAbout = document.getElementById('btn-about');
    els.about = document.getElementById('about');
    els.aboutBody = document.getElementById('about-body');
    els.btnOverview = document.getElementById('btn-overview');
    els.btnReview = document.getElementById('btn-review');
    els.draftBadge = document.getElementById('draft-badge');
    els.btnApprove = document.getElementById('btn-approve');
    els.btnTheme = document.getElementById('btn-theme');
    els.btnHelp = document.getElementById('btn-help');
    els.goalBar = document.getElementById('goal-bar');
    els.goalText = document.getElementById('goal-text');
    els.btnGoalExpand = document.getElementById('btn-goal-expand');
    els.goalStatus = document.getElementById('goal-status');
    els.noticeBar = document.getElementById('notice-bar');
    els.noticeText = document.getElementById('notice-text');
    els.btnDismissNotice = document.getElementById('btn-dismiss-notice');
    els.viewBoot = document.getElementById('view-boot');
    els.viewInbox = document.getElementById('view-inbox');
    els.viewMap = document.getElementById('view-map');
    els.viewDiff = document.getElementById('view-diff');
    els.btnToggleAreas = document.getElementById('btn-toggle-areas');
    els.sidebarFocusPill = document.getElementById('sidebar-focus-pill');
    els.sidebarAreaRail = document.getElementById('sidebar-area-rail');
    els.sidebarOverviewStrip = document.getElementById('sidebar-overview-strip');
    els.diffFilter = document.getElementById('diff-filter');
    els.toggleUnreviewed = document.getElementById('toggle-unreviewed');
    els.sidebarProgress = document.getElementById('sidebar-progress');
    els.sidebarTree = document.getElementById('sidebar-tree');
    els.splitHandle = document.getElementById('split-handle');
    els.codePane = document.getElementById('code-pane');
    els.keybar = document.getElementById('keybar');
    els.overlayScrim = document.getElementById('overlay-scrim');
    els.reviewDrawer = document.getElementById('review-drawer');
    els.drawerSub = document.getElementById('drawer-sub');
    els.drawerBody = document.getElementById('drawer-body');
    els.drawerError = document.getElementById('drawer-error');
    els.drawerSuccess = document.getElementById('drawer-success');
    els.reviewSummary = document.getElementById('review-summary');
    els.summaryHint = document.getElementById('summary-hint');
    els.verdictApprove = document.getElementById('verdict-approve');
    els.verdictApproveWrap = document.getElementById('verdict-approve-wrap');
    els.btnCloseDrawer = document.getElementById('btn-close-drawer');
    els.btnSubmitReview = document.getElementById('btn-submit-review');
    els.helpPopover = document.getElementById('shortcuts-popover');
    els.btnCloseHelp = document.getElementById('btn-close-help');
    els.toast = document.getElementById('toast');
    els.toastMsg = document.getElementById('toast-msg');
    els.toastDismiss = document.getElementById('toast-dismiss');
  }

  function wireEvents() {
    let leavingToInbox = false;
    const goInbox = async () => {
      if (leavingToInbox) return;
      if (ui.state && ui.state.screen === 'inbox') {
        await fetchInbox();
        return;
      }
      leavingToInbox = true;
      els.btnInbox.disabled = true;
      try {
        applyState(await api('/api/inbox/show', { method: 'POST' }));
        setDrawerOpen(false);
        ui.openError = '';
        ui.inboxLoading = true;
        render();
        await fetchInbox();
      } catch (err) {
        showToast(err.message, 'error');
      } finally {
        leavingToInbox = false;
        els.btnInbox.disabled = false;
      }
    };

    els.btnBrand.addEventListener('click', goInbox);
    els.btnInbox.addEventListener('click', goInbox);
    els.btnToggleSidebar.addEventListener('click', toggleSidebar);
    els.tabMap.addEventListener('click', () => {
      ui.prTab = 'map';
      ui.visualAnchor = null;
      render();
    });
    els.tabDiff.addEventListener('click', () => {
      ui.prTab = 'diff';
      render();
      if (ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId) {
        loadChange(ui.activeChangeId, true);
      }
    });
    els.btnAbout.addEventListener('click', openAbout);
    els.btnRefresh.addEventListener('click', async () => {
      els.btnRefresh.disabled = true;
      els.btnRefresh.textContent = '';
      els.btnRefresh.append(el('span', { class: 'spinner' }), ' Refreshing...');
      try {
        const prevParsing = ui.state ? ui.state.parsing : false;
        const prevAreaCount = ui.state && ui.state.areas ? ui.state.areas.length : 0;
        const prevOverviewRunning = isOverviewRunning(ui.state);
        const prevOverviewReady = Boolean(ui.state && ui.state.overview_ready);
        const prevAreaSig = areaSignature(ui.state);
        const prevActiveId = ui.activeChangeId;
        const next = await api('/api/pr/refresh', { method: 'POST' });
        const changed = applyState(next);
        if (changed === null) return;
        let areasRegrouped = false;
        if (next.screen === 'pr') {
          if (changed) {
            initPRTree(next);
          } else {
            areasRegrouped = reconcileAfterStateUpdate(next, prevParsing, prevAreaCount, prevOverviewRunning, prevOverviewReady, prevAreaSig);
          }
          await loadDraft();
        }
        showToast('Refreshed from GitHub', 'ok');
        const keepInline = !changed && isInlineEditing();
        const keepDrawer = !changed && ui.drawerEditIdx >= 0;
        render({ preserveCodePane: keepInline, preserveDrawerEdit: keepDrawer });
        if (areasRegrouped && ui.prTab === 'diff') {
          scrollSidebarToCursor();
        }
        if (next.screen === 'pr' && ui.prTab === 'diff' && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId) {
          if (keepInline) {
            ui.changeStale = true;
          } else {
            await loadChange(ui.activeChangeId, !changed && ui.activeChangeId === prevActiveId);
          }
        }
      } catch (err) {
        showToast(err.message, 'error');
      } finally {
        els.btnRefresh.disabled = false;
        els.btnRefresh.textContent = 'Refresh';
      }
    });
    els.btnOverview.addEventListener('click', triggerOverview);
    els.btnGoalExpand.addEventListener('click', () => {
      ui.goalExpanded = !ui.goalExpanded;
      if (ui.state) renderGoalBar(ui.state);
    });
    els.btnToggleAreas.addEventListener('click', () => {
      const areaRows = visibleTreeRows().filter((r) => r.kind === 'area');
      const allOpen = areaRows.every((r) => ui.openAreas.has(r.areaIdx));
      if (allOpen) {
        ui.openAreas.clear();
        if (ui.treeCursor && ui.treeCursor.kind === 'change') {
          ui.treeCursor = { kind: 'area', areaIdx: ui.treeCursor.areaIdx };
          ui.diffFocus = 'tree';
          document.body.dataset.diffFocus = 'tree';
        }
      } else {
        for (const r of areaRows) ui.openAreas.add(r.areaIdx);
      }
      render();
    });
    els.btnReview.addEventListener('click', () => (ui.drawerOpen ? closeDrawer() : setDrawerOpen(true)));
    els.btnCloseDrawer.addEventListener('click', closeDrawer);
    els.btnApprove.addEventListener('click', handleApproveAction);
    els.btnTheme.addEventListener('click', toggleColorMode);
    els.btnHelp.addEventListener('click', () => setHelpOpen(!ui.helpOpen));
    els.btnCloseHelp.addEventListener('click', () => setHelpOpen(false));
    els.overlayScrim.addEventListener('click', () => {
      if (ui.drawerOpen) closeDrawer();
      if (ui.helpOpen) setHelpOpen(false);
    });
    els.btnDismissNotice.addEventListener('click', () => {
      ui.noticeDismissedKey = els.noticeBar.dataset.noticeKey || '';
      els.noticeBar.hidden = true;
    });
    els.toastDismiss.addEventListener('click', () => {
      clearTimeout(ui.toastTimer);
      els.toast.hidden = true;
    });
    els.diffFilter.addEventListener('input', (ev) => {
      const prevId = ui.activeChangeId;
      ui.diffFilter = ev.target.value;
      reconcileTreeCursor(false);
      renderSidebar();
      if (ui.prTab === 'diff' && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId && ui.activeChangeId !== prevId) {
        loadChange(ui.activeChangeId, false);
      } else if (ui.prTab === 'diff' && ui.treeCursor && ui.treeCursor.kind === 'area') {
        renderCodePane();
      }
    });
    els.toggleUnreviewed.addEventListener('change', (ev) => {
      const st = ui.state;
      const prevId = ui.activeChangeId;
      ui.unreviewedOnly = ev.target.checked;
      let jumped = false;
      if (st && ui.unreviewedOnly && ui.activeChangeId && st.changes[ui.activeChangeId] && st.changes[ui.activeChangeId].reviewed) {
        jumped = stepUnreviewed(1);
      }
      reconcileTreeCursor(false);
      render();
      if (!jumped && ui.prTab === 'diff' && ui.treeCursor && ui.treeCursor.kind === 'change' && ui.activeChangeId && ui.activeChangeId !== prevId) {
        loadChange(ui.activeChangeId, false);
      }
    });
    els.reviewSummary.addEventListener('input', () => {
      updateSummaryHint('Saving...');
      clearTimeout(ui.summarySaveTimer);
      ui.summarySaveTimer = setTimeout(saveSummary, 700);
    });
    els.reviewSummary.addEventListener('blur', saveSummary);
    els.reviewSummary.addEventListener('keydown', (ev) => {
      if ((ev.metaKey || ev.ctrlKey) && ev.key === 'Enter') {
        ev.preventDefault();
        submitReview();
      }
    });
    els.reviewDrawer.querySelectorAll('input[name="review-event"]').forEach((radio) => {
      radio.addEventListener('change', () => updateSummaryHint());
    });
    els.btnSubmitReview.addEventListener('click', submitReview);
    document.addEventListener('keydown', handleKeydown);
    window.addEventListener('beforeunload', (ev) => { if (typedWords()) ev.preventDefault(); });
    window.addEventListener('pagehide', () => {
      if (ui.sse) {
        ui.sse.close();
        ui.sse = null;
      }
    });
    wireSidebarResize();
  }

  document.addEventListener('DOMContentLoaded', () => {
    initColorMode();
    bindElements();
    initSidebar();
    wireEvents();
    if (window.ResizeObserver && els.goalBar) {
      new ResizeObserver(syncGoalExpand).observe(els.goalBar);
    }
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(syncGoalExpand);
    }
    refreshState().then(connectEvents);
  });
})();

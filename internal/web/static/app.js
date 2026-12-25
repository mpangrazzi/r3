(() => {
  'use strict';

  const ui = {
    state: null,
    bootError: '',
    prTab: 'map',
    diffMode: localStorage.getItem('r3_diff_mode') === 'split' ? 'split' : 'unified',
    sidebarCollapsed: localStorage.getItem('r3_sidebar_collapsed') === '1' || window.innerWidth <= 900,
    inboxTab: 'prs',
    inboxFilter: '',
    inboxData: null,
    inboxLoading: false,
    inboxSelectedIdx: -1,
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
    drawerEditIdx: -1,
    drawerEditBody: '',
    drawerEditSuggestion: null,
    drawerEditUseSuggestion: false,
    summarySaveTimer: null,
    deletingDraft: false,
    approveArmed: false,
    approveTimer: null,
    toastTimer: null,
    helpOpen: false,
    lastFocusBeforeOverlay: null,
    openError: '',
    noticeDismissedKey: '',
    sseDisconnected: false,
    pendingScrollLine: null,
    sse: null,
    refreshingState: false,
    queuedRefresh: false,
  };

  const els = {};

  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v === null || v === undefined || v === false) continue;
        if (k === 'class') node.className = v;
        else if (k === 'text') node.textContent = v;
        else if (k === 'checked') node.checked = Boolean(v);
        else if (k === 'disabled') node.disabled = Boolean(v);
        else if (k === 'value') node.value = String(v);
        else if (k === 'title') node.title = String(v);
        else if (k.startsWith('on') && typeof v === 'function') {
          node.addEventListener(k.slice(2), v);
        } else {
          node.setAttribute(k, v === true ? '' : String(v));
        }
      }
    }
    for (const child of children.flat()) {
      if (child === null || child === undefined || child === false) continue;
      node.appendChild(typeof child === 'string' ? document.createTextNode(child) : child);
    }
    return node;
  }

  function initColorMode() {
    const saved = localStorage.getItem('r3_theme');
    const prefersLight = window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;
    const mode = saved === 'light' || saved === 'dark' ? saved : (prefersLight ? 'light' : 'dark');
    document.documentElement.dataset.mode = mode;
  }

  function toggleColorMode() {
    const next = document.documentElement.dataset.mode === 'light' ? 'dark' : 'light';
    document.documentElement.dataset.mode = next;
    localStorage.setItem('r3_theme', next);
  }

  function setSidebarWidth(w) {
    const clamped = Math.min(520, Math.max(240, Math.round(w)));
    document.documentElement.style.setProperty('--sidebar-w', clamped + 'px');
    localStorage.setItem('r3_sidebar_w', String(clamped));
    if (els.splitHandle) els.splitHandle.setAttribute('aria-valuenow', String(clamped));
  }

  function initSidebar() {
    const saved = Number(localStorage.getItem('r3_sidebar_w'));
    if (Number.isFinite(saved) && saved >= 240 && saved <= 520) {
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

  function toggleSidebar() {
    ui.sidebarCollapsed = !ui.sidebarCollapsed;
    localStorage.setItem('r3_sidebar_collapsed', ui.sidebarCollapsed ? '1' : '0');
    applySidebarCollapsed();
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

  const richMarkRe = /<good>(.*?)<\/good>|<warn>(.*?)<\/warn>|<risk>(.*?)<\/risk>|\*\*(\S(?:[^*]*?\S)?)\*\*/g;
  const wordCharRe = /[\p{L}\p{N}_]/u;

  function renderRich(text) {
    const frag = document.createDocumentFragment();
    if (!text) return frag;
    const s = String(text);
    const re = new RegExp(richMarkRe.source, 'g');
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
        frag.appendChild(el('span', { class: 'rich-good' }, renderRich(m[1])));
      } else if (m[2] !== undefined) {
        frag.appendChild(el('span', { class: 'rich-warn' }, renderRich(m[2])));
      } else if (m[3] !== undefined) {
        frag.appendChild(el('span', { class: 'rich-risk' }, renderRich(m[3])));
      } else {
        frag.appendChild(el('strong', null, renderRich(m[4])));
      }
      plain = end;
    }
    if (plain < s.length) {
      frag.appendChild(document.createTextNode(s.slice(plain)));
    }
    return frag;
  }

  function applyState(st) {
    const prev = ui.state;
    const prevScreen = prev ? prev.screen : '';
    const prevRepo = prev ? prev.repo : '';
    const prevPR = prev && prev.pr ? prev.pr.number : 0;
    const prevHead = prev ? prev.head_sha : '';
    const nextScreen = st ? st.screen : '';
    const nextRepo = st ? st.repo : '';
    const nextPR = st && st.pr ? st.pr.number : 0;
    const nextHead = st ? st.head_sha : '';
    const changed = nextScreen !== 'pr' || prevScreen !== nextScreen || prevRepo !== nextRepo || prevPR !== nextPR || prevHead !== nextHead;
    if (changed) {
      disarmApprove();
      ui.inlineDraft = null;
      ui.inlineReply = null;
      ui.inlineReplyBody = '';
      ui.drawerEditIdx = -1;
      ui.changeCache = null;
      ui.changeError = '';
      ui.noticeDismissedKey = '';
    }
    ui.state = st;
    ui.bootError = '';
    return changed;
  }

  function isInlineEditing() {
    return Boolean(ui.inlineDraft || ui.inlineReply);
  }

  async function refreshState() {
    if (ui.refreshingState) {
      ui.queuedRefresh = true;
      return;
    }
    ui.refreshingState = true;
    try {
      const st = await api('/api/state');
      const prChanged = applyState(st);

      if (st.screen === 'pr') {
        if (prChanged) {
          ui.openAreas = new Set();
          if (st.areas.length > 0) ui.openAreas.add(st.areas[0].index);
          ui.activeChangeId = firstVisibleChangeId(st);
        } else if (!ui.activeChangeId || !st.changes[ui.activeChangeId]) {
          ui.activeChangeId = firstVisibleChangeId(st);
          ui.changeCache = null;
        }
        await loadDraft();
        render({ preserveCodePane: !prChanged && isInlineEditing(), preserveDrawerEdit: !prChanged && ui.drawerEditIdx >= 0 });
        if (ui.prTab === 'diff' && ui.activeChangeId && !isInlineEditing()) {
          await loadChange(ui.activeChangeId, !prChanged);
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
      ui.inboxSelectedIdx = -1;
    } catch (err) {
      ui.inboxData = { has_repo: false, bare: false, repo: '', sections: [], commits: [], error: err.message };
    } finally {
      ui.inboxLoading = false;
      renderInbox();
    }
  }

  async function loadChange(id, preserveScroll) {
    if (!id) {
      ui.changeCache = null;
      ui.changeLoading = false;
      ui.changeError = '';
      renderCodePane();
      return;
    }
    const prevScroll = preserveScroll && els.codePane.querySelector('.diff-scroll');
    const scrollTop = prevScroll ? prevScroll.scrollTop : 0;
    const switching = !ui.changeCache || ui.changeCache.id !== id;
    ui.changeError = '';
    if (switching) {
      ui.changeLoading = true;
      renderCodePane();
    }
    try {
      const detail = await api('/api/change?id=' + encodeURIComponent(id));
      if (ui.activeChangeId !== id) return;
      ui.changeCache = detail;
      ui.changeLoading = false;
      ui.changeError = '';
      renderCodePane();
      if (ui.pendingScrollLine !== null) {
        const target = els.codePane.querySelector(`[data-line-index="${ui.pendingScrollLine}"]`);
        if (target) target.scrollIntoView({ block: 'center' });
        ui.pendingScrollLine = null;
      } else if (preserveScroll) {
        const sc = els.codePane.querySelector('.diff-scroll');
        if (sc) sc.scrollTop = scrollTop;
      }
    } catch (err) {
      if (ui.activeChangeId !== id) return;
      ui.changeLoading = false;
      ui.changeError = err.message;
      renderCodePane();
      showToast(err.message, 'error');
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

  function visibleChangeIds() {
    const st = ui.state;
    if (!st || !st.areas) return [];
    const q = ui.diffFilter.trim().toLowerCase();
    const ids = [];
    for (const area of st.areas) {
      for (const id of area.change_ids) {
        const c = st.changes[id];
        if (!c) continue;
        if (ui.unreviewedOnly && (c.reviewed || area.noise || c.noise)) continue;
        if (q && !fuzzyMatch(q, `${c.symbol} ${c.file} ${area.title}`)) continue;
        ids.push(id);
      }
    }
    return ids;
  }

  function areaOfChange(changeId) {
    const st = ui.state;
    if (!st || !st.areas) return -1;
    for (const a of st.areas) {
      if (a.change_ids.includes(changeId)) return a.index;
    }
    return -1;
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
      ui.lastFocusBeforeOverlay = document.activeElement;
      setDrawerError('');
      els.drawerSuccess.hidden = true;
    }
    renderDrawer();
    els.helpPopover.hidden = !ui.helpOpen;
    els.btnHelp.setAttribute('aria-expanded', String(ui.helpOpen));
    els.btnReview.setAttribute('aria-expanded', String(ui.drawerOpen));
    syncScrim();
    if (ui.drawerOpen && !wasOpen) {
      els.btnCloseDrawer.focus();
    } else if (!ui.drawerOpen && wasOpen && ui.lastFocusBeforeOverlay && ui.lastFocusBeforeOverlay.focus) {
      ui.lastFocusBeforeOverlay.focus();
      ui.lastFocusBeforeOverlay = null;
    }
  }

  function setHelpOpen(open) {
    const wasOpen = ui.helpOpen;
    ui.helpOpen = Boolean(open);
    if (ui.helpOpen && !wasOpen) {
      ui.drawerOpen = false;
      ui.lastFocusBeforeOverlay = document.activeElement;
    }
    renderDrawer();
    els.helpPopover.hidden = !ui.helpOpen;
    els.btnHelp.setAttribute('aria-expanded', String(ui.helpOpen));
    els.btnReview.setAttribute('aria-expanded', String(ui.drawerOpen));
    syncScrim();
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

    els.viewBoot.hidden = true;
    syncDocumentTitle(st);
    renderTopbar(st);
    renderGoalBar(st);
    renderNotice(st);

    const onInbox = st.screen === 'inbox';
    document.body.dataset.view = onInbox ? 'inbox' : ui.prTab;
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
  }

  function renderTopbar(st) {
    els.topbarMeta.textContent = '';
    els.topbarMeta.appendChild(el('span', { class: 'repo-crumb', text: st.repo || 'Local review' }));

    const onPR = st.screen === 'pr' && st.pr;
    els.btnInbox.hidden = !onPR;
    els.topbarPRNav.hidden = !onPR;
    els.btnToggleSidebar.hidden = !onPR || ui.prTab !== 'diff';
    els.btnRefresh.hidden = !onPR || st.is_commit;
    els.btnOverview.hidden = !onPR || !st.llm_enabled;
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

      const running = Boolean(st.overview_status && st.overview_status.includes('writing'));
      els.btnOverview.disabled = st.parsing || running;
      els.btnOverview.textContent = '';
      if (running) {
        els.btnOverview.append(el('span', { class: 'spinner' }), ' Writing...');
      } else {
        els.btnOverview.textContent = 'Write Overview';
      }

      els.draftBadge.textContent = String(st.draft_count || 0);
      els.draftBadge.className = 'badge-count' + (st.draft_count > 0 ? ' has-items' : '');

      const isAuthor = Boolean(st.pr.viewer_did_author);
      els.btnApprove.disabled = isAuthor;
      if (isAuthor) {
        els.btnApprove.title = 'GitHub does not let the author approve their own PR';
        els.btnApprove.textContent = 'Approve';
        els.btnApprove.className = 'btn btn-primary btn-sm';
      } else if (ui.approveArmed) {
        els.btnApprove.title = 'Click again to approve this PR on GitHub';
        els.btnApprove.textContent = 'Confirm Approve?';
        els.btnApprove.className = 'btn btn-confirm btn-sm';
      } else {
        els.btnApprove.title = st.draft_count > 0
          ? `Approve with ${st.draft_count} Draft Comment${st.draft_count === 1 ? '' : 's'}`
          : 'Approve this PR on GitHub';
        els.btnApprove.textContent = 'Approve';
        els.btnApprove.className = 'btn btn-primary btn-sm';
      }
    }
  }

  function isOverviewFailure(st) {
    return Boolean(st && st.overview_status && /fail|error/i.test(st.overview_status));
  }

  function renderGoalBar(st) {
    if (st.screen !== 'pr') {
      els.goalBar.hidden = true;
      return;
    }
    els.goalBar.hidden = false;
    els.goalText.textContent = '';
    els.goalText.appendChild(renderRich(st.goal || (st.pr ? st.pr.title : '')));
    els.goalStatus.textContent = '';
    if (st.parsing) {
      els.goalStatus.append(el('span', { class: 'spinner' }), ' Parsing symbols...');
    } else if (st.overview_status && !isOverviewFailure(st)) {
      if (st.overview_status.includes('writing')) {
        els.goalStatus.append(el('span', { class: 'spinner' }), ' ' + st.overview_status);
      } else {
        els.goalStatus.textContent = st.overview_status;
      }
    } else if (ui.prTab === 'map' && st.progress && st.progress.total > 0) {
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
      ui.openTargetValue = '';
      applyState(next);
      ui.prTab = 'map';
      ui.openAreas = new Set();
      if (next.areas && next.areas.length > 0) ui.openAreas.add(next.areas[0].index);
      ui.activeChangeId = firstVisibleChangeId(next);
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
          : 'No local git clone detected in the launch directory. Paste any GitHub PR URL or owner/repo#N to review it directly.',
      }),
      openForm,
      ui.openError ? el('div', { class: 'open-error', id: errorId, role: 'alert', text: ui.openError }) : null
    ));

    const data = ui.inboxData;
    if (!data && (ui.inboxLoading || (ui.state && ui.state.repo))) {
      inner.appendChild(el('div', { class: 'boot-inner' },
        el('div', { class: 'skeleton skeleton-row' }),
        el('div', { class: 'skeleton skeleton-row' }),
        el('div', { class: 'skeleton skeleton-row' }),
        el('div', { class: 'skeleton skeleton-row' })
      ));
      els.viewInbox.appendChild(inner);
      return;
    }

    if (!data || !data.has_repo) {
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
        ui.inboxSelectedIdx = -1;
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
        onclick: () => { ui.inboxTab = 'prs'; ui.inboxSelectedIdx = -1; renderInbox(); },
      }, 'Pull Requests'),
      !data.bare ? el('button', {
        type: 'button',
        role: 'tab',
        class: 'seg-btn',
        'aria-selected': String(ui.inboxTab === 'commits'),
        'aria-controls': 'inbox-list-panel',
        onclick: () => { ui.inboxTab = 'commits'; ui.inboxSelectedIdx = -1; renderInbox(); },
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

    let renderedCount = 0;
    for (const sec of (data.sections || [])) {
      const items = (sec.items || []).filter((it) => !q || fuzzyMatch(q, `#${it.number} ${it.title} @${it.author} ${it.status} ${it.is_bot ? 'bot' : ''}`));
      if (items.length === 0) continue;
      renderedCount += items.length;
      const list = el('div', { class: 'inbox-list' });
      for (const it of items) {
        const idx = flatIdx++;
        const targetStr = String(it.number);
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
            el('span', { class: 'inbox-num', text: '#' + it.number }),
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

    if (renderedCount === 0) {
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
    ui.inboxSelectedIdx = ui.inboxSelectedIdx < 0
      ? (delta > 0 ? 0 : rows.length - 1)
      : (ui.inboxSelectedIdx + delta + rows.length) % rows.length;
    rows.forEach((row, i) => row.classList.toggle('is-selected', i === ui.inboxSelectedIdx));
    rows[ui.inboxSelectedIdx].scrollIntoView({ block: 'nearest' });
  }

  function areaDelta(area, st) {
    let add = 0;
    let del = 0;
    for (const id of (area.change_ids || [])) {
      const c = st.changes && st.changes[id];
      if (!c) continue;
      add += c.add || 0;
      del += c.del || 0;
    }
    return { add, del };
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

    const headerMeta = [];
    if (st.pr && st.pr.files > 0) {
      headerMeta.push(`${st.pr.files} file${st.pr.files === 1 ? '' : 's'}`);
    }
    if (st.progress && st.progress.total > 0) {
      headerMeta.push(`${st.progress.done}/${st.progress.total} Reviewed`);
    }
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
          nextUnreviewed();
        } else {
          const first = firstVisibleChangeId(st);
          if (first) jumpToArea(areaOfChange(first), first);
        }
      },
    }, hasUnreviewed && st.progress.done > 0 ? 'Next unreviewed' : 'Start reviewing');

    inner.appendChild(el('div', { class: 'map-header' },
      el('div', { class: 'map-header-left' },
        el('h1', { class: 'map-title', text: `${nonNoise.length} Code Area${nonNoise.length === 1 ? '' : 's'}` }),
        el('p', { class: 'map-subtitle', text: headerMeta.join(' · ') })
      ),
      el('div', { class: 'map-header-actions' }, startBtn)
    ));

    if (st.overview_ask && st.llm_enabled && !st.parsing) {
      const running = Boolean(st.overview_status && st.overview_status.includes('writing'));
      inner.appendChild(el('div', { class: 'overview-callout' },
        el('span', { text: 'Grouped deterministically by file and symbol. Generate an Overview for intent-based Code Areas and roles.' }),
        el('button', {
          type: 'button',
          class: 'btn btn-secondary btn-sm',
          disabled: running,
          onclick: () => triggerOverview(),
        }, running ? [el('span', { class: 'spinner' }), 'Writing...'] : 'Write Overview')
      ));
    }

    const edgesByArea = new Map();
    for (const e of (st.graph || [])) {
      if (!edgesByArea.has(e.from)) edgesByArea.set(e.from, []);
      edgesByArea.get(e.from).push({ dir: 'out', edge: e });
      if (!edgesByArea.has(e.to)) edgesByArea.set(e.to, []);
      edgesByArea.get(e.to).push({ dir: 'in', edge: e });
    }

    const areaList = el('div', { class: 'area-list' });
    nonNoise.forEach((area, displayIdx) => {
      areaList.appendChild(buildAreaRow(area, displayIdx + 1, edgesByArea.get(area.index) || [], st));
    });
    inner.appendChild(areaList);

    if (noiseAreas.length > 0) {
      const noiseCount = noiseAreas.reduce((sum, a) => sum + a.change_ids.length, 0);
      const details = el('details', { class: 'noise-details' },
        el('summary', { text: `Noise (${noiseCount} Change${noiseCount === 1 ? '' : 's'} set aside)` })
      );
      const noiseList = el('div', { class: 'area-list' });
      for (const area of noiseAreas) {
        noiseList.appendChild(buildAreaRow(area, '', [], st));
      }
      details.appendChild(noiseList);
      inner.appendChild(details);
    }

    els.viewMap.appendChild(inner);
  }

  function buildAreaRow(area, numLabel, links, st) {
    const firstId = area.change_ids[0];
    const delta = areaDelta(area, st);
    const openArea = () => jumpToArea(area.index, firstId);
    const row = el('div', {
      class: 'area-row',
      onclick: (ev) => {
        if (ev.target && ev.target.closest('button')) return;
        openArea();
      },
    },
      el('div', { class: 'area-row-top' },
        el('button', {
          type: 'button',
          class: 'area-title-btn',
          onclick: openArea,
        },
        numLabel !== '' ? el('span', { class: 'area-index', text: String(numLabel) }) : null,
        el('span', { class: 'area-name', text: area.title })
        ),
        el('div', { class: 'area-meta' },
          area.risky ? el('span', { class: 'pill pill-risk', text: 'risk' }) : null,
          area.raised_signals > 0 ? el('span', { class: 'pill pill-warn', text: `${area.raised_signals} signal${area.raised_signals === 1 ? '' : 's'} over` }) : null,
          (delta.add > 0 || delta.del > 0) ? el('span', { class: 'stat-pair' },
            el('span', { class: 'stat-add', text: '+' + delta.add }),
            el('span', { class: 'stat-del', text: '-' + delta.del })
          ) : null,
          !area.noise && !st.parsing && area.total > 0
            ? renderProgress(area.done, area.total)
            : el('span', { class: 'pill pill-mono', text: `${area.change_ids.length} change${area.change_ids.length === 1 ? '' : 's'}` })
        )
      ),
      area.summary ? el('p', { class: 'area-summary' }, renderRich(area.summary)) : null,
      area.why ? el('p', { class: 'area-why' },
        el('span', { class: 'area-why-label', text: 'Why' }),
        renderRich(area.why)
      ) : null
    );

    if (links.length > 0) {
      const chips = el('div', { class: 'area-chips' });
      const shown = links.slice(0, 8);
      for (const item of shown) {
        const otherIdx = item.dir === 'out' ? item.edge.to : item.edge.from;
        const otherArea = st.areas.find((a) => a.index === otherIdx);
        if (!otherArea) continue;
        const arrow = item.dir === 'out' ? '→' : '←';
        const txt = `${arrow} ${item.edge.kind} ${otherArea.title} (${item.edge.count})`;
        chips.appendChild(el('button', {
          type: 'button',
          class: 'chip-link' + (item.edge.semantic ? ' is-semantic' : ''),
          title: item.edge.label || txt,
          onclick: (ev) => {
            ev.stopPropagation();
            jumpToArea(otherArea.index, otherArea.change_ids[0]);
          },
        }, txt));
      }
      if (links.length > shown.length) {
        chips.appendChild(el('span', { class: 'pill pill-mono', text: `+${links.length - shown.length} more` }));
      }
      row.appendChild(chips);
    }
    return row;
  }

  function jumpToArea(areaIdx, changeId) {
    ui.prTab = 'diff';
    if (areaIdx >= 0) ui.openAreas.add(areaIdx);
    if (changeId) ui.activeChangeId = changeId;
    render();
    if (ui.activeChangeId) loadChange(ui.activeChangeId, false);
  }

  function renderSidebar() {
    const st = ui.state;
    els.diffFilter.value = ui.diffFilter;
    els.toggleUnreviewed.checked = ui.unreviewedOnly;

    els.sidebarProgress.textContent = '';
    if (st.parsing) {
      els.sidebarProgress.textContent = 'Parsing...';
    } else if (st.progress && st.progress.total > 0) {
      els.sidebarProgress.appendChild(renderProgress(st.progress.done, st.progress.total));
    }

    els.sidebarTree.textContent = '';
    const q = ui.diffFilter.trim().toLowerCase();
    let shownAny = false;

    for (const area of (st.areas || [])) {
      const items = area.change_ids
        .map((id) => st.changes[id])
        .filter((c) => {
          if (!c) return false;
          if (ui.unreviewedOnly && (c.reviewed || area.noise || c.noise)) return false;
          if (q && !fuzzyMatch(q, `${c.symbol} ${c.file} ${area.title}`)) return false;
          return true;
        });

      if (items.length === 0) continue;
      shownAny = true;

      const isOpen = q ? true : ui.openAreas.has(area.index);
      const group = el('div', { class: 'tree-group' });
      group.appendChild(el('button', {
        type: 'button',
        class: 'tree-area-btn',
        'aria-expanded': String(isOpen),
        onclick: () => {
          if (ui.openAreas.has(area.index)) ui.openAreas.delete(area.index);
          else ui.openAreas.add(area.index);
          renderSidebar();
        },
      },
      el('span', { class: 'tree-area-left' },
        el('span', { class: 'tree-caret', text: isOpen ? '▾' : '▸' }),
        el('span', { class: 'tree-area-title', text: area.title })
      ),
      el('span', {
        class: 'tree-area-count',
        text: area.noise ? String(items.length) : `${area.done}/${area.total}`,
      })));

      if (isOpen) {
        for (const c of items) {
          const active = c.id === ui.activeChangeId;
          const parts = splitPath(c.file || '');
          group.appendChild(el('button', {
            type: 'button',
            class: 'tree-change-btn' + (active ? ' is-active' : ''),
            'data-change-id': c.id,
            'aria-current': active ? 'true' : null,
            onclick: () => selectChange(c.id),
          },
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
            c.reviewed ? el('span', { class: 'check-mark', text: '✓', title: 'Reviewed', 'aria-label': 'Reviewed' }) : null
          )));
        }
      }
      els.sidebarTree.appendChild(group);
    }

    if (!shownAny) {
      els.sidebarTree.appendChild(el('div', { class: 'empty-state is-compact' },
        el('p', {
          class: 'empty-body',
          text: ui.unreviewedOnly && !q ? 'All Changes are marked Reviewed.' : 'No Changes match this filter.',
        }),
        el('button', {
          type: 'button',
          class: 'btn btn-secondary btn-xs',
          onclick: () => {
            ui.diffFilter = '';
            ui.unreviewedOnly = false;
            renderSidebar();
          },
        }, 'Clear filters')
      ));
    }
  }

  function selectChange(id) {
    if (!id) return;
    ui.activeChangeId = id;
    const areaIdx = areaOfChange(id);
    if (areaIdx >= 0) ui.openAreas.add(areaIdx);
    ui.inlineDraft = null;
    ui.inlineReply = null;
    ui.inlineReplyBody = '';
    renderSidebar();
    const activeBtn = els.sidebarTree.querySelector(`[data-change-id="${CSS.escape(id)}"]`);
    if (activeBtn) activeBtn.scrollIntoView({ block: 'nearest' });
    loadChange(id, false);
  }

  function renderCodePane() {
    els.codePane.textContent = '';
    const st = ui.state;
    const detail = ui.changeCache;

    if (!ui.activeChangeId) {
      els.codePane.appendChild(el('div', { class: 'empty-state is-compact' },
        el('h2', { class: 'empty-title', text: 'Select a Change' }),
        el('p', { class: 'empty-body', text: 'Choose a Change from the sidebar to inspect its diff and Signals.' })
      ));
      return;
    }

    if (ui.changeError && (!detail || detail.id !== ui.activeChangeId)) {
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
      const wrap = el('div', { class: 'diff-skeleton-wrap' });
      wrap.appendChild(el('div', { class: 'skeleton skeleton-title' }));
      for (let i = 0; i < 12; i++) {
        wrap.appendChild(el('div', { class: 'skeleton skeleton-code' }));
      }
      els.codePane.appendChild(wrap);
      return;
    }

    const revBtn = el('button', {
      type: 'button',
      class: 'btn btn-sm btn-reviewed' + (detail.reviewed ? ' is-active' : ''),
      'aria-pressed': String(Boolean(detail.reviewed)),
      disabled: st.parsing,
      title: st.parsing ? 'Waiting for symbol analysis' : 'Toggle Reviewed (x)',
      onclick: () => toggleReviewed(detail.id, !detail.reviewed, revBtn),
    }, detail.reviewed ? '✓ Reviewed' : 'Mark Reviewed');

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

    const header = el('div', { class: 'change-header' },
      el('div', { class: 'change-header-top' },
        el('div', { class: 'change-title-group' },
          el('h2', { class: 'change-symbol', text: detail.symbol || detail.file, title: detail.symbol || detail.file }),
          el('span', { class: 'change-file', text: detail.file, title: detail.file }),
          el('span', { class: 'stat-pair' },
            el('span', { class: 'stat-add', text: '+' + detail.add }),
            el('span', { class: 'stat-del', text: '-' + detail.del })
          ),
          detail.risk ? el('span', { class: 'pill pill-risk', text: 'risk: ' + detail.risk }) : null,
          detail.noise ? el('span', { class: 'pill', text: detail.noise }) : null
        ),
        el('div', { class: 'change-actions' }, modeSwitch, revBtn)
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

    els.codePane.appendChild(header);

    const scroll = el('div', { class: 'diff-scroll' });
    if (!detail.lines || detail.lines.length === 0) {
      scroll.appendChild(el('div', { class: 'empty-state is-compact' },
        el('p', { class: 'empty-body', text: `No text diff lines (${detail.kind}).` })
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

    const table = el('table', { class: 'diff-table ' + (ui.diffMode === 'split' ? 'is-split' : 'is-unified') });
    const tbody = el('tbody');
    const colSpan = ui.diffMode === 'split' ? 8 : 5;

    if (ui.diffMode === 'unified') {
      for (const line of detail.lines) {
        const kindCls = line.kind === '+' ? 'kind-add' : line.kind === '-' ? 'kind-del' : '';
        const signCls = line.kind === '+' ? 'is-add' : line.kind === '-' ? 'is-del' : '';
        const side = line.kind === '-' ? 'LEFT' : 'RIGHT';
        const lineNum = side === 'LEFT' ? line.old : line.new;
        const codeCell = el('td', { class: 'code-cell' });
        codeCell.innerHTML = line.html || ' ';

        tbody.appendChild(el('tr', { class: `diff-line-row ${kindCls}`.trim(), 'data-line-index': String(line.index) },
          el('td', { class: 'gutter-num', text: line.old ? String(line.old) : '' }),
          el('td', { class: 'gutter-num', text: line.new ? String(line.new) : '' }),
          el('td', { class: 'gutter-act' },
            !st.is_commit && lineNum > 0 ? el('button', {
              type: 'button',
              class: 'add-comment-btn',
              title: 'Add Draft Comment',
              'aria-label': `Add Draft Comment on line ${lineNum}`,
              onclick: () => openInlineComposer({ path: detail.file, side, line: lineNum, lineIndex: line.index, index: -1, body: '', suggestion: null }),
            }, '+') : null
          ),
          el('td', { class: `gutter-sign ${signCls}`.trim(), 'aria-hidden': 'true', text: line.kind === '+' || line.kind === '-' ? line.kind : ' ' }),
          codeCell
        ));

        appendAnnotations(tbody, colSpan, detail, line.index, draftsByLine.get(line.index), threadsByLine.get(line.index));
      }
    } else {
      for (const row of (detail.split_rows || [])) {
        const tr = el('tr', { class: 'diff-line-row' });
        const lineIndices = [];
        if (row.left) lineIndices.push(row.left.index);
        if (row.right && (!row.left || row.right.index !== row.left.index)) lineIndices.push(row.right.index);
        if (lineIndices.length > 0) tr.setAttribute('data-line-index', String(lineIndices[0]));

        appendSplitHalf(tr, row.left, detail.file, 'LEFT', st.is_commit, false);
        appendSplitHalf(tr, row.right, detail.file, 'RIGHT', st.is_commit, true);
        tbody.appendChild(tr);

        for (const li of lineIndices) {
          appendAnnotations(tbody, colSpan, detail, li, draftsByLine.get(li), threadsByLine.get(li));
        }
      }
    }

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
    const codeTd = el('td', { class: `split-code-cell ${cls}`.trim(), onmouseenter: enter, onmouseleave: leave });
    codeTd.innerHTML = line.html || ' ';

    tr.append(
      el('td', { class: `gutter-num ${cls}${midCls}`.trim(), onmouseenter: enter, onmouseleave: leave, text: num ? String(num) : '' }),
      el('td', { class: `gutter-act ${cls}`.trim(), onmouseenter: enter, onmouseleave: leave },
        !isCommit && num > 0 ? el('button', {
          type: 'button',
          class: `add-comment-btn ${btnSideCls}`,
          title: 'Add Draft Comment',
          'aria-label': `Add Draft Comment on ${side.toLowerCase()} line ${num}`,
          onclick: () => openInlineComposer({ path: file, side, line: num, lineIndex: line.index, index: -1, body: '', suggestion: null }),
        }, '+') : null
      ),
      el('td', { class: `gutter-sign ${cls} ${signCls}`.trim(), 'aria-hidden': 'true', onmouseenter: enter, onmouseleave: leave, text: line.kind === '+' || line.kind === '-' ? line.kind : ' ' }),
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
            onclick: () => deleteDraftComment(d.index),
          }, 'Delete')
        )
      ),
      d.body ? el('p', { class: 'inline-card-body', text: d.body }) : null,
      d.suggestion !== undefined && d.suggestion !== null ? el('pre', { class: 'inline-suggestion', text: d.suggestion || '(delete line)' }) : null
    );
  }

  function openInlineComposer(draft) {
    ui.inlineReply = null;
    ui.inlineReplyBody = '';
    ui.inlineDraft = Object.assign({ start: 0, useSuggestion: draft.suggestion !== null && draft.suggestion !== undefined }, draft);
    renderCodePane();
    const ta = els.codePane.querySelector('#inline-draft-body');
    if (ta) ta.focus();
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
      };
      if (hasSug) payload.suggestion = sugArea.value;
      saveBtn.disabled = true;
      try {
        const updated = await api('/api/pr/draft/comment', { method: 'POST', body: payload });
        ui.draft = { comments: updated.comments || [], summary: updated.summary || '' };
        ui.inlineDraft = null;
        showToast('Draft Comment saved', 'ok');
        await refreshState();
        await loadChange(ui.activeChangeId, true);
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
      oninput: (ev) => { d.suggestion = ev.target.value; },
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

    return el('div', { class: 'inline-card is-draft' },
      el('div', { class: 'inline-card-head' },
        el('label', {
          for: 'inline-draft-body',
          class: 'inline-card-author',
          text: `${d.index >= 0 ? 'Edit Draft Comment' : 'New Draft Comment'} · ${d.side} line ${d.line}`,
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
          onclick: () => {
            ui.inlineDraft = null;
            renderCodePane();
          },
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
            onclick: () => { ui.inlineReply = null; ui.inlineReplyBody = ''; renderCodePane(); },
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

  async function deleteDraftComment(index) {
    if (ui.deletingDraft) return;
    ui.deletingDraft = true;
    try {
      const updated = await api('/api/pr/draft/comment?index=' + encodeURIComponent(String(index)), { method: 'DELETE' });
      ui.draft = { comments: updated.comments || [], summary: updated.summary || '' };
      if (ui.inlineDraft) {
        if (ui.inlineDraft.index === index) ui.inlineDraft = null;
        else if (ui.inlineDraft.index > index) ui.inlineDraft.index--;
      }
      if (ui.drawerEditIdx === index) ui.drawerEditIdx = -1;
      else if (ui.drawerEditIdx > index) ui.drawerEditIdx--;
      showToast('Draft Comment deleted', 'ok');
      await refreshState();
      if (ui.prTab === 'diff' && ui.activeChangeId) {
        await loadChange(ui.activeChangeId, true);
      }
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
      applyState(st);
      if (ui.changeCache && ui.changeCache.id === changeId) {
        ui.changeCache.reviewed = reviewed;
      }
      render();
    } catch (err) {
      showToast(err.message, 'error');
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  function setDiffMode(mode) {
    ui.diffMode = mode;
    localStorage.setItem('r3_diff_mode', mode);
    renderCodePane();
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

  function renderDrawer() {
    const st = ui.state;
    const show = ui.drawerOpen && st && st.screen === 'pr' && !st.is_commit;
    els.reviewDrawer.hidden = !show;
    if (!show) return;

    const count = ui.draft.comments.length;
    els.drawerSub.textContent = `${count} Draft Comment${count === 1 ? '' : 's'} ready to submit`;
    if (document.activeElement !== els.reviewSummary) {
      els.reviewSummary.value = ui.draft.summary || '';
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
        el('p', { class: 'empty-body', text: 'No Draft Comments yet. Hover any diff line in Diff view and click + to add one.' })
      ));
      return;
    }

    ui.draft.comments.forEach((d, idx) => {
      if (ui.drawerEditIdx === idx) {
        const canSuggest = d.side === 'RIGHT';
        const bodyTa = el('textarea', {
          class: 'textarea',
          rows: 3,
          value: ui.drawerEditBody,
          oninput: (ev) => { ui.drawerEditBody = ev.target.value; },
        });
        const sugTa = el('textarea', {
          class: 'textarea textarea-mono',
          rows: 2,
          value: ui.drawerEditSuggestion || '',
          placeholder: 'Replacement code for this line...',
          oninput: (ev) => { ui.drawerEditSuggestion = ev.target.value; },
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
          onclick: async () => {
            save.disabled = true;
            try {
              const payload = {
                index: idx,
                path: d.path,
                side: d.side,
                start: d.start || 0,
                line: d.line,
                body: bodyTa.value,
              };
              if (ui.drawerEditUseSuggestion && canSuggest) {
                payload.suggestion = sugTa.value;
              }
              const updated = await api('/api/pr/draft/comment', { method: 'POST', body: payload });
              ui.draft = { comments: updated.comments || [], summary: updated.summary || '' };
              ui.drawerEditIdx = -1;
              renderDrawer();
              if (ui.prTab === 'diff' && ui.activeChangeId) loadChange(ui.activeChangeId, true);
            } catch (err) {
              setDrawerError(err.message);
            } finally {
              save.disabled = false;
            }
          },
        }, 'Save');
        els.drawerBody.appendChild(el('div', { class: 'drawer-item' },
          el('span', { class: 'inline-card-author', text: `${d.path}:${d.line} (${d.side})` }),
          bodyTa,
          sugToggle,
          sugWrap,
          el('div', { class: 'inline-actions' },
            save,
            el('button', { type: 'button', class: 'btn btn-flat btn-sm', onclick: () => { ui.drawerEditIdx = -1; renderDrawer(); } }, 'Cancel')
          )
        ));
        return;
      }

      els.drawerBody.appendChild(el('div', { class: 'drawer-item' },
        el('div', { class: 'inline-card-head' },
          el('button', {
            type: 'button',
            class: 'drawer-item-loc',
            onclick: () => jumpToDraft(d),
          }, `${d.path}:${d.start ? d.start + '-' : ''}${d.line} · ${d.side}`),
          el('div', { class: 'inline-actions' },
            el('button', {
              type: 'button',
              class: 'btn btn-flat btn-sm',
              onclick: () => {
                ui.drawerEditIdx = idx;
                ui.drawerEditBody = d.body || '';
                ui.drawerEditSuggestion = d.suggestion !== undefined && d.suggestion !== null ? d.suggestion : '';
                ui.drawerEditUseSuggestion = d.suggestion !== undefined && d.suggestion !== null;
                renderDrawer();
              },
            }, 'Edit'),
            el('button', {
              type: 'button',
              class: 'btn btn-danger btn-sm',
              onclick: () => deleteDraftComment(idx),
            }, 'Delete')
          )
        ),
        d.body ? el('p', { class: 'inline-card-body', text: d.body }) : null,
        d.suggestion !== undefined && d.suggestion !== null ? el('pre', { class: 'inline-suggestion', text: d.suggestion || '(delete line)' }) : null
      ));
    });
  }

  async function jumpToDraft(d) {
    const st = ui.state;
    if (!st) return;
    const candidates = Object.values(st.changes || {}).filter((c) => c.file === d.path);
    if (candidates.length === 0) return;
    let matchedChange = candidates[0];
    let matchedDetail = null;
    for (const c of candidates) {
      try {
        const detail = await api('/api/change?id=' + encodeURIComponent(c.id));
        const hit = (detail.drafts || []).find((x) => x.path === d.path && x.line === d.line && x.side === d.side);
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
    setDrawerOpen(false);
    ui.prTab = 'diff';
    ui.activeChangeId = matchedChange.id;
    const areaIdx = areaOfChange(matchedChange.id);
    if (areaIdx >= 0) ui.openAreas.add(areaIdx);
    render();
    if (matchedDetail) {
      ui.changeCache = matchedDetail;
      renderCodePane();
      if (ui.pendingScrollLine !== null) {
        const row = els.codePane.querySelector(`[data-line-index="${ui.pendingScrollLine}"]`);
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

  async function saveSummary() {
    clearTimeout(ui.summarySaveTimer);
    if (!ui.state || ui.state.screen !== 'pr' || ui.state.is_commit) return;
    const next = els.reviewSummary.value;
    if (next === ui.draft.summary) return;
    try {
      const updated = await api('/api/pr/draft/summary', { method: 'PUT', body: { summary: next } });
      ui.draft = { comments: updated.comments || [], summary: updated.summary || '' };
      updateSummaryHint('Saved');
    } catch (err) {
      setDrawerError(err.message);
    }
  }

  async function submitReview() {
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
      ui.draft = { comments: [], summary: '' };
      els.reviewSummary.value = '';
      setDrawerSuccess('Review submitted to GitHub.');
      showToast('Review submitted', 'ok');
      render();
      if (ui.prTab === 'diff' && ui.activeChangeId) loadChange(ui.activeChangeId, true);
    } catch (err) {
      if (err.status === 409) {
        setDrawerError(err.message + ' Click Refresh in the top bar first.');
      } else {
        setDrawerError(err.message);
      }
    } finally {
      els.btnSubmitReview.disabled = false;
      els.btnSubmitReview.textContent = 'Submit Review';
    }
  }

  function disarmApprove() {
    ui.approveArmed = false;
    clearTimeout(ui.approveTimer);
    ui.approveTimer = null;
  }

  async function handleApproveClick() {
    const st = ui.state;
    if (!st || !st.pr || st.pr.viewer_did_author) return;
    if (!ui.approveArmed) {
      ui.approveArmed = true;
      renderTopbar(st);
      ui.approveTimer = setTimeout(() => {
        disarmApprove();
        if (ui.state) renderTopbar(ui.state);
      }, 5000);
      return;
    }
    disarmApprove();
    els.btnApprove.disabled = true;
    try {
      const res = await api('/api/pr/approve', {
        method: 'POST',
        body: { head_sha: st.head_sha },
      });
      applyState(res.state);
      ui.draft = { comments: [], summary: '' };
      showToast(`Approved #${st.pr.number}`, 'ok');
      render();
      if (ui.prTab === 'diff' && ui.activeChangeId) loadChange(ui.activeChangeId, true);
    } catch (err) {
      showToast(err.message, 'error');
      renderTopbar(st);
    }
  }

  async function triggerOverview() {
    try {
      applyState(await api('/api/pr/overview', { method: 'POST' }));
      render();
    } catch (err) {
      showToast(err.message, 'error');
    }
  }

  function stepChange(delta) {
    const ids = visibleChangeIds();
    if (ids.length === 0) return;
    if (ui.prTab !== 'diff') ui.prTab = 'diff';
    const idx = ids.indexOf(ui.activeChangeId);
    const nextIdx = idx < 0 ? 0 : (idx + delta + ids.length) % ids.length;
    render();
    selectChange(ids[nextIdx]);
  }

  function nextUnreviewed() {
    const st = ui.state;
    if (!st || st.screen !== 'pr' || st.parsing) return;
    const all = [];
    for (const area of (st.areas || [])) {
      if (area.noise) continue;
      for (const id of area.change_ids) {
        const c = st.changes[id];
        if (c && !c.noise) all.push(id);
      }
    }
    if (all.length === 0) return;
    const start = Math.max(0, all.indexOf(ui.activeChangeId) + 1);
    for (let i = 0; i < all.length; i++) {
      const id = all[(start + i) % all.length];
      if (!st.changes[id].reviewed) {
        ui.prTab = 'diff';
        render();
        selectChange(id);
        return;
      }
    }
    showToast('All Changes are Reviewed', 'ok');
  }

  function isEditableTarget(node) {
    if (!node) return false;
    const tag = node.tagName;
    return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || node.isContentEditable;
  }

  function handleKeydown(ev) {
    if (ev.key === 'Escape') {
      if (ui.approveArmed) {
        disarmApprove();
        if (ui.state) renderTopbar(ui.state);
        return;
      }
      if (ui.helpOpen) {
        setHelpOpen(false);
        return;
      }
      if (ui.inlineDraft || ui.inlineReply) {
        ui.inlineDraft = null;
        ui.inlineReply = null;
        ui.inlineReplyBody = '';
        renderCodePane();
        return;
      }
      if (ui.drawerOpen) {
        setDrawerOpen(false);
        return;
      }
      return;
    }
    if (ev.metaKey || ev.ctrlKey || ev.altKey) return;
    if (isEditableTarget(document.activeElement)) return;
    const st = ui.state;
    if (!st) return;

    switch (ev.key) {
      case '?':
        ev.preventDefault();
        setHelpOpen(!ui.helpOpen);
        break;
      case '/':
        ev.preventDefault();
        if (st.screen === 'inbox') {
          const inp = document.getElementById('inbox-filter');
          if (inp) inp.focus();
        } else {
          ui.prTab = 'diff';
          if (ui.sidebarCollapsed) toggleSidebar();
          render();
          els.diffFilter.focus();
        }
        break;
      case 'j':
        ev.preventDefault();
        if (st.screen === 'inbox') stepInbox(1);
        else if (st.screen === 'pr') stepChange(1);
        break;
      case 'k':
        ev.preventDefault();
        if (st.screen === 'inbox') stepInbox(-1);
        else if (st.screen === 'pr') stepChange(-1);
        break;
      case 'Enter':
        if (st.screen === 'inbox' && ui.inboxSelectedIdx >= 0) {
          const rows = els.viewInbox.querySelectorAll('.inbox-row');
          const sel = rows[ui.inboxSelectedIdx];
          if (sel && sel.dataset.inboxTarget) {
            ev.preventDefault();
            openPRTarget(sel.dataset.inboxTarget, false);
          }
        }
        break;
      case 'x':
        if (st.screen === 'pr' && ui.prTab === 'diff' && ui.activeChangeId && !st.parsing) {
          ev.preventDefault();
          const cur = st.changes[ui.activeChangeId];
          if (cur) toggleReviewed(cur.id, !cur.reviewed);
        }
        break;
      case 'n':
        if (st.screen === 'pr') {
          ev.preventDefault();
          nextUnreviewed();
        }
        break;
      case 'u':
        if (st.screen === 'pr') {
          ev.preventDefault();
          ui.unreviewedOnly = !ui.unreviewedOnly;
          ui.prTab = 'diff';
          render();
        }
        break;
      case 'm':
        if (st.screen === 'pr') {
          ev.preventDefault();
          ui.prTab = ui.prTab === 'map' ? 'diff' : 'map';
          render();
          if (ui.prTab === 'diff' && ui.activeChangeId) loadChange(ui.activeChangeId, false);
        }
        break;
      case 's':
        if (st.screen === 'pr' && ui.prTab === 'diff') {
          ev.preventDefault();
          setDiffMode(ui.diffMode === 'unified' ? 'split' : 'unified');
        }
        break;
      case '[':
        if (st.screen === 'pr' && ui.prTab === 'diff') {
          ev.preventDefault();
          toggleSidebar();
        }
        break;
      case 'p':
        if (st.screen === 'pr' && !st.is_commit) {
          ev.preventDefault();
          setDrawerOpen(!ui.drawerOpen);
        }
        break;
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
    els.splitHandle.addEventListener('dblclick', () => setSidebarWidth(310));
    els.splitHandle.addEventListener('keydown', (ev) => {
      const cur = Number(els.splitHandle.getAttribute('aria-valuenow')) || 310;
      if (ev.key === 'ArrowLeft') {
        ev.preventDefault();
        setSidebarWidth(cur - 20);
      } else if (ev.key === 'ArrowRight') {
        ev.preventDefault();
        setSidebarWidth(cur + 20);
      } else if (ev.key === 'Home') {
        ev.preventDefault();
        setSidebarWidth(240);
      } else if (ev.key === 'End') {
        ev.preventDefault();
        setSidebarWidth(520);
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
    els.btnOverview = document.getElementById('btn-overview');
    els.btnReview = document.getElementById('btn-review');
    els.draftBadge = document.getElementById('draft-badge');
    els.btnApprove = document.getElementById('btn-approve');
    els.btnTheme = document.getElementById('btn-theme');
    els.btnHelp = document.getElementById('btn-help');
    els.goalBar = document.getElementById('goal-bar');
    els.goalText = document.getElementById('goal-text');
    els.goalStatus = document.getElementById('goal-status');
    els.noticeBar = document.getElementById('notice-bar');
    els.noticeText = document.getElementById('notice-text');
    els.btnDismissNotice = document.getElementById('btn-dismiss-notice');
    els.viewBoot = document.getElementById('view-boot');
    els.viewInbox = document.getElementById('view-inbox');
    els.viewMap = document.getElementById('view-map');
    els.viewDiff = document.getElementById('view-diff');
    els.diffFilter = document.getElementById('diff-filter');
    els.toggleUnreviewed = document.getElementById('toggle-unreviewed');
    els.sidebarProgress = document.getElementById('sidebar-progress');
    els.sidebarTree = document.getElementById('sidebar-tree');
    els.splitHandle = document.getElementById('split-handle');
    els.codePane = document.getElementById('code-pane');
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
      render();
    });
    els.tabDiff.addEventListener('click', () => {
      ui.prTab = 'diff';
      render();
      if (ui.activeChangeId) loadChange(ui.activeChangeId, false);
    });
    els.btnRefresh.addEventListener('click', async () => {
      els.btnRefresh.disabled = true;
      els.btnRefresh.textContent = '';
      els.btnRefresh.append(el('span', { class: 'spinner' }), ' Refreshing...');
      try {
        const next = await api('/api/pr/refresh', { method: 'POST' });
        const changed = applyState(next);
        if (next.screen === 'pr') {
          if (changed) {
            ui.openAreas = new Set();
            if (next.areas.length > 0) ui.openAreas.add(next.areas[0].index);
            ui.activeChangeId = firstVisibleChangeId(next);
          }
          await loadDraft();
        }
        showToast('Refreshed from GitHub', 'ok');
        render();
        if (next.screen === 'pr' && ui.prTab === 'diff' && ui.activeChangeId) loadChange(ui.activeChangeId, !changed);
      } catch (err) {
        showToast(err.message, 'error');
      } finally {
        els.btnRefresh.disabled = false;
        els.btnRefresh.textContent = 'Refresh';
      }
    });
    els.btnOverview.addEventListener('click', triggerOverview);
    els.btnReview.addEventListener('click', () => setDrawerOpen(!ui.drawerOpen));
    els.btnCloseDrawer.addEventListener('click', () => setDrawerOpen(false));
    els.btnApprove.addEventListener('click', handleApproveClick);
    els.btnTheme.addEventListener('click', toggleColorMode);
    els.btnHelp.addEventListener('click', () => setHelpOpen(!ui.helpOpen));
    els.btnCloseHelp.addEventListener('click', () => setHelpOpen(false));
    els.overlayScrim.addEventListener('click', () => {
      if (ui.drawerOpen) setDrawerOpen(false);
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
      ui.diffFilter = ev.target.value;
      renderSidebar();
    });
    els.toggleUnreviewed.addEventListener('change', (ev) => {
      ui.unreviewedOnly = ev.target.checked;
      renderSidebar();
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
    wireSidebarResize();
  }

  document.addEventListener('DOMContentLoaded', () => {
    initColorMode();
    bindElements();
    initSidebar();
    wireEvents();
    refreshState().then(connectEvents);
  });
})();

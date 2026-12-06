// In-page editor. Loaded only on /?edit. It replaces the page content with
// form fields for the same data and saves the whole document with one PUT.
(() => {
  'use strict';

  const app = document.getElementById('app');
  const MAX_RESULTS = 60;

  let state;            // the document being edited (same shape as data.json)
  let themes = [];      // available theme names
  let iconNames = [];   // bundled icon names, sorted
  let iconSet = new Set();
  let dirty = false;
  let statusEl;

  // Tiny DOM helper: h('div', {class: 'x', onclick: fn}, child, ...)
  function h(tag, props = {}, ...kids) {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(props)) {
      if (v == null || v === false) continue;
      if (k === 'class') el.className = v;
      else if (k === 'value') el.value = v;
      else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
      else el.setAttribute(k, v === true ? '' : v);
    }
    for (const kid of kids.flat()) if (kid != null) el.append(kid);
    return el;
  }

  async function getJSON(url) {
    const res = await fetch(url);
    if (!res.ok) throw new Error(`${url}: ${res.status}`);
    return res.json();
  }

  async function init() {
    app.replaceChildren(h('p', { class: 'empty' }, 'Loading editor…'));
    try {
      const [cur, icons] = await Promise.all([getJSON('/api/data'), getJSON('/api/icons')]);
      state = cur.data;
      themes = cur.themes;
      iconNames = icons.icons;
      iconSet = new Set(iconNames);
    } catch (err) {
      app.replaceChildren(h('p', { class: 'empty' }, `Could not load the editor: ${err.message}`));
      return;
    }
    render();
  }

  const markDirty = () => { dirty = true; setStatus(''); };

  function setStatus(msg, isError = false) {
    if (!statusEl) return;
    statusEl.textContent = msg;
    statusEl.className = 'ed-status' + (isError ? ' error' : '');
  }

  function iconSrc(icon) {
    if (!icon) return '';
    if (/^https?:\/\//.test(icon)) return icon;
    return iconSet.has(icon) ? `/icons/${icon}.svg` : '';
  }

  function prettyTheme(name) {
    return name.split('-').map((w) => w.charAt(0).toUpperCase() + w.slice(1)).join(' ');
  }

  function previewTheme(name) {
    let link = document.getElementById('theme-preview');
    if (!link) {
      link = h('link', { id: 'theme-preview', rel: 'stylesheet' });
      document.head.append(link);
    }
    link.href = `/themes/${encodeURIComponent(name)}.css`;
  }

  // ---- list helpers -------------------------------------------------------

  function move(list, i, delta) {
    const j = i + delta;
    if (j < 0 || j >= list.length) return;
    [list[i], list[j]] = [list[j], list[i]];
    markDirty();
    render();
  }

  function remove(list, i, focusId) {
    list.splice(i, 1);
    markDirty();
    render(focusId);
  }

  function tools(list, i, onRemove) {
    return h('div', { class: 'ed-tools' },
      h('button', { class: 'ed-btn small', type: 'button', title: 'Move up', 'aria-label': 'Move up',
        disabled: i === 0, onclick: () => move(list, i, -1) }, '↑'),
      h('button', { class: 'ed-btn small', type: 'button', title: 'Move down', 'aria-label': 'Move down',
        disabled: i === list.length - 1, onclick: () => move(list, i, 1) }, '↓'),
      h('button', { class: 'ed-btn small danger', type: 'button', title: 'Delete', 'aria-label': 'Delete',
        onclick: onRemove }, '✕'));
  }

  // ---- rendering ----------------------------------------------------------

  function render(focusId) {
    closePicker();

    const head = h('div', { class: 'ed-head' },
      h('input', { class: 'ed-title', 'data-id': 'title', value: state.title, placeholder: 'Title',
        'aria-label': 'Page title',
        oninput: (e) => { state.title = e.target.value; markDirty(); } }),
      h('label', { class: 'ed-theme' }, 'Theme',
        h('select', { class: 'ed-select',
          onchange: (e) => { state.theme = e.target.value; previewTheme(state.theme); markDirty(); } },
          themeOptions())));

    statusEl = h('span', { class: 'ed-status', role: 'status' });
    const bar = h('div', { class: 'ed-bar' },
      statusEl,
      h('button', { class: 'ed-btn', type: 'button', onclick: cancel }, 'Cancel'),
      h('button', { class: 'ed-btn primary', type: 'button', onclick: save }, 'Save'));

    app.replaceChildren(
      head,
      ...state.groups.map((g, gi) => groupEl(g, gi)),
      h('button', { class: 'ed-btn add', type: 'button', onclick: addGroup }, '+ Add group'),
      bar);

    if (focusId) app.querySelector(`[data-id="${focusId}"]`)?.focus();
  }

  function themeOptions() {
    const names = themes.includes(state.theme) ? themes : [state.theme, ...themes];
    return names.map((n) => h('option', { value: n, selected: n === state.theme }, prettyTheme(n)));
  }

  function groupEl(group, gi) {
    return h('section', { class: 'ed-group' },
      h('div', { class: 'ed-grouphead' },
        h('input', { class: 'ed-input ed-gname', 'data-id': `g${gi}`, value: group.name,
          placeholder: 'Group name', 'aria-label': 'Group name',
          oninput: (e) => { group.name = e.target.value; markDirty(); } }),
        tools(state.groups, gi, () => {
          if (group.links.length && !confirm(`Delete group "${group.name}" and its ${group.links.length} link(s)?`)) return;
          remove(state.groups, gi);
        })),
      h('ul', { class: 'ed-links' }, group.links.map((l, li) => linkEl(group, gi, l, li))),
      h('button', { class: 'ed-btn add', type: 'button', onclick: () => {
        group.links.push({ name: '', url: 'https://', icon: '' });
        markDirty();
        render(`g${gi}l${group.links.length - 1}`);
      } }, '+ Add link'));
  }

  function linkEl(group, gi, link, li) {
    const li_ = h('li', { class: 'ed-link' });
    li_.append(
      iconButton(link, li_),
      h('div', { class: 'ed-fields' },
        h('input', { class: 'ed-input', 'data-id': `g${gi}l${li}`, value: link.name, placeholder: 'Name',
          'aria-label': 'Link name', oninput: (e) => { link.name = e.target.value; markDirty(); } }),
        h('input', { class: 'ed-input', type: 'url', value: link.url, placeholder: 'https://…',
          'aria-label': 'Link URL', oninput: (e) => { link.url = e.target.value; markDirty(); } })),
      tools(group.links, li, () => remove(group.links, li, `g${gi}`)));
    return li_;
  }

  function iconButton(link, row) {
    const src = iconSrc(link.icon);
    const btn = h('button', { class: 'ed-iconbtn', type: 'button', title: link.icon || 'Choose icon',
      'aria-label': 'Choose icon' },
      src ? h('img', { src, alt: '' }) : h('span', { class: 'mono' }, (link.name.trim()[0] || '+').toUpperCase()));
    btn.addEventListener('click', (e) => {
      e.stopPropagation();
      openPicker(link, row, btn);
    });
    return btn;
  }

  // ---- icon picker --------------------------------------------------------

  let picker = null;

  function closePicker() {
    picker?.remove();
    picker = null;
  }

  function openPicker(link, row, btn) {
    const wasOpenHere = picker && picker.parentNode === row;
    closePicker();
    if (wasOpenHere) return;

    const results = h('div', { class: 'ed-icons' });
    const hint = h('p', { class: 'ed-hint' });
    const search = h('input', { class: 'ed-input', type: 'search', placeholder: 'Search icons, or paste an image URL',
      'aria-label': 'Search icons', value: iconSet.has(link.icon) ? '' : link.icon || '' });

    function choose(value) {
      link.icon = value;
      markDirty();
      render();
    }

    function update() {
      const q = search.value.trim().toLowerCase();
      results.replaceChildren();
      if (/^https?:\/\//.test(q)) {
        hint.textContent = 'Press Enter to use this URL.';
        return;
      }
      if (!q) {
        hint.textContent = `Type to search ${iconNames.length} icons.`;
        return;
      }
      const starts = [], contains = [];
      for (const n of iconNames) {
        const idx = n.indexOf(q);
        if (idx === 0) starts.push(n);
        else if (idx > 0) contains.push(n);
      }
      const all = starts.concat(contains);
      hint.textContent = all.length ? (all.length > MAX_RESULTS ? `${all.length} matches, showing ${MAX_RESULTS}.` : `${all.length} matches.`)
        : 'No matching icon.';
      for (const n of all.slice(0, MAX_RESULTS)) {
        results.append(h('button', { type: 'button', title: n, onclick: () => choose(n) },
          h('img', { src: `/icons/${n}.svg`, alt: n, loading: 'lazy' })));
      }
    }

    search.addEventListener('input', update);
    search.addEventListener('keydown', (e) => {
      const v = search.value.trim();
      if (e.key === 'Enter' && /^https?:\/\//.test(v)) { e.preventDefault(); choose(v); }
      else if (e.key === 'Enter') { e.preventDefault(); results.querySelector('button')?.click(); }
    });

    picker = h('div', { class: 'ed-picker', onclick: (e) => e.stopPropagation() },
      search, hint, results,
      h('div', { class: 'ed-pickfoot' },
        h('button', { class: 'ed-btn small', type: 'button', onclick: () => choose('') }, 'No icon'),
        h('button', { class: 'ed-btn small', type: 'button', onclick: closePicker }, 'Close')));
    row.append(picker);
    update();
    search.focus();
  }

  document.addEventListener('click', () => closePicker());
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closePicker();
    if ((e.ctrlKey || e.metaKey) && e.key === 's') { e.preventDefault(); save(); }
  });

  // ---- actions ------------------------------------------------------------

  function addGroup() {
    state.groups.push({ name: '', links: [] });
    markDirty();
    render(`g${state.groups.length - 1}`);
  }

  function cancel() {
    if (dirty && !confirm('Discard your changes?')) return;
    dirty = false;
    location.assign('/');
  }

  // The server validates everything again; this only tidies what we send.
  function payload() {
    return {
      version: state.version,
      title: state.title.trim(),
      theme: state.theme,
      groups: state.groups.map((g) => ({
        name: g.name.trim(),
        links: g.links.map((l) => {
          const out = { name: l.name.trim(), url: l.url.trim() };
          if (l.icon) out.icon = l.icon.trim();
          return out;
        }),
      })),
    };
  }

  let saving = false;
  async function save() {
    if (saving) return;
    saving = true;
    setStatus('Saving…');
    try {
      const res = await fetch('/api/data', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload()),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(body.error || `${res.status} ${res.statusText}`);
      dirty = false;
      location.assign('/');
    } catch (err) {
      setStatus(err.message, true);
      saving = false;
    }
  }

  window.addEventListener('beforeunload', (e) => {
    if (dirty) e.preventDefault();
  });

  init();
})();

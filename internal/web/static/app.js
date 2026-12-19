(() => {
  const state = {
    endpoints: [],
    deliveries: [],
    rules: [],
    selectedEndpoint: 'all',
    selectedDeliveryId: null,
    search: '',
    activeTab: 'body',
  };

  const $ = (id) => document.getElementById(id);

  function toast(msg) {
    const el = $('toast');
    el.textContent = msg;
    el.classList.remove('hidden');
    clearTimeout(toast._t);
    toast._t = setTimeout(() => el.classList.add('hidden'), 2200);
  }

  async function api(url, opts = {}) {
    const res = await fetch(url, {
      headers: { 'Content-Type': 'application/json' },
      ...opts,
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  }

  function fmtTime(iso) {
    const d = new Date(iso);
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }

  function escapeHTML(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  async function loadAll() {
    const [health, endpoints, deliveries, rules] = await Promise.all([
      api('/api/health'),
      api('/api/endpoints'),
      api(`/api/deliveries?endpoint=${encodeURIComponent(state.selectedEndpoint)}&q=${encodeURIComponent(state.search)}`),
      api('/api/rules'),
    ]);
    document.documentElement.setAttribute('data-theme', health.theme || 'dark');
    $('version-badge').textContent = health.version || 'v0.1.0';
    state.endpoints = endpoints;
    state.deliveries = deliveries;
    state.rules = rules;
    if (!state.selectedDeliveryId && deliveries.length > 0) {
      state.selectedDeliveryId = deliveries[0].id;
    } else if (state.selectedDeliveryId && !deliveries.find((d) => d.id === state.selectedDeliveryId)) {
      state.selectedDeliveryId = deliveries[0]?.id || null;
    }
    render();
  }

  function render() {
    renderEndpoints();
    renderRules();
    renderDeliveries();
    renderInspector();
  }

  function renderEndpoints() {
    const list = $('endpoint-list');
    $('endpoint-count').textContent = state.endpoints.length;
    const items = [
      { slug: 'all', name: 'All Endpoints' },
      ...state.endpoints,
    ];
    list.innerHTML = items.map((ep) => {
      const active = state.selectedEndpoint === ep.slug ? 'active' : '';
      return `<li class="ep-item ${active}" data-slug="${escapeHTML(ep.slug)}">
        <span class="ep-slug">${escapeHTML(ep.slug === 'all' ? 'all' : '/' + ep.slug)}</span>
        <span class="ep-count">${ep.sig_scheme ? escapeHTML(ep.sig_scheme) : ''}</span>
      </li>`;
    }).join('');
    list.querySelectorAll('.ep-item').forEach((el) => {
      el.onclick = () => {
        state.selectedEndpoint = el.dataset.slug;
        const ingestSlug = state.selectedEndpoint === 'all' ? (state.endpoints[0]?.slug || 'demo') : state.selectedEndpoint;
        $('ingest-url').textContent = `${location.origin}/in/${ingestSlug}`;
        loadAll();
      };
    });
  }

  function renderRules() {
    const list = $('rule-list');
    if (state.rules.length === 0) {
      list.innerHTML = `<li class="muted" style="font-size:11px;padding:4px">No rules yet.</li>`;
      return;
    }
    list.innerHTML = state.rules.map((r) => `
      <li class="rule-item">
        <span title="${escapeHTML(r.body_contains || r.endpoint_slug)}">${escapeHTML(r.name)}</span>
        <button class="mini-btn danger" data-del-rule="${escapeHTML(r.id)}">x</button>
      </li>`).join('');
    list.querySelectorAll('[data-del-rule]').forEach((btn) => {
      btn.onclick = async () => {
        await api(`/api/rules/${encodeURIComponent(btn.dataset.delRule)}`, { method: 'DELETE' });
        toast('Rule deleted');
        loadAll();
      };
    });
  }

  function renderDeliveries() {
    $('feed-title').textContent = state.selectedEndpoint === 'all' ? 'All Deliveries' : `/in/${state.selectedEndpoint}`;
    $('feed-count').textContent = `${state.deliveries.length} events`;
    const list = $('delivery-list');
    if (state.deliveries.length === 0) {
      list.innerHTML = `<div class="empty-state">No webhook deliveries match. Send a POST to /in/demo.</div>`;
      return;
    }
    list.innerHTML = state.deliveries.map((d) => {
      const active = d.id === state.selectedDeliveryId ? 'active' : '';
      const sigBadge = d.signature?.checked
        ? `<span class="sig-pill ${d.signature.valid ? 'sig-ok' : 'sig-bad'}">${d.signature.valid ? 'SIG OK' : 'BAD SIG'}</span>`
        : '';
      const preview = (d.body || '').replace(/\s+/g, ' ').slice(0, 90);
      return `<div class="del-card ${active}" data-id="${escapeHTML(d.id)}">
        <div class="del-top">
          <span><span class="method-pill">${escapeHTML(d.method)}</span> <span class="del-ep">${escapeHTML(d.endpoint)}</span>${sigBadge}</span>
          <span class="del-time">${fmtTime(d.received_at)}</span>
        </div>
        <div class="del-preview">${escapeHTML(preview || '(empty body)')}</div>
      </div>`;
    }).join('');
    list.querySelectorAll('.del-card').forEach((el) => {
      el.onclick = () => {
        state.selectedDeliveryId = el.dataset.id;
        renderDeliveries();
        renderInspector();
      };
    });
  }

  function renderInspector() {
    const d = state.deliveries.find((x) => x.id === state.selectedDeliveryId);
    if (!d) {
      $('inspector-empty').classList.remove('hidden');
      $('inspector-content').classList.add('hidden');
      return;
    }
    $('inspector-empty').classList.add('hidden');
    $('inspector-content').classList.remove('hidden');
    $('insp-method').textContent = d.method;
    $('insp-path').textContent = d.path + (d.query ? '?' + d.query : '');
    const sigEl = $('insp-sig');
    if (d.signature?.checked) {
      sigEl.className = `sig-pill ${d.signature.valid ? 'sig-ok' : 'sig-bad'}`;
      sigEl.textContent = d.signature.valid ? 'Verified' : 'Invalid Signature';
    } else {
      sigEl.className = 'sig-pill hidden';
      sigEl.textContent = '';
    }
    $('insp-meta').innerHTML = `<span>ID: ${escapeHTML(d.id)}</span><span>Size: ${d.size_bytes} B</span><span>Type: ${escapeHTML(d.content_type)}</span><span>At: ${new Date(d.received_at).toLocaleString()}</span>`;
    $('insp-body').textContent = d.body || '(empty body)';

    const hRows = Object.entries(d.headers || {}).sort().map(([k, v]) => `<tr><td>${escapeHTML(k)}</td><td>${escapeHTML(v)}</td></tr>`).join('');
    $('insp-headers').innerHTML = hRows || '<tr><td class="muted">No headers</td></tr>';

    const sig = d.signature || {};
    $('insp-sig-detail').innerHTML = sig.checked
      ? `<div><strong>Status:</strong> ${sig.valid ? 'VALID' : 'INVALID'}</div>
         <div><strong>Scheme:</strong> ${escapeHTML(sig.scheme)}</div>
         <div><strong>Header:</strong> ${escapeHTML(sig.header)}</div>
         <div><strong>Expected:</strong> ${escapeHTML(sig.expected || '')}</div>
         <div><strong>Actual:</strong> ${escapeHTML(sig.actual || '')}</div>
         <div><strong>Message:</strong> ${escapeHTML(sig.message || '')}</div>`
      : `<div class="muted">${escapeHTML(sig.message || 'No signing secret configured for this endpoint.')}</div>`;

    const replays = d.replays || [];
    $('insp-replays').innerHTML = replays.length
      ? replays.map((r) => `<div class="replay-card">
          <div><strong>${escapeHTML(r.method)}</strong> ${escapeHTML(r.target_url)} — <strong>${r.error ? 'ERR' : r.status_code}</strong> (${r.duration_ms} ms)</div>
          <div class="muted">${new Date(r.timestamp).toLocaleString()}</div>
          ${r.error ? `<div style="color:var(--red)">${escapeHTML(r.error)}</div>` : ''}
          ${r.response_body ? `<pre style="margin:6px 0 0;white-space:pre-wrap">${escapeHTML(r.response_body.slice(0, 500))}</pre>` : ''}
        </div>`).join('')
      : '<div class="muted">No replays yet. Click Replay (r) to send this payload to a local server.</div>';

    const diffSel = $('diff-select');
    const others = state.deliveries.filter((x) => x.id !== d.id);
    diffSel.innerHTML = others.map((x) => `<option value="${escapeHTML(x.id)}">${escapeHTML(x.id)} (${escapeHTML(x.endpoint)} @ ${fmtTime(x.received_at)})</option>`).join('');
    if (state.activeTab === 'diff' && others.length > 0) runDiff();
    setTab(state.activeTab);
  }

  async function runDiff() {
    const d = state.deliveries.find((x) => x.id === state.selectedDeliveryId);
    const other = $('diff-select').value;
    if (!d || !other) {
      $('diff-output').textContent = 'Need at least two deliveries to diff.';
      $('diff-stats').textContent = '';
      return;
    }
    const res = await api(`/api/diff?left=${encodeURIComponent(other)}&right=${encodeURIComponent(d.id)}`);
    $('diff-stats').textContent = `+${res.diff.added} / -${res.diff.removed} / ${res.diff.equal} same`;
    $('diff-output').innerHTML = (res.diff.lines || []).map((l) => {
      if (l.op === 'add') return `<span class="diff-add">+ ${escapeHTML(l.text)}</span>`;
      if (l.op === 'remove') return `<span class="diff-rem">- ${escapeHTML(l.text)}</span>`;
      return `<span class="diff-eq">  ${escapeHTML(l.text)}</span>`;
    }).join('');
  }

  function setTab(name) {
    state.activeTab = name;
    document.querySelectorAll('.tab').forEach((t) => t.classList.toggle('active', t.dataset.tab === name));
    ['body', 'headers', 'signature', 'replays', 'diff'].forEach((t) => {
      $(`tab-${t}`).classList.toggle('hidden', t !== name);
    });
    if (name === 'diff') runDiff();
  }

  function openModal(id) { $(id).classList.remove('hidden'); }
  function closeAllModals() { document.querySelectorAll('.modal-backdrop').forEach((m) => m.classList.add('hidden')); }

  // Wire events
  document.querySelectorAll('.tab').forEach((t) => { t.onclick = () => setTab(t.dataset.tab); });
  document.querySelectorAll('[data-close]').forEach((b) => { b.onclick = () => $(b.dataset.close).classList.add('hidden'); });
  $('diff-select').onchange = runDiff;
  $('search-input').oninput = (e) => { state.search = e.target.value; loadAll(); };
  $('btn-help').onclick = () => openModal('modal-help');
  $('btn-new-endpoint').onclick = () => openModal('modal-endpoint');
  $('btn-new-rule').onclick = () => openModal('modal-rule');
  $('btn-diff-mode').onclick = () => setTab('diff');

  $('btn-copy-ingest').onclick = async () => {
    await navigator.clipboard.writeText($('ingest-url').textContent);
    toast('Ingest URL copied');
  };

  $('btn-theme').onclick = async () => {
    const cur = document.documentElement.getAttribute('data-theme') || 'dark';
    const next = cur === 'dark' ? 'light' : 'dark';
    await api('/api/theme', { method: 'POST', body: JSON.stringify({ theme: next }) });
    document.documentElement.setAttribute('data-theme', next);
  };

  $('btn-undo').onclick = async () => {
    try { await api('/api/undo', { method: 'POST' }); toast('Undone'); loadAll(); } catch (e) { toast(e.message); }
  };
  $('btn-redo').onclick = async () => {
    try { await api('/api/redo', { method: 'POST' }); toast('Redone'); loadAll(); } catch (e) { toast(e.message); }
  };

  $('btn-curl').onclick = async () => {
    if (!state.selectedDeliveryId) return;
    const res = await api(`/api/deliveries/${encodeURIComponent(state.selectedDeliveryId)}/curl`);
    await navigator.clipboard.writeText(res.curl);
    toast('cURL command copied');
  };

  $('btn-delete').onclick = async () => {
    if (!state.selectedDeliveryId) return;
    await api(`/api/deliveries/${encodeURIComponent(state.selectedDeliveryId)}`, { method: 'DELETE' });
    toast('Delivery deleted (press z to undo)');
    loadAll();
  };

  $('btn-clear-feed').onclick = async () => {
    await api(`/api/deliveries?endpoint=${encodeURIComponent(state.selectedEndpoint)}`, { method: 'DELETE' });
    toast('Deliveries cleared (press z to undo)');
    loadAll();
  };

  function openReplay() {
    const d = state.deliveries.find((x) => x.id === state.selectedDeliveryId);
    if (!d) return;
    $('replay-url').value = `${location.origin}/in/${d.endpoint}`;
    $('replay-method').value = d.method;
    $('replay-body').value = d.body;
    $('replay-result').classList.add('hidden');
    openModal('modal-replay');
  }
  $('btn-replay').onclick = openReplay;

  $('btn-replay-send').onclick = async () => {
    try {
      const res = await api('/api/replay', {
        method: 'POST',
        body: JSON.stringify({
          delivery_id: state.selectedDeliveryId,
          target_url: $('replay-url').value,
          method: $('replay-method').value,
          body: $('replay-body').value,
        }),
      });
      const el = $('replay-result');
      el.classList.remove('hidden');
      el.textContent = res.attempt.error
        ? `Error: ${res.attempt.error}`
        : `HTTP ${res.attempt.status_code} in ${res.attempt.duration_ms} ms`;
      toast('Replay sent');
      loadAll();
    } catch (e) {
      toast(e.message);
    }
  };

  $('btn-ep-save').onclick = async () => {
    try {
      await api('/api/endpoints', {
        method: 'POST',
        body: JSON.stringify({
          slug: $('ep-slug').value,
          name: $('ep-name').value,
          secret: $('ep-secret').value,
          sig_scheme: $('ep-scheme').value,
          forward_url: $('ep-forward').value,
          forward_auto: Boolean($('ep-forward').value),
        }),
      });
      closeAllModals();
      toast('Endpoint saved');
      loadAll();
    } catch (e) { toast(e.message); }
  };

  $('btn-rule-save').onclick = async () => {
    try {
      await api('/api/rules', {
        method: 'POST',
        body: JSON.stringify({
          name: $('rule-name').value,
          endpoint_slug: $('rule-endpoint').value || '*',
          body_contains: $('rule-contains').value,
          target_url: $('rule-target').value,
          enabled: true,
        }),
      });
      closeAllModals();
      toast('Rule saved');
      loadAll();
    } catch (e) { toast(e.message); }
  };

  // Keyboard shortcuts
  window.addEventListener('keydown', (e) => {
    const tag = (e.target.tagName || '').toLowerCase();
    if (e.key === 'Escape') { closeAllModals(); return; }
    if (tag === 'input' || tag === 'textarea' || tag === 'select') return;
    if (e.key === '?') { openModal('modal-help'); }
    else if (e.key === '/') { e.preventDefault(); $('search-input').focus(); }
    else if (e.key === 't') { $('btn-theme').click(); }
    else if (e.key === 'r') { openReplay(); }
    else if (e.key === 'd') { setTab('diff'); }
    else if (e.key === 'z') { $('btn-undo').click(); }
    else if (e.key === 'Z') { $('btn-redo').click(); }
    else if (e.key === 'j' || e.key === 'k') {
      const idx = state.deliveries.findIndex((x) => x.id === state.selectedDeliveryId);
      const next = e.key === 'j' ? idx + 1 : idx - 1;
      if (next >= 0 && next < state.deliveries.length) {
        state.selectedDeliveryId = state.deliveries[next].id;
        renderDeliveries();
        renderInspector();
      }
    }
  });

  // Live SSE updates
  const es = new EventSource('/api/events');
  es.onmessage = (ev) => {
    try {
      const msg = JSON.parse(ev.data);
      if (msg.event === 'delivery' || msg.event === 'refresh') loadAll();
    } catch (_) {}
  };
  es.onerror = () => { $('live-status').style.opacity = '0.4'; };
  es.onopen = () => { $('live-status').style.opacity = '1'; };

  loadAll();
})();

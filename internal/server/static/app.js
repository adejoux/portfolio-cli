(() => {
  const svg = document.querySelector('#graph');
  const viewport = document.querySelector('#viewport');
  const nodesLayer = document.querySelector('#nodes');
  const edgesLayer = document.querySelector('#edges');
  const drawer = document.querySelector('#drawer');
  const detail = document.querySelector('#detail');
  const search = document.querySelector('#search');
  const connection = document.querySelector('#connection');
  const revision = document.querySelector('#revision');
  const counts = document.querySelector('#counts');
  const lastEvent = document.querySelector('#last-event');
  const canvas = document.querySelector('#canvas');
  const milestonesView = document.querySelector('#milestones-view');
  const milestoneGrid = document.querySelector('#milestone-grid');
  const viewPortfolio = document.querySelector('#view-portfolio');
  const viewMilestones = document.querySelector('#view-milestones');
  const fitButton = document.querySelector('#fit');

  let graph = { revision: 0, nodes: [], edges: [] };
  let milestones = [];
  let currentView = 'portfolio';
  let selected = null;
  let apiToken = sessionStorage.getItem('portfolioToken') || '';

  async function apiFetch(path, options = {}, retry = true) {
    const headers = new Headers(options.headers || {});
    if (apiToken) headers.set('Authorization', `Bearer ${apiToken}`);
    const response = await fetch(path, { ...options, headers });
    if (response.status === 401 && retry) {
      const value = window.prompt('Portfolio server token');
      if (value) {
        apiToken = value.trim();
        sessionStorage.setItem('portfolioToken', apiToken);
        return apiFetch(path, options, false);
      }
    }
    return response;
  }

  let scale = 1, tx = 50, ty = 40;
  let dragging = false, startX = 0, startY = 0, baseX = 0, baseY = 0;

  const NS = 'http://www.w3.org/2000/svg';
  const W = 250, H = 70, XGAP = 330, YGAP = 105;

  function el(name, attrs = {}) {
    const n = document.createElementNS(NS, name);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v);
    return n;
  }

  function setConnection(state) {
    connection.className = state;
    connection.querySelector('span').textContent = state;
  }

  function depthMap(items, links) {
    const incoming = new Map(items.map(n => [n.id, []]));
    for (const e of links.filter(e => e.kind === 'hierarchy')) {
      if (incoming.has(e.target)) incoming.get(e.target).push(e.source);
    }
    const memo = new Map(), visiting = new Set();
    const depth = id => {
      if (memo.has(id)) return memo.get(id);
      if (visiting.has(id)) return 0;
      visiting.add(id);
      const parents = incoming.get(id) || [];
      const d = parents.length ? 1 + Math.max(...parents.map(depth)) : 0;
      visiting.delete(id); memo.set(id, d); return d;
    };
    items.forEach(n => depth(n.id));
    return memo;
  }

  function render() {
    const q = search.value.trim().toLowerCase();
    const visible = graph.nodes.filter(n => !q || [n.title,n.projectName,n.project,n.status,...(n.labels||[])].filter(Boolean).join(' ').toLowerCase().includes(q));
    const ids = new Set(visible.map(n => n.id));
    const links = graph.edges.filter(e => ids.has(e.source) && ids.has(e.target));
    const depths = depthMap(visible, links);
    const rows = new Map(), positions = new Map();

    visible.forEach(n => {
      const d = depths.get(n.id) || 0;
      const row = rows.get(d) || 0; rows.set(d, row + 1);
      positions.set(n.id, { x:d*XGAP, y:row*YGAP });
    });

    nodesLayer.replaceChildren();
    edgesLayer.replaceChildren();

    links.forEach(e => {
      const a = positions.get(e.source), b = positions.get(e.target);
      if (!a || !b) return;
      const x1=a.x+W, y1=a.y+H/2, x2=b.x, y2=b.y+H/2, mx=(x1+x2)/2;
      const p = el('path',{d:`M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}`,class:`edge ${e.kind}`});
      edgesLayer.appendChild(p);
    });

    visible.forEach(n => {
      const p=positions.get(n.id);
      const g=el('g',{class:`node ${n.kind} ${n.state==='closed'?'closed':''} ${selected?.id===n.id?'selected':''}`,transform:`translate(${p.x},${p.y})`});
      g.appendChild(el('rect',{width:W,height:H}));
      const title=el('text',{x:14,y:27});
      title.textContent=(n.kind==='epic'?'◈ ':'● ')+(n.title.length>34?n.title.slice(0,33)+'…':n.title);
      const meta=el('text',{x:14,y:49,class:'meta'});
      meta.textContent=[n.projectName||n.project,n.status||n.state].filter(Boolean).join(' · ');
      g.append(title,meta);
      g.addEventListener('click',async ev=>{
        ev.stopPropagation();
        selected=n;
        render();
        await loadDetail(n);
      });
      nodesLayer.appendChild(g);
    });
    applyTransform();
  }

  async function loadDetail(node) {
    if (!node) return;
    drawer.classList.add('open');
    detail.innerHTML=`<span class="kind">${escapeHtml(node.kind)}</span>
      <h2>${escapeHtml(node.title)}</h2>
      <div class="description loading">Loading content…</div>`;

    const collection = node.kind === 'epic' ? 'epics' : 'issues';
    try {
      const response = await apiFetch(`/api/v1/${collection}/${encodeURIComponent(node.id)}`);
      if (!response.ok) throw new Error(`detail HTTP ${response.status}`);
      const full = await response.json();

      // Keep graph-only presentation fields while replacing the lightweight
      // graph payload with the authoritative full WorkItemDTO.
      selected = {
        ...node,
        ...full,
        projectName: node.projectName || full.project,
        url: full.remote?.url || node.url || '',
      };
      render();
      showDetail(selected);
    } catch (error) {
      selected = {
        ...node,
        contentError: `detail endpoint: ${error.message}`,
      };
      render();
      showDetail(selected);
    }
  }

  // Safe, dependency-free Markdown renderer used by the Portfolio web UI.
  // Raw HTML is intentionally escaped. The supported subset covers the Markdown
  // constructs used most often in GitLab issues/epics: headings, paragraphs,
  // emphasis, links, code, blockquotes, lists/tasks, horizontal rules and tables.

  function renderMarkdown(markdown = '') {
    const source = String(markdown ?? '').replace(/\r\n?/g, '\n');
    if (!source.trim()) return '';

    const lines = source.split('\n');
    const out = [];
    let i = 0;

    const isFence = (line) => /^\s*(```+|~~~+)\s*([\w.+-]*)\s*$/.exec(line);
    const isHeading = (line) => /^\s{0,3}#{1,6}\s+/.test(line);
    const isHR = (line) => /^\s{0,3}((\*\s*){3,}|(-\s*){3,}|(_\s*){3,})\s*$/.test(line);
    const isQuote = (line) => /^\s{0,3}>\s?/.test(line);
    const isUL = (line) => /^\s{0,3}[-+*]\s+/.test(line);
    const isOL = (line) => /^\s{0,3}\d+[.)]\s+/.test(line);
    const isTableSeparator = (line) => {
      const cells = splitTableRow(line);
      return cells.length > 0 && cells.every((cell) => /^:?-{3,}:?$/.test(cell.trim()));
    };
    const beginsBlock = (index) => {
      const line = lines[index] ?? '';
      if (!line.trim()) return true;
      if (isFence(line) || isHeading(line) || isHR(line) || isQuote(line) || isUL(line) || isOL(line)) return true;
      return index + 1 < lines.length && line.includes('|') && isTableSeparator(lines[index + 1] ?? '');
    };

    while (i < lines.length) {
      const line = lines[i];

      if (!line.trim()) {
        i++;
        continue;
      }

      const fence = isFence(line);
      if (fence) {
        const marker = fence[1][0];
        const minLen = fence[1].length;
        const language = fence[2] || '';
        const code = [];
        i++;
        while (i < lines.length) {
          const close = new RegExp(`^\\s*${escapeRegExp(marker)}{${minLen},}\\s*$`);
          if (close.test(lines[i])) {
            i++;
            break;
          }
          code.push(lines[i]);
          i++;
        }
        const languageClass = language ? ` class="language-${escapeAttr(language)}"` : '';
        out.push(`<pre class="md-code-block"><code${languageClass}>${escapeHtml(code.join('\n'))}</code></pre>`);
        continue;
      }

      const heading = /^\s{0,3}(#{1,6})\s+(.+?)\s*#*\s*$/.exec(line);
      if (heading) {
        const level = heading[1].length;
        out.push(`<h${level}>${renderInline(heading[2])}</h${level}>`);
        i++;
        continue;
      }

      if (isHR(line)) {
        out.push('<hr>');
        i++;
        continue;
      }

      if (isQuote(line)) {
        const quote = [];
        while (i < lines.length && (isQuote(lines[i]) || !lines[i].trim())) {
          if (!lines[i].trim()) quote.push('');
          else quote.push(lines[i].replace(/^\s{0,3}>\s?/, ''));
          i++;
        }
        out.push(`<blockquote>${renderMarkdown(quote.join('\n'))}</blockquote>`);
        continue;
      }

      if (i + 1 < lines.length && line.includes('|') && isTableSeparator(lines[i + 1])) {
        const headers = splitTableRow(line);
        const alignments = splitTableRow(lines[i + 1]).map(tableAlignment);
        i += 2;
        const rows = [];
        while (i < lines.length && lines[i].trim() && lines[i].includes('|') && !beginsNonTableBlock(lines[i])) {
          rows.push(splitTableRow(lines[i]));
          i++;
        }
        const head = headers.map((cell, index) =>
          `<th${alignmentAttr(alignments[index])}>${renderInline(cell.trim())}</th>`
        ).join('');
        const body = rows.map((row) => `<tr>${headers.map((_, index) =>
          `<td${alignmentAttr(alignments[index])}>${renderInline((row[index] ?? '').trim())}</td>`
        ).join('')}</tr>`).join('');
        out.push(`<div class="md-table-wrap"><table><thead><tr>${head}</tr></thead><tbody>${body}</tbody></table></div>`);
        continue;
      }

      if (isUL(line) || isOL(line)) {
        const ordered = isOL(line);
        const tag = ordered ? 'ol' : 'ul';
        const items = [];
        while (i < lines.length) {
          const match = ordered
            ? /^\s{0,3}\d+[.)]\s+(.+)$/.exec(lines[i])
            : /^\s{0,3}[-+*]\s+(.+)$/.exec(lines[i]);
          if (!match) break;

          let content = match[1];
          const continuation = [];
          i++;
          while (
            i < lines.length &&
            lines[i].trim() &&
            !isUL(lines[i]) &&
            !isOL(lines[i]) &&
            !isFence(lines[i]) &&
            !isHeading(lines[i]) &&
            !isHR(lines[i]) &&
            !isQuote(lines[i])
          ) {
            continuation.push(lines[i].trim());
            i++;
          }
          if (continuation.length) content += ' ' + continuation.join(' ');

          const task = /^\[([ xX])\]\s+(.+)$/.exec(content);
          if (task) {
            const checked = task[1].toLowerCase() === 'x';
            items.push(`<li class="task-list-item"><input type="checkbox" disabled${checked ? ' checked' : ''}> <span>${renderInline(task[2])}</span></li>`);
          } else {
            items.push(`<li>${renderInline(content)}</li>`);
          }
        }
        const cls = items.some((item) => item.includes('task-list-item')) ? ' class="task-list"' : '';
        out.push(`<${tag}${cls}>${items.join('')}</${tag}>`);
        continue;
      }

      const paragraph = [line.trim()];
      i++;
      while (i < lines.length && !beginsBlock(i)) {
        paragraph.push(lines[i].trim());
        i++;
      }
      out.push(`<p>${renderInline(paragraph.join('\n'))}</p>`);
    }

    return out.join('\n');
  }

  function beginsNonTableBlock(line) {
    return /^\s{0,3}(#{1,6}\s+|>|```|~~~|[-+*]\s+|\d+[.)]\s+)/.test(line) ||
      /^\s{0,3}((\*\s*){3,}|(-\s*){3,}|(_\s*){3,})\s*$/.test(line);
  }

    function renderInline(value = '') {
    const htmlTokens = [];
    const token = (html) => {
      const placeholder = `\u0000HTML${htmlTokens.length}\u0000`;
      htmlTokens.push(html);
      return placeholder;
    };

    let text = String(value);

    text = text.replace(/`([^`\n]+)`/g, (_, code) =>
      token(`<code>${escapeHtml(code)}</code>`)
    );

    text = text.replace(/!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)/g, (whole, alt, src, title) => {
      const safe = safeHref(src);
      if (!safe) return whole;
      const titleAttr = title ? ` title="${escapeAttr(title)}"` : '';
      return token(`<img src="${escapeAttr(safe)}" alt="${escapeAttr(alt)}"${titleAttr} loading="lazy">`);
    });

    text = text.replace(/\[([^\]]+)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)/g, (whole, label, href, title) => {
      const safe = safeHref(href);
      if (!safe) return whole;
      const titleAttr = title ? ` title="${escapeAttr(title)}"` : '';
      return token(`<a href="${escapeAttr(safe)}"${titleAttr} target="_blank" rel="noopener noreferrer">${renderInline(label)}</a>`);
    });

    text = text.replace(/(^|[\s(])((?:https?:\/\/)[^\s<]+[^<.,:;"')\]\s])/g, (_, prefix, href) =>
      `${prefix}${token(`<a href="${escapeAttr(href)}" target="_blank" rel="noopener noreferrer">${escapeHtml(href)}</a>`)}`
    );

    text = escapeHtml(text);

    text = text
      .replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>')
      .replace(/__([^_\n]+)__/g, '<strong>$1</strong>')
      .replace(/~~([^~\n]+)~~/g, '<del>$1</del>')
      .replace(/(^|[^\w])\*([^*\n]+)\*(?!\*)/g, '$1<em>$2</em>')
      .replace(/(^|[^\w])_([^_\n]+)_(?!\w)/g, '$1<em>$2</em>');

    text = text.replace(/ {2}\n/g, '<br>').replace(/\n/g, ' ');
    text = text.replace(/\u0000HTML(\d+)\u0000/g, (_, index) => htmlTokens[Number(index)] ?? '');
    return text;
  }
  function splitTableRow(line) {
    let text = String(line).trim();
    if (text.startsWith('|')) text = text.slice(1);
    if (text.endsWith('|')) text = text.slice(0, -1);

    const cells = [];
    let current = '';
    let escaped = false;
    for (const char of text) {
      if (escaped) {
        current += char;
        escaped = false;
        continue;
      }
      if (char === '\\') {
        escaped = true;
        current += char;
        continue;
      }
      if (char === '|') {
        cells.push(current.replace(/\\\|/g, '|'));
        current = '';
        continue;
      }
      current += char;
    }
    cells.push(current.replace(/\\\|/g, '|'));
    return cells;
  }

  function tableAlignment(cell) {
    const value = String(cell).trim();
    if (value.startsWith(':') && value.endsWith(':')) return 'center';
    if (value.endsWith(':')) return 'right';
    if (value.startsWith(':')) return 'left';
    return '';
  }

  function alignmentAttr(alignment) {
    return alignment ? ` style="text-align:${alignment}"` : '';
  }

  function safeHref(value) {
    const href = String(value ?? '').trim();
    if (!href) return '';
    if (/^(https?:|mailto:)/i.test(href)) return href;
    if (/^(\/|#|\.\.?\/)/.test(href)) return href;
    return '';
  }

  function decodeHtmlEntities(value) {
    return String(value)
      .replace(/&amp;/g, '&')
      .replace(/&quot;/g, '"')
      .replace(/&#39;/g, "'");
  }

  function escapeHtml(value = '') {
    return String(value).replace(/[&<>"']/g, (char) => ({
      '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
    }[char]));
  }

  function escapeAttr(value = '') {
    return escapeHtml(value);
  }

  function escapeRegExp(value = '') {
    return String(value).replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }


  function showDetail(n) {
    if (!n) { drawer.classList.remove('open'); detail.innerHTML=''; return; }

    const chips=(n.labels||[]).map(x=>`<span>${escapeHtml(x)}</span>`).join('');
    const assignees=(n.assignees||[]).map(x=>`<span>${escapeHtml(x)}</span>`).join('');
    const dependencies=(n.dependsOn||[]).map(x=>`<span>${escapeHtml(x)}</span>`).join('');
    const remoteURL=n.remote?.url || n.url || '';

    detail.innerHTML=`<span class="kind">${escapeHtml(n.kind)}</span><h2>${escapeHtml(n.title)}</h2>
      <dl>
        <div><dt>State</dt><dd>${escapeHtml(n.state||'')}</dd></div>
        ${n.status?`<div><dt>Status</dt><dd>${escapeHtml(n.status)}</dd></div>`:''}
        ${(n.projectName||n.project)?`<div><dt>Project</dt><dd>${escapeHtml(n.projectName||n.project)}</dd></div>`:''}
        ${n.parent?`<div><dt>Parent</dt><dd>${escapeHtml(n.parent)}</dd></div>`:''}
        ${n.milestone?`<div><dt>Milestone</dt><dd>${escapeHtml(n.milestone)}</dd></div>`:''}
        ${n.remote?.reference?`<div><dt>GitLab</dt><dd>${escapeHtml(n.remote.reference)}</dd></div>`:''}
      </dl>

      ${chips?`<h3>Labels</h3><div class="chips">${chips}</div>`:''}
      ${assignees?`<h3>Assignees</h3><div class="chips">${assignees}</div>`:''}
      ${dependencies?`<h3>Depends on</h3><div class="chips">${dependencies}</div>`:''}

      <h3>Content ${n.contentSource?`<span class="content-source">${escapeHtml(n.contentSource)}</span>`:''}</h3>
      <div class="description markdown-body">${(n.content ?? n.description)?renderMarkdown(n.content ?? n.description):'<span class="empty">No content available.</span>'}</div>
      ${n.contentError?`<div class="content-warning">${escapeHtml(n.contentError)}</div>`:''}

      ${remoteURL?`<a class="remote" target="_blank" rel="noopener noreferrer" href="${escapeAttr(remoteURL)}">Open in GitLab ↗</a>`:''}`;
    drawer.classList.add('open');
  }

  function escapeHtml(s='') { return String(s).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }
  function escapeAttr(s='') { return escapeHtml(s); }
  function applyTransform(){viewport.setAttribute('transform',`translate(${tx} ${ty}) scale(${scale})`)}
  function fit(){
    const box=viewport.getBBox(); if(!box.width||!box.height)return;
    const r=svg.getBoundingClientRect(), pad=60;
    scale=Math.min(1.2,(r.width-pad*2)/box.width,(r.height-pad*2)/box.height);
    tx=(r.width-box.width*scale)/2-box.x*scale;ty=(r.height-box.height*scale)/2-box.y*scale;applyTransform();
  }

  function actionSymbol(action) {
    return ({create:'+',update:'↑',pull:'↓',conflict:'!',blocked:'×',close:'−',noop:'='})[action] || '·';
  }

  async function showSyncPlan() {
    drawer.classList.add('open');
    detail.innerHTML='<span class="kind">sync</span><h2>GitLab sync plan</h2><div class="description loading">Calculating three-way diff…</div>';
    try {
      const response = await apiFetch('/api/v1/sync/plan', {
        method: 'POST',
        headers: {'Content-Type':'application/json'},
        body: '{}',
      });
      if (!response.ok) throw new Error(`sync plan HTTP ${response.status}: ${await response.text()}`);
      const plan = await response.json();
      const changes = [...(plan.milestones || []), ...(plan.plan?.changes || [])]
        .filter(change => change.action !== 'noop');
      const rows = changes.length ? changes.map(change => `
        <div class="sync-change ${escapeAttr(change.action)}">
          <span class="sync-symbol">${escapeHtml(actionSymbol(change.action))}</span>
          <div><b>${escapeHtml(change.title)}</b><small>${escapeHtml(change.kind)} · ${escapeHtml(change.action)}${change.fields?.length ? ' · '+escapeHtml(change.fields.join(', ')) : ''}</small></div>
        </div>`).join('') : '<div class="description empty">No changes.</div>';
      detail.innerHTML=`<span class="kind">sync</span><h2>GitLab sync plan</h2>
        <div class="sync-summary">${changes.length} change(s) · revision ${plan.revision}</div>
        <div class="sync-list">${rows}</div>
        ${changes.length ? '<button class="remote" id="apply-sync">Apply plan</button>' : ''}`;
      const apply=document.querySelector('#apply-sync');
      if(apply) apply.onclick=()=>applySync(plan.revision);
    } catch(error) {
      detail.innerHTML=`<span class="kind">sync</span><h2>GitLab sync plan</h2><div class="description error">${escapeHtml(error.message)}</div>`;
    }
  }

  async function applySync(revision) {
    const button=document.querySelector('#apply-sync');
    if(button){button.disabled=true;button.textContent='Starting…';}
    try {
      const response=await apiFetch('/api/v1/sync/apply',{
        method:'POST',
        headers:{'Content-Type':'application/json','If-Match':`"${revision}"`},
        body:JSON.stringify({conflictPolicy:'fail'})
      });
      if(!response.ok) throw new Error(`sync apply HTTP ${response.status}: ${await response.text()}`);
      const op=await response.json();
      await showOperation(op.id);
    } catch(error) {
      detail.innerHTML+=`<div class="description error">${escapeHtml(error.message)}</div>`;
    }
  }

  async function showOperations() {
    drawer.classList.add('open');
    detail.innerHTML='<span class="kind">operations</span><h2>Recent operations</h2><div class="description loading">Loading…</div>';
    try {
      const response=await apiFetch('/api/v1/operations');
      if(!response.ok) throw new Error(`operations HTTP ${response.status}`);
      const operations=await response.json();
      const rows=operations.length ? operations.map(op=>`
        <button class="operation-row" data-op="${escapeAttr(op.id)}">
          <b>${escapeHtml(op.kind)}</b>
          <small>${escapeHtml(op.status)} · ${op.progress}/${op.total || '—'}</small>
        </button>`).join('') : '<div class="description empty">No operations yet.</div>';
      detail.innerHTML=`<span class="kind">operations</span><h2>Recent operations</h2><div class="operation-list">${rows}</div>`;
      detail.querySelectorAll('[data-op]').forEach(button=>button.onclick=()=>showOperation(button.dataset.op));
    } catch(error) {
      detail.innerHTML=`<span class="kind">operations</span><h2>Recent operations</h2><div class="description error">${escapeHtml(error.message)}</div>`;
    }
  }

  async function showOperation(id) {
    drawer.classList.add('open');
    const response=await apiFetch(`/api/v1/operations/${encodeURIComponent(id)}`);
    if(!response.ok){
      detail.innerHTML=`<span class="kind">operation</span><h2>${escapeHtml(id)}</h2><div class="description error">HTTP ${response.status}</div>`;
      return;
    }
    const op=await response.json();
    const result=op.result ? `<pre class="operation-result">${escapeHtml(JSON.stringify(op.result,null,2))}</pre>` : '';
    detail.innerHTML=`<span class="kind">${escapeHtml(op.status)}</span><h2>${escapeHtml(op.kind)}</h2>
      <dl><div><dt>ID</dt><dd>${escapeHtml(op.id)}</dd></div><div><dt>Progress</dt><dd>${op.progress}/${op.total || '—'}</dd></div></dl>
      ${op.message?`<div class="description">${escapeHtml(op.message)}</div>`:''}
      ${op.error?`<div class="description error">${escapeHtml(op.error)}</div>`:''}${result}`;
    if(op.status==='queued'||op.status==='running') setTimeout(()=>showOperation(id),700);
  }

  function renderCurrentView() {
    if (currentView === 'milestones') {
      renderMilestones();
    } else {
      render();
    }
  }

  async function switchView(view) {
    currentView = view;
    const milestoneMode = view === 'milestones';
    canvas.hidden = milestoneMode;
    milestonesView.hidden = !milestoneMode;
    viewPortfolio.classList.toggle('active', !milestoneMode);
    viewMilestones.classList.toggle('active', milestoneMode);
    fitButton.hidden = milestoneMode;
    search.placeholder = milestoneMode
      ? 'Filter milestones by title, state or date…'
      : 'Filter title, project, status or label…';

    selected = null;
    showDetail(null);

    if (milestoneMode) {
      await loadMilestones();
    } else {
      render();
      setTimeout(fit, 20);
    }
  }

  async function loadMilestones() {
    const response = await apiFetch('/api/v1/milestones-view');
    if (!response.ok) throw new Error(`milestones HTTP ${response.status}`);
    const payload = await response.json();
    milestones = payload.milestones || [];
    revision.textContent = `revision ${payload.revision}`;
    renderMilestones();
  }

  function milestoneDateLabel(m) {
    if (m.startDate && m.dueDate) return `${m.startDate} → ${m.dueDate}`;
    if (m.dueDate) return `Due ${m.dueDate}`;
    if (m.startDate) return `Starts ${m.startDate}`;
    return 'No dates';
  }

  function renderMilestones() {
    const q = search.value.trim().toLowerCase();
    const visible = milestones.filter(m => !q || [
      m.title, m.state, m.startDate, m.dueDate
    ].filter(Boolean).join(' ').toLowerCase().includes(q));

    if (!visible.length) {
      milestoneGrid.innerHTML = '<div class="milestone-empty">No milestones match this view.</div>';
      return;
    }

    milestoneGrid.innerHTML = visible.map(m => `
      <button class="milestone-card ${escapeAttr((m.state || '').toLowerCase())}" data-milestone="${escapeAttr(m.id)}">
        <div class="milestone-card-head">
          <span class="milestone-state">${escapeHtml(m.state || 'open')}</span>
          <span class="milestone-progress-value">${m.progress || 0}%</span>
        </div>
        <h3>${escapeHtml(m.title)}</h3>
        <div class="milestone-dates">${escapeHtml(milestoneDateLabel(m))}</div>
        <div class="milestone-progress"><i style="width:${Math.max(0,Math.min(100,m.progress || 0))}%"></i></div>
        <div class="milestone-stats">
          <span><b>${m.totalItems || 0}</b> items</span>
          <span><b>${m.openItems || 0}</b> open</span>
          <span><b>${m.closedItems || 0}</b> closed</span>
        </div>
        <div class="milestone-kinds">
          <span>◈ ${m.epics || 0} epics</span>
          <span>● ${m.issues || 0} issues</span>
        </div>
      </button>
    `).join('');

    milestoneGrid.querySelectorAll('[data-milestone]').forEach(card => {
      card.onclick = () => showMilestoneDetail(card.dataset.milestone);
    });
  }

  async function showMilestoneDetail(id) {
    drawer.classList.add('open');
    detail.innerHTML = `<span class="kind">milestone</span><h2>Loading…</h2>
      <div class="description loading">Loading milestone details…</div>`;
    try {
      const response = await apiFetch(`/api/v1/milestones/${encodeURIComponent(id)}/view`);
      if (!response.ok) throw new Error(`milestone detail HTTP ${response.status}`);
      const m = await response.json();
      const items = m.items || [];
      const itemRows = items.length ? items.map(item => `
        <button class="milestone-item" data-item="${escapeAttr(item.id)}">
          <span class="milestone-item-kind">${item.kind === 'epic' ? '◈' : '●'}</span>
          <span class="milestone-item-main">
            <b>${escapeHtml(item.title)}</b>
            <small>${escapeHtml([item.project, item.status || item.state].filter(Boolean).join(' · '))}</small>
          </span>
          <span class="milestone-item-state ${escapeAttr((item.state || '').toLowerCase())}">${escapeHtml(item.state || '')}</span>
        </button>
      `).join('') : '<div class="description empty">No work items attached.</div>';

      const remoteURL = m.remote?.url || '';
      detail.innerHTML = `
        <span class="kind">milestone</span>
        <h2>${escapeHtml(m.title)}</h2>
        <dl>
          <div><dt>State</dt><dd>${escapeHtml(m.state || '')}</dd></div>
          ${m.startDate ? `<div><dt>Start</dt><dd>${escapeHtml(m.startDate)}</dd></div>` : ''}
          ${m.dueDate ? `<div><dt>Due</dt><dd>${escapeHtml(m.dueDate)}</dd></div>` : ''}
          <div><dt>Progress</dt><dd>${m.progress || 0}% · ${m.closedItems || 0}/${m.totalItems || 0} closed</dd></div>
          <div><dt>Work items</dt><dd>${m.epics || 0} epics · ${m.issues || 0} issues</dd></div>
        </dl>
        <div class="milestone-progress detail-progress"><i style="width:${Math.max(0,Math.min(100,m.progress || 0))}%"></i></div>
        ${m.description ? `<h3>Description</h3><div class="description markdown-body">${renderMarkdown(m.description)}</div>` : ''}
        <h3>Work items</h3>
        <div class="milestone-item-list">${itemRows}</div>
        ${remoteURL ? `<a class="remote" href="${escapeAttr(remoteURL)}" target="_blank" rel="noopener noreferrer">Open in GitLab ↗</a>` : ''}
      `;

      detail.querySelectorAll('[data-item]').forEach(button => {
        button.onclick = async () => {
          const item = items.find(candidate => candidate.id === button.dataset.item);
          if (!item) return;
          const graphNode = graph.nodes.find(node => node.id === item.id) || {
            ...item,
            projectName: item.project,
          };
          selected = graphNode;
          await loadDetail(graphNode);
        };
      });
    } catch (error) {
      detail.innerHTML = `<span class="kind">milestone</span><h2>Milestone</h2>
        <div class="description error">${escapeHtml(error.message)}</div>`;
    }
  }

  async function load() {
    const [gr,pr]=await Promise.all([apiFetch('/api/v1/graph'),apiFetch('/api/v1/portfolio')]);
    if(!gr.ok||!pr.ok)throw new Error(`HTTP ${gr.status}/${pr.status}`);
    graph=await gr.json();const p=await pr.json();
    revision.textContent=`revision ${graph.revision}`;
    counts.innerHTML=`<span><b>${p.counts.epics}</b> epics</span><span><b>${p.counts.issues}</b> issues</span><span><b>${p.counts.milestones}</b> milestones</span><span><b>${p.counts.projects}</b> projects</span>`;
    render();setConnection('connected');
  }

  search.addEventListener('input',renderCurrentView);
  document.querySelector('#close').onclick=()=>{selected=null;showDetail(null);renderCurrentView()};
  document.querySelector('#fit').onclick=fit;
  viewPortfolio.onclick=()=>switchView('portfolio').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  viewMilestones.onclick=()=>switchView('milestones').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  document.querySelector('#sync-plan').onclick=showSyncPlan;
  document.querySelector('#operations').onclick=showOperations;
  svg.addEventListener('click',e=>{
    // Only a real canvas click closes the drawer. Node clicks are handled by
    // the node itself and must never be turned into pane clicks.
    if (e.target?.closest?.('.node')) return;
    selected=null;
    showDetail(null);
    render();
  });
  svg.addEventListener('wheel',e=>{e.preventDefault();const rect=svg.getBoundingClientRect();const mx=e.clientX-rect.left,my=e.clientY-rect.top;const old=scale;scale=Math.max(.25,Math.min(2.5,scale*(e.deltaY<0?1.1:.9)));tx=mx-(mx-tx)*(scale/old);ty=my-(my-ty)*(scale/old);applyTransform()},{passive:false});
  svg.addEventListener('pointerdown',e=>{
    // Do not capture a pointer that started on a node. Capturing it on the
    // parent SVG retargets pointerup/click to the canvas in browsers, which
    // prevents the node click handler (and therefore the detail API call)
    // from firing.
    if (e.target?.closest?.('.node')) return;
    dragging=true;
    svg.classList.add('dragging');
    startX=e.clientX;
    startY=e.clientY;
    baseX=tx;
    baseY=ty;
    svg.setPointerCapture(e.pointerId);
  });
  svg.addEventListener('pointermove',e=>{if(!dragging)return;tx=baseX+(e.clientX-startX);ty=baseY+(e.clientY-startY);applyTransform()});
  svg.addEventListener('pointerup',e=>{
    if(!dragging)return;
    dragging=false;
    svg.classList.remove('dragging');
    if(svg.hasPointerCapture?.(e.pointerId)) svg.releasePointerCapture(e.pointerId);
  });
  svg.addEventListener('pointercancel',e=>{
    dragging=false;
    svg.classList.remove('dragging');
    if(svg.hasPointerCapture?.(e.pointerId)) svg.releasePointerCapture(e.pointerId);
  });

  load().then(()=>setTimeout(fit,20)).catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  async function streamEvents() {
    while (true) {
      try {
        const response = await apiFetch('/api/v1/events');
        if (!response.ok || !response.body) throw new Error(`events HTTP ${response.status}`);
        setConnection('connected');
        const reader = response.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        while (true) {
          const { value, done } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          let boundary;
          while ((boundary = buffer.indexOf('\n\n')) >= 0) {
            const block = buffer.slice(0, boundary);
            buffer = buffer.slice(boundary + 2);
            let type = 'message', data = '';
            for (const line of block.split('\n')) {
              if (line.startsWith('event:')) type = line.slice(6).trim();
              if (line.startsWith('data:')) data += line.slice(5).trim();
            }
            if (!data) continue;
            const event = JSON.parse(data);
            if (type === 'portfolio.ready') {
              lastEvent.textContent = `ready r${event.revision}`;
            } else if (type === 'portfolio.changed') {
              lastEvent.textContent = `changed r${event.revision}`;
              await load();
              if (currentView === 'milestones') await loadMilestones();
            } else if (type === 'portfolio.reload_failed') {
              setConnection('error');
              lastEvent.textContent = event?.data?.error || 'reload failed';
            }
          }
        }
      } catch (error) {
        setConnection('reconnecting');
        lastEvent.textContent = error.message;
      }
      await new Promise(resolve => setTimeout(resolve, 1200));
    }
  }
  streamEvents();
})();
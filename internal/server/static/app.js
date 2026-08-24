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
  const viewIssues = document.querySelector('#view-issues');
  const viewEpics = document.querySelector('#view-epics');
  const viewMilestones = document.querySelector('#view-milestones');
  const workItemsView = document.querySelector('#work-items-view');
  const workItemsShell = document.querySelector('#work-items-shell');
  const fitButton = document.querySelector('#fit');

  let graph = { revision: 0, nodes: [], edges: [] };
  let portfolioData = { remote:'', projects:[], epics:[], issues:[], milestones:[], counts:{} };
  let milestones = [];
  let currentView = 'portfolio';
  let tableFilters = {
    project: '',
    status: '',
    state: '',
    milestone: '',
    label: '',
    assignee: '',
    sort: 'updatedAt',
    direction: 'desc',
  };
  let selected = null;
  let detailRevision = 0;
  let remoteOptions = [];
  let importState = {
    kind: 'issues',
    remote: '',
    items: [],
    selected: new Set(),
    search: '',
    cursor: '',
    hasNextPage: false,
    loading: false,
    error: '',
  };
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
    detailRevision = graph.revision;
    drawer.classList.add('open');
    detail.innerHTML=`<span class="kind">${escapeHtml(node.kind)}</span>
      <h2>${escapeHtml(node.title)}</h2>
      <div class="description loading">Loading content…</div>`;

    const collection = node.kind === 'epic' ? 'epics' : 'issues';
    try {
      const response = await apiFetch(`/api/v1/${collection}/${encodeURIComponent(node.id)}`);
      if (!response.ok) throw new Error(`detail HTTP ${response.status}`);
      const full = await response.json();
      detailRevision = responseRevision(response) || graph.revision;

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

      <div class="drawer-actions">
        <button class="secondary-action" id="edit-item">Edit</button>
        ${remoteURL?`<a class="remote compact" target="_blank" rel="noopener noreferrer" href="${escapeAttr(remoteURL)}">Open in GitLab ↗</a>`:''}
      </div>`;
    drawer.classList.add('open');
    const editButton = detail.querySelector('#edit-item');
    if (editButton) editButton.onclick = () => showEditItem(n);
  }

  function responseRevision(response) {
    const raw = response.headers.get('X-Portfolio-Revision') || response.headers.get('ETag') || '';
    const clean = raw.replace(/^W\//, '').replace(/"/g, '').trim();
    const parsed = Number(clean);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
  }

  function splitList(value='') {
    return String(value).split(/[\n,]/).map(v => v.trim()).filter(Boolean);
  }

  function optionList(items, selectedValue, emptyLabel='—') {
    const options = [`<option value="">${escapeHtml(emptyLabel)}</option>`];
    const selected = String(selectedValue || '').trim().toLowerCase();
    for (const item of items || []) {
      const value = item.id || item.slug || '';
      const label = item.name || item.title || value;
      const matches = [item.id, item.slug, item.title].filter(Boolean).some(candidate =>
        String(candidate).trim().toLowerCase() === selected
      );
      options.push(`<option value="${escapeAttr(value)}"${matches?' selected':''}>${escapeHtml(label)}</option>`);
    }
    return options.join('');
  }

  function projectOptions(selectedValue='') {
    const options = [`<option value="">Select project…</option>`];
    for (const project of portfolioData.projects || []) {
      options.push(`<option value="${escapeAttr(project.id)}"${project.id===selectedValue?' selected':''}>${escapeHtml(project.name)} (${escapeHtml(project.id)})</option>`);
    }
    return options.join('');
  }

  function showEditItem(item) {
    const isIssue = item.kind === 'issue';
    drawer.classList.add('open');
    detail.innerHTML = `
      <span class="kind">${escapeHtml(item.kind)}</span>
      <h2>Edit ${escapeHtml(item.title)}</h2>
      <form id="item-form" class="item-form">
        <label>Title<input name="title" required value="${escapeAttr(item.title || '')}"></label>
        <div class="form-row">
          <label>State<select name="state">
            <option value="open"${item.state==='open'?' selected':''}>Open</option>
            <option value="closed"${item.state==='closed'?' selected':''}>Closed</option>
          </select></label>
          ${isIssue?`<label>Status<input name="status" value="${escapeAttr(item.status || '')}" placeholder="To do"></label>`:''}
        </div>
        ${isIssue?`<label>Project<select name="project" required>${projectOptions(item.project || '')}</select></label>`:''}
        <div class="form-row">
          <label>Parent epic<select name="parent">${optionList((portfolioData.epics||[]).filter(epic=>epic.id!==item.id), item.parent || '', 'No parent')}</select></label>
          <label>Milestone<select name="milestone">${optionList(portfolioData.milestones || [], item.milestone || '', 'No milestone')}</select></label>
        </div>
        <label>Labels<input name="labels" value="${escapeAttr((item.labels || []).join(', '))}" placeholder="backend, oauth"></label>
        <label>Assignees<input name="assignees" value="${escapeAttr((item.assignees || []).join(', '))}" placeholder="alice, bob"></label>
        <label>Depends on<input name="dependsOn" value="${escapeAttr((item.dependsOn || []).join(', '))}" placeholder="iss_xxx, epc_xxx"></label>
        <div class="markdown-editor">
          <div class="editor-head"><b>Markdown</b><button type="button" id="toggle-preview">Preview</button></div>
          <textarea name="description" rows="18">${escapeHtml(item.content ?? item.description ?? '')}</textarea>
          <div class="markdown-preview markdown-body" hidden></div>
        </div>
        <div class="form-error" id="form-error"></div>
        <div class="drawer-actions">
          <button type="button" class="secondary-action" id="cancel-edit">Cancel</button>
          <button type="submit" class="primary-action">Save</button>
        </div>
      </form>`;

    const form = detail.querySelector('#item-form');
    const textarea = form.elements.description;
    const preview = detail.querySelector('.markdown-preview');
    const toggle = detail.querySelector('#toggle-preview');
    let previewing = false;
    const updatePreview = () => { preview.innerHTML = renderMarkdown(textarea.value); };
    textarea.addEventListener('input', updatePreview);
    toggle.onclick = () => {
      previewing = !previewing;
      textarea.hidden = previewing;
      preview.hidden = !previewing;
      toggle.textContent = previewing ? 'Edit Markdown' : 'Preview';
      if (previewing) updatePreview();
    };
    detail.querySelector('#cancel-edit').onclick = () => showDetail(item);

    form.onsubmit = async (event) => {
      event.preventDefault();
      const errorBox = detail.querySelector('#form-error');
      errorBox.textContent = '';
      const submit = form.querySelector('[type="submit"]');
      submit.disabled = true;
      submit.textContent = 'Saving…';
      const body = {
        title: form.elements.title.value.trim(),
        state: form.elements.state.value,
        parent: form.elements.parent.value,
        milestone: form.elements.milestone.value,
        labels: splitList(form.elements.labels.value),
        assignees: splitList(form.elements.assignees.value),
        dependsOn: splitList(form.elements.dependsOn.value),
        description: textarea.value,
      };
      if (isIssue) {
        body.project = form.elements.project.value;
        body.status = form.elements.status.value.trim();
      }
      try {
        const response = await apiFetch(`/api/v1/${isIssue?'issues':'epics'}/${encodeURIComponent(item.id)}`, {
          method: 'PATCH',
          headers: {
            'Content-Type': 'application/json',
            'If-Match': `"${detailRevision || graph.revision}"`,
          },
          body: JSON.stringify(body),
        });
        if (!response.ok) {
          const problem = await response.json().catch(() => ({}));
          if (response.status === 409) {
            throw new Error(`Concurrent modification detected. Current revision: ${problem.currentRevision ?? responseRevision(response) ?? '?'}. Reload the item before saving.`);
          }
          throw new Error(problem.detail || `save HTTP ${response.status}`);
        }
        const updated = await response.json();
        detailRevision = responseRevision(response) || detailRevision;
        await load();
        const node = graph.nodes.find(candidate => candidate.id === updated.id) || updated;
        selected = {...node, ...updated, projectName: node.projectName || updated.project};
        showDetail(selected);
        lastEvent.textContent = `saved ${updated.kind} · r${detailRevision || graph.revision}`;
      } catch (error) {
        errorBox.textContent = error.message;
      } finally {
        submit.disabled = false;
        submit.textContent = 'Save';
      }
    };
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

  async function showCreateItem(defaultKind='issue') {
    const kind = defaultKind === 'epic' ? 'epic' : 'issue';
    const isIssue = kind === 'issue';
    selected = null;
    drawer.classList.add('open');
    detail.innerHTML = `
      <span class="kind">create</span>
      <h2>Create work item</h2>
      <div class="kind-tabs">
        <button type="button" data-create-kind="issue" class="${isIssue?'active':''}">Issue</button>
        <button type="button" data-create-kind="epic" class="${!isIssue?'active':''}">Epic</button>
      </div>
      <form id="create-form" class="item-form">
        <label>Title<input name="title" required autofocus placeholder="${isIssue?'Add OAuth tracing':'Authentication roadmap'}"></label>
        ${isIssue?`<div class="form-row">
          <label>Project<select name="project" required>${projectOptions('')}</select></label>
          <label>Status<input name="status" value="To do"></label>
        </div>`:''}
        <div class="form-row">
          <label>Parent epic<select name="parent">${optionList(portfolioData.epics || [], '', 'No parent')}</select></label>
          <label>Milestone<select name="milestone">${optionList(portfolioData.milestones || [], '', 'No milestone')}</select></label>
        </div>
        <label>Labels<input name="labels" placeholder="backend, oauth"></label>
        <label>Assignees<input name="assignees" placeholder="alice, bob"></label>
        <label>Depends on<input name="dependsOn" placeholder="iss_xxx, epc_xxx"></label>
        <div class="markdown-editor">
          <div class="editor-head"><b>Markdown</b><button type="button" id="toggle-create-preview">Preview</button></div>
          <textarea name="description" rows="18" placeholder="Describe the work item…"></textarea>
          <div class="markdown-preview markdown-body" hidden></div>
        </div>
        <div class="form-error" id="create-error"></div>
        <div class="drawer-actions">
          <button type="button" class="secondary-action" id="cancel-create">Cancel</button>
          <button type="submit" class="primary-action">Create ${isIssue?'issue':'epic'}</button>
        </div>
      </form>`;

    detail.querySelectorAll('[data-create-kind]').forEach(button => {
      button.onclick = () => showCreateItem(button.dataset.createKind);
    });
    detail.querySelector('#cancel-create').onclick = () => {
      showDetail(null);
      renderCurrentView();
    };

    const form = detail.querySelector('#create-form');
    const textarea = form.elements.description;
    const preview = detail.querySelector('.markdown-preview');
    const toggle = detail.querySelector('#toggle-create-preview');
    let previewing = false;
    const updatePreview = () => { preview.innerHTML = renderMarkdown(textarea.value); };
    textarea.addEventListener('input', updatePreview);
    toggle.onclick = () => {
      previewing = !previewing;
      textarea.hidden = previewing;
      preview.hidden = !previewing;
      toggle.textContent = previewing ? 'Edit Markdown' : 'Preview';
      if (previewing) updatePreview();
    };

    form.onsubmit = async (event) => {
      event.preventDefault();
      const errorBox = detail.querySelector('#create-error');
      errorBox.textContent = '';
      const submit = form.querySelector('[type="submit"]');
      submit.disabled = true;
      submit.textContent = 'Creating…';
      const body = {
        title: form.elements.title.value.trim(),
        parent: form.elements.parent.value,
        milestone: form.elements.milestone.value,
        labels: splitList(form.elements.labels.value),
        assignees: splitList(form.elements.assignees.value),
        dependsOn: splitList(form.elements.dependsOn.value),
        description: textarea.value,
      };
      if (isIssue) {
        body.project = form.elements.project.value;
        body.status = form.elements.status.value.trim();
      }
      try {
        const response = await apiFetch(`/api/v1/${isIssue?'issues':'epics'}`, {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            'If-Match': `"${graph.revision}"`,
          },
          body: JSON.stringify(body),
        });
        if (!response.ok) {
          const problem = await response.json().catch(() => ({}));
          if (response.status === 409) throw new Error(`Portfolio changed while creating. Reload and retry (revision ${problem.currentRevision ?? '?'}).`);
          throw new Error(problem.detail || `create HTTP ${response.status}`);
        }
        const created = await response.json();
        detailRevision = responseRevision(response) || graph.revision;
        await load();
        currentView = 'portfolio';
        setViewVisibility('portfolio');
        const node = graph.nodes.find(candidate => candidate.id === created.id) || created;
        selected = {...node, ...created, projectName: node.projectName || created.project};
        showDetail(selected);
        lastEvent.textContent = `created ${created.kind} · r${detailRevision || graph.revision}`;
      } catch (error) {
        errorBox.textContent = error.message;
      } finally {
        submit.disabled = false;
        submit.textContent = `Create ${isIssue?'issue':'epic'}`;
      }
    };
  }

  async function loadRemotes() {
    if (remoteOptions.length) return remoteOptions;
    const response = await apiFetch('/api/v1/remotes');
    if (!response.ok) throw new Error(`remotes HTTP ${response.status}`);
    remoteOptions = await response.json();
    if (!importState.remote) {
      importState.remote =
        remoteOptions.find(remote => remote.active)?.name ||
        portfolioData.remote ||
        remoteOptions[0]?.name ||
        '';
    }
    return remoteOptions;
  }

  function importItemKey(item) {
    if (importState.kind === 'issues') {
      return `${item.projectId || item.projectPath || 'unmapped'}:${item.iid}`;
    }
    return `epic:${item.iid}`;
  }

  function visibleImportItems() {
    const q = importState.search.trim().toLowerCase();
    if (!q) return importState.items;
    return importState.items.filter(item => [
      item.title, item.state, item.projectName, item.projectPath, item.iid
    ].filter(Boolean).join(' ').toLowerCase().includes(q));
  }

  function renderImportPanel() {
    drawer.classList.add('open');
    const visible = visibleImportItems();
    const eligible = visible.filter(item => importState.kind === 'epics' || item.mapped);
    const allVisibleSelected = eligible.length > 0 && eligible.every(item => importState.selected.has(importItemKey(item)));
    const rows = visible.length ? visible.map(item => {
      const key = importItemKey(item);
      const disabled = importState.kind === 'issues' && !item.mapped;
      const checked = importState.selected.has(key);
      const meta = importState.kind === 'issues'
        ? [item.projectName || item.projectPath || 'Unmapped project', `#${item.iid}`, item.state].filter(Boolean).join(' · ')
        : [`&${item.iid}`, item.state].filter(Boolean).join(' · ');
      return `<label class="import-row ${disabled?'disabled':''}">
        <input type="checkbox" data-import-key="${escapeAttr(key)}"${checked?' checked':''}${disabled?' disabled':''}>
        <span class="import-row-main">
          <b>${escapeHtml(item.title)}</b>
          <small>${escapeHtml(meta)}</small>
        </span>
        ${item.imported?'<span class="import-badge">imported</span>':''}
        ${disabled?'<span class="import-badge warning">unmapped</span>':''}
      </label>`;
    }).join('') : `<div class="description empty">${importState.loading?'Loading GitLab items…':'No items match the current filter.'}</div>`;

    detail.innerHTML = `
      <span class="kind">gitlab import</span>
      <h2>Import from GitLab</h2>
      <div class="import-controls">
        <label>Remote<select id="import-remote">
          ${(remoteOptions||[]).map(remote=>`<option value="${escapeAttr(remote.name)}"${remote.name===importState.remote?' selected':''}>${escapeHtml(remote.name)}${remote.active?' · active':''}</option>`).join('')}
        </select></label>
        <div class="kind-tabs">
          <button type="button" data-import-kind="issues" class="${importState.kind==='issues'?'active':''}">Issues</button>
          <button type="button" data-import-kind="epics" class="${importState.kind==='epics'?'active':''}">Epics</button>
        </div>
        <label>Filter<input id="import-search" value="${escapeAttr(importState.search)}" placeholder="title, project, IID…"></label>
      </div>
      <div class="import-toolbar">
        <button type="button" id="select-visible" class="secondary-action">${allVisibleSelected?'Clear visible':'Select visible'}</button>
        <span>${importState.selected.size} selected</span>
      </div>
      ${importState.error?`<div class="form-error">${escapeHtml(importState.error)}</div>`:''}
      <div class="import-list">${rows}</div>
      <div class="drawer-actions">
        ${importState.hasNextPage?'<button type="button" class="secondary-action" id="load-more-import">Load more</button>':''}
        <button type="button" class="primary-action" id="run-import"${importState.selected.size?'':' disabled'}>Import ${importState.selected.size || ''}</button>
      </div>`;

    const remoteSelect = detail.querySelector('#import-remote');
    if (remoteSelect) remoteSelect.onchange = async () => {
      importState.remote = remoteSelect.value;
      importState.selected.clear();
      await loadRemoteItems(true);
    };
    detail.querySelectorAll('[data-import-kind]').forEach(button => {
      button.onclick = async () => {
        if (button.dataset.importKind === importState.kind) return;
        importState.kind = button.dataset.importKind;
        importState.selected.clear();
        await loadRemoteItems(true);
      };
    });
    const searchInput = detail.querySelector('#import-search');
    if (searchInput) searchInput.oninput = () => {
      importState.search = searchInput.value;
      renderImportPanel();
      const next = detail.querySelector('#import-search');
      if (next) {
        next.focus();
        next.setSelectionRange(next.value.length, next.value.length);
      }
    };
    detail.querySelectorAll('[data-import-key]').forEach(input => {
      input.onchange = () => {
        if (input.checked) importState.selected.add(input.dataset.importKey);
        else importState.selected.delete(input.dataset.importKey);
        renderImportPanel();
      };
    });
    const selectVisible = detail.querySelector('#select-visible');
    if (selectVisible) selectVisible.onclick = () => {
      for (const item of eligible) {
        const key = importItemKey(item);
        if (allVisibleSelected) importState.selected.delete(key);
        else importState.selected.add(key);
      }
      renderImportPanel();
    };
    const loadMore = detail.querySelector('#load-more-import');
    if (loadMore) loadMore.onclick = () => loadRemoteItems(false);
    const run = detail.querySelector('#run-import');
    if (run) run.onclick = runSelectedImport;
  }

  async function loadRemoteItems(reset=true) {
    if (!importState.remote) {
      importState.error = 'No GitLab remote selected.';
      renderImportPanel();
      return;
    }
    if (reset) {
      importState.items = [];
      importState.cursor = '';
      importState.hasNextPage = false;
    }
    importState.loading = true;
    importState.error = '';
    renderImportPanel();
    try {
      const params = new URLSearchParams({limit:'50'});
      if (!reset && importState.cursor) params.set('after', importState.cursor);
      const response = await apiFetch(`/api/v1/remotes/${encodeURIComponent(importState.remote)}/${importState.kind}?${params}`);
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        throw new Error(problem.detail || `GitLab browse HTTP ${response.status}`);
      }
      const page = await response.json();
      const seen = new Set(importState.items.map(importItemKey));
      for (const item of page.items || []) {
        const key = importItemKey(item);
        if (!seen.has(key)) {
          importState.items.push(item);
          seen.add(key);
        }
      }
      importState.cursor = page.endCursor || '';
      importState.hasNextPage = !!page.hasNextPage;
    } catch (error) {
      importState.error = error.message;
    } finally {
      importState.loading = false;
      renderImportPanel();
    }
  }

  async function showImportGitLab() {
    selected = null;
    importState.error = '';
    importState.selected.clear();
    try {
      await loadRemotes();
      renderImportPanel();
      await loadRemoteItems(true);
    } catch (error) {
      drawer.classList.add('open');
      detail.innerHTML = `<span class="kind">gitlab import</span><h2>Import from GitLab</h2><div class="description error">${escapeHtml(error.message)}</div>`;
    }
  }

  async function runSelectedImport() {
    const selectedItems = importState.items.filter(item => importState.selected.has(importItemKey(item)));
    if (!selectedItems.length) return;
    const button = detail.querySelector('#run-import');
    if (button) {
      button.disabled = true;
      button.textContent = 'Starting import…';
    }
    try {
      const isIssues = importState.kind === 'issues';
      const body = isIssues ? {
        remote: importState.remote,
        update: true,
        items: selectedItems.map(item => ({project:item.projectId, iid:item.iid})),
      } : {
        remote: importState.remote,
        update: true,
        withChildren: false,
        items: selectedItems.map(item => ({iid:item.iid})),
      };
      const response = await apiFetch(`/api/v1/import/${importState.kind}`, {
        method:'POST',
        headers:{
          'Content-Type':'application/json',
          'If-Match':`"${graph.revision}"`,
        },
        body:JSON.stringify(body),
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        if (response.status === 409) throw new Error(`Portfolio changed before import. Current revision: ${problem.currentRevision ?? '?'}.`);
        throw new Error(problem.detail || `import HTTP ${response.status}`);
      }
      const op = await response.json();
      importState.selected.clear();
      await showOperation(op.id);
    } catch (error) {
      importState.error = error.message;
      renderImportPanel();
    }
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
    if(op.status==='queued'||op.status==='running') {
      setTimeout(()=>showOperation(id),700);
    } else if(op.status==='completed') {
      load().catch(error=>{lastEvent.textContent=error.message});
      if(currentView==='milestones') loadMilestones().catch(()=>{});
    }
  }

  function renderCurrentView() {
    if (currentView === 'milestones') {
      renderMilestones();
    } else if (currentView === 'issues' || currentView === 'epics') {
      renderWorkItemsTable();
    } else {
      render();
    }
  }

  function setViewVisibility(view) {
    const portfolioMode = view === 'portfolio';
    const workItemsMode = view === 'issues' || view === 'epics';
    const milestoneMode = view === 'milestones';

    canvas.hidden = !portfolioMode;
    workItemsView.hidden = !workItemsMode;
    milestonesView.hidden = !milestoneMode;

    viewPortfolio.classList.toggle('active', portfolioMode);
    viewIssues.classList.toggle('active', view === 'issues');
    viewEpics.classList.toggle('active', view === 'epics');
    viewMilestones.classList.toggle('active', milestoneMode);

    fitButton.hidden = !portfolioMode;
    search.placeholder = milestoneMode
      ? 'Filter milestones by title, state or date…'
      : workItemsMode
        ? (view === 'issues'
            ? 'Search issues by title, project, label, assignee…'
            : 'Search epics by title, milestone, label, assignee…')
        : 'Filter title, project, status or label…';
  }

  async function switchView(view) {
    currentView = view;
    setViewVisibility(view);

    selected = null;
    showDetail(null);

    if (view === 'milestones') {
      await loadMilestones();
    } else if (view === 'issues' || view === 'epics') {
      renderWorkItemsTable();
    } else {
      render();
      setTimeout(fit, 20);
    }
  }

  function tableItems() {
    return currentView === 'issues'
      ? (portfolioData.issues || [])
      : (portfolioData.epics || []);
  }

  function uniqueValues(items, getter) {
    return [...new Set(items.flatMap(item => {
      const value = getter(item);
      return Array.isArray(value) ? value : [value];
    }).map(value => String(value || '').trim()).filter(Boolean))]
      .sort((a,b) => a.localeCompare(b, undefined, {sensitivity:'base'}));
  }

  function projectName(projectID) {
    return (portfolioData.projects || []).find(project => project.id === projectID)?.name || projectID || '';
  }

  function milestoneName(ref) {
    if (!ref) return '';
    const normalized = String(ref).trim().toLowerCase();
    const found = (portfolioData.milestones || []).find(milestone =>
      [milestone.id, milestone.slug, milestone.title]
        .filter(Boolean)
        .some(candidate => String(candidate).trim().toLowerCase() === normalized)
    );
    return found?.title || ref;
  }

  function tableFilterOptions(items) {
    return {
      projects: (portfolioData.projects || []).slice().sort((a,b)=>a.name.localeCompare(b.name)),
      statuses: uniqueValues(items, item => item.status),
      states: uniqueValues(items, item => item.state),
      milestones: uniqueValues(items, item => item.milestone),
      labels: uniqueValues(items, item => item.labels || []),
      assignees: uniqueValues(items, item => item.assignees || []),
    };
  }

  function matchesTableFilters(item) {
    const q = search.value.trim().toLowerCase();
    if (q) {
      const haystack = [
        item.title,
        item.project,
        projectName(item.project),
        item.status,
        item.state,
        item.milestone,
        milestoneName(item.milestone),
        ...(item.labels || []),
        ...(item.assignees || []),
      ].filter(Boolean).join(' ').toLowerCase();
      if (!haystack.includes(q)) return false;
    }
    if (tableFilters.project && item.project !== tableFilters.project) return false;
    if (tableFilters.status && item.status !== tableFilters.status) return false;
    if (tableFilters.state && item.state !== tableFilters.state) return false;
    if (tableFilters.milestone && item.milestone !== tableFilters.milestone) return false;
    if (tableFilters.label && !(item.labels || []).includes(tableFilters.label)) return false;
    if (tableFilters.assignee && !(item.assignees || []).includes(tableFilters.assignee)) return false;
    return true;
  }

  function sortTableItems(items) {
    const key = tableFilters.sort;
    const direction = tableFilters.direction === 'asc' ? 1 : -1;
    const value = item => {
      switch (key) {
        case 'project': return projectName(item.project);
        case 'milestone': return milestoneName(item.milestone);
        case 'labels': return (item.labels || []).join(', ');
        case 'assignees': return (item.assignees || []).join(', ');
        case 'updatedAt': return item.updatedAt || '';
        default: return item[key] || '';
      }
    };
    return items.slice().sort((a,b) => {
      const av = String(value(a)).toLowerCase();
      const bv = String(value(b)).toLowerCase();
      const cmp = av.localeCompare(bv, undefined, {numeric:true, sensitivity:'base'});
      if (cmp !== 0) return cmp * direction;
      return String(a.title || '').localeCompare(String(b.title || '')) * direction;
    });
  }

  function filterSelect(id, label, values, selectedValue, formatter=(value)=>value) {
    const options = [`<option value="">All</option>`]
      .concat(values.map(value => {
        const actual = typeof value === 'object' ? value.id : value;
        const text = typeof value === 'object' ? `${value.name} (${value.id})` : formatter(value);
        return `<option value="${escapeAttr(actual)}"${actual===selectedValue?' selected':''}>${escapeHtml(text)}</option>`;
      }))
      .join('');
    return `<label>${escapeHtml(label)}<select data-table-filter="${id}">${options}</select></label>`;
  }

  function sortIndicator(key) {
    if (tableFilters.sort !== key) return '';
    return tableFilters.direction === 'asc' ? ' ↑' : ' ↓';
  }

  function renderWorkItemsTable() {
    const kind = currentView === 'issues' ? 'issue' : 'epic';
    const items = tableItems();
    const options = tableFilterOptions(items);
    const visible = sortTableItems(items.filter(matchesTableFilters));
    const activeFilters = Object.entries(tableFilters)
      .filter(([key,value]) => !['sort','direction'].includes(key) && value)
      .length;

    const filters = [
      currentView === 'issues'
        ? filterSelect('project', 'Project', options.projects, tableFilters.project)
        : '',
      currentView === 'issues'
        ? filterSelect('status', 'Status', options.statuses, tableFilters.status)
        : '',
      filterSelect('state', 'State', options.states, tableFilters.state),
      filterSelect('milestone', 'Milestone', options.milestones, tableFilters.milestone, milestoneName),
      filterSelect('label', 'Label', options.labels, tableFilters.label),
      filterSelect('assignee', 'Assignee', options.assignees, tableFilters.assignee),
    ].filter(Boolean).join('');

    const rows = visible.length ? visible.map(item => {
      const labels = (item.labels || []).slice(0,3).map(label => `<span>${escapeHtml(label)}</span>`).join('');
      const moreLabels = (item.labels || []).length > 3 ? `<em>+${item.labels.length-3}</em>` : '';
      const assignees = (item.assignees || []).join(', ') || '—';
      return `<tr data-work-item="${escapeAttr(item.id)}" tabindex="0">
        <td class="wi-title-cell">
          <span class="wi-kind">${kind==='epic'?'◈':'●'}</span>
          <div><b>${escapeHtml(item.title)}</b><small>${escapeHtml(item.id)}</small></div>
        </td>
        ${currentView==='issues'?`<td>${escapeHtml(projectName(item.project) || '—')}</td>`:''}
        ${currentView==='issues'?`<td><span class="wi-status">${escapeHtml(item.status || '—')}</span></td>`:''}
        <td><span class="wi-state ${escapeAttr((item.state||'').toLowerCase())}">${escapeHtml(item.state || '—')}</span></td>
        <td>${escapeHtml(milestoneName(item.milestone) || '—')}</td>
        <td><div class="wi-labels">${labels}${moreLabels}</div></td>
        <td title="${escapeAttr(assignees)}">${escapeHtml(assignees)}</td>
        <td>${item.updatedAt ? escapeHtml(item.updatedAt.slice(0,10)) : '—'}</td>
      </tr>`;
    }).join('') : `<tr><td colspan="${currentView==='issues'?8:6}" class="work-items-empty">No ${escapeHtml(currentView)} match the current filters.</td></tr>`;

    workItemsShell.innerHTML = `
      <div class="work-items-header">
        <div>
          <span class="kind">${escapeHtml(kind)} list</span>
          <h2>${currentView === 'issues' ? 'Issues' : 'Epics'}</h2>
          <p>${visible.length} of ${items.length} shown${activeFilters ? ` · ${activeFilters} active filter${activeFilters>1?'s':''}` : ''}</p>
        </div>
        <button class="secondary-action" id="clear-table-filters"${activeFilters?'':' disabled'}>Clear filters</button>
      </div>
      <div class="work-items-filters">${filters}</div>
      <div class="work-items-table-wrap">
        <table class="work-items-table">
          <thead><tr>
            <th data-sort="title">Title${sortIndicator('title')}</th>
            ${currentView==='issues'?`<th data-sort="project">Project${sortIndicator('project')}</th>`:''}
            ${currentView==='issues'?`<th data-sort="status">Status${sortIndicator('status')}</th>`:''}
            <th data-sort="state">State${sortIndicator('state')}</th>
            <th data-sort="milestone">Milestone${sortIndicator('milestone')}</th>
            <th data-sort="labels">Labels${sortIndicator('labels')}</th>
            <th data-sort="assignees">Assignees${sortIndicator('assignees')}</th>
            <th data-sort="updatedAt">Updated${sortIndicator('updatedAt')}</th>
          </tr></thead>
          <tbody>${rows}</tbody>
        </table>
      </div>`;

    workItemsShell.querySelectorAll('[data-table-filter]').forEach(select => {
      select.onchange = () => {
        tableFilters[select.dataset.tableFilter] = select.value;
        renderWorkItemsTable();
      };
    });

    const clear = workItemsShell.querySelector('#clear-table-filters');
    if (clear) clear.onclick = () => {
      for (const key of ['project','status','state','milestone','label','assignee']) tableFilters[key] = '';
      renderWorkItemsTable();
    };

    workItemsShell.querySelectorAll('th[data-sort]').forEach(header => {
      header.onclick = () => {
        const key = header.dataset.sort;
        if (tableFilters.sort === key) {
          tableFilters.direction = tableFilters.direction === 'asc' ? 'desc' : 'asc';
        } else {
          tableFilters.sort = key;
          tableFilters.direction = key === 'updatedAt' ? 'desc' : 'asc';
        }
        renderWorkItemsTable();
      };
    });

    workItemsShell.querySelectorAll('[data-work-item]').forEach(row => {
      const open = async () => {
        const item = items.find(candidate => candidate.id === row.dataset.workItem);
        if (!item) return;
        const node = graph.nodes.find(candidate => candidate.id === item.id) || {
          ...item,
          projectName: projectName(item.project),
        };
        selected = node;
        await loadDetail(node);
      };
      row.onclick = open;
      row.onkeydown = event => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          open();
        }
      };
    });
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
    portfolioData=p;
    revision.textContent=`revision ${graph.revision}`;
    counts.innerHTML=`<span><b>${p.counts.epics}</b> epics</span><span><b>${p.counts.issues}</b> issues</span><span><b>${p.counts.milestones}</b> milestones</span><span><b>${p.counts.projects}</b> projects</span>`;
    renderCurrentView();setConnection('connected');
  }

  search.addEventListener('input',renderCurrentView);
  document.querySelector('#close').onclick=()=>{selected=null;showDetail(null);renderCurrentView()};
  document.querySelector('#fit').onclick=fit;
  document.querySelector('#create-item').onclick=()=>showCreateItem(currentView==='epics'?'epic':'issue');
  document.querySelector('#import-gitlab').onclick=showImportGitLab;
  viewPortfolio.onclick=()=>switchView('portfolio').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  viewIssues.onclick=()=>switchView('issues').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  viewEpics.onclick=()=>switchView('epics').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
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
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
  const boardView = document.querySelector('#board-view');
  const boardShell = document.querySelector('#board-shell');
  const projectsView = document.querySelector('#projects-view');
  const projectsShell = document.querySelector('#projects-shell');
  const milestonesView = document.querySelector('#milestones-view');
  const milestoneGrid = document.querySelector('#milestone-grid');
  const viewPortfolio = document.querySelector('#view-portfolio');
  const viewBoard = document.querySelector('#view-board');
  const viewIssues = document.querySelector('#view-issues');
  const viewEpics = document.querySelector('#view-epics');
  const viewProjects = document.querySelector('#view-projects');
  const viewMilestones = document.querySelector('#view-milestones');
  const workItemsView = document.querySelector('#work-items-view');
  const workItemsShell = document.querySelector('#work-items-shell');
  const fitButton = document.querySelector('#fit');

  let graph = { revision: 0, nodes: [], edges: [] };
  let portfolioData = { remote:'', projects:[], epics:[], issues:[], milestones:[], counts:{} };
  let completionCatalog = {projects:[],epics:[],milestones:[],labels:[],users:[],workItems:[],projectPaths:[],statuses:[],issueTemplates:[],epicTemplates:[]};
  let milestones = [];
  let currentView = 'portfolio';
  let boardState = {
    milestone: '',
    statuses: [],
    statusError: '',
    loadingStatuses: false,
    milestoneOpen: false,
    milestoneSearch: '',
    draggingIssue: '',
    droppedAt: 0,
  };
  let tableFilters = {
    project: '',
    status: '',
    state: '',
    milestone: '',
    labels: [],
    assignee: '',
    sort: 'updatedAt',
    direction: 'desc',
  };
  let tableComboboxOpen = '';
  let tableComboboxSearch = { project: '', milestone: '', labels: '', assignee: '' };
  let tableComboboxActive = { project: 0, milestone: 0, labels: 0, assignee: 0 };
  let selected = null;
  let detailRevision = 0;
  let remoteOptions = [];
  let syncPlanState = null;
  let syncOverrides = {};
  let syncExpanded = {};
  let syncApplyError = '';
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
    includeImported: false,
    importIssues: true,
    refreshIssues: true,
    includeClosedIssues: false,
  };
  let apiToken = sessionStorage.getItem('portfolioToken') || '';
  let serverInstanceID = '';

  function observeServerInstance(response) {
    const id = response?.headers?.get?.('X-Portfolio-Server-ID') || '';
    if (!id) return '';
    if (serverInstanceID && id !== serverInstanceID) {
      lastEvent.textContent = `server changed ${serverInstanceID} → ${id}`;
    }
    serverInstanceID = id;
    return id;
  }

  async function diagnoseAPI404(path, response) {
    const responseServer = observeServerInstance(response);
    const headers = new Headers();
    if (apiToken) headers.set('Authorization', `Bearer ${apiToken}`);

    try {
      const health = await fetch('/api/v1/health', {
        headers,
        cache: 'no-store',
      });
      const healthServer = observeServerInstance(health);

      if (health.ok) {
        const payload = await health.json().catch(() => ({}));
        const id = healthServer || payload.serverId || 'unknown';
        if (!responseServer) {
          return `404 ${path}: response did not come from the Portfolio API, while health is OK on ${id}. Check proxy/base URL or whether another server is answering this origin.`;
        }
        if (healthServer && responseServer !== healthServer) {
          return `404 ${path}: backend instance changed (${responseServer} → ${healthServer}). Rebuild/restart consistency or a proxy is switching processes.`;
        }
        return `404 ${path} from Portfolio server ${id}. The route reached the Portfolio process but did not match; check the exact path/trailing slash in Network.`;
      }

      return `404 ${path}; health probe also returned HTTP ${health.status}${healthServer ? ` from ${healthServer}` : ' without a Portfolio server ID'}. The browser is probably no longer reaching the expected backend.`;
    } catch (error) {
      return `404 ${path}; health probe failed: ${error.message}. The Portfolio backend or proxy may have disappeared.`;
    }
  }

  async function apiHTTPError(path, response, label='API') {
    if (response.status === 404) return diagnoseAPI404(path, response);
    return `${label} HTTP ${response.status}`;
  }

  async function apiFetch(path, options = {}, retry = true) {
    const headers = new Headers(options.headers || {});
    if (apiToken) headers.set('Authorization', `Bearer ${apiToken}`);
    const response = await fetch(path, { ...options, headers });
    observeServerInstance(response);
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
    const visible = graph.nodes.filter(n => !q || [n.title,n.projectName,n.project,n.status,...(n.labels||[]),...assigneeSearchValues(n.assignees)].filter(Boolean).join(' ').toLowerCase().includes(q));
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


  function normalizedAssignee(value) {
    if (typeof value === 'string') return { username: value, name: '' };
    return {
      username: String(value?.username || '').trim(),
      name: String(value?.name || '').trim(),
    };
  }

  function assigneeUsername(value) {
    return normalizedAssignee(value).username;
  }

  function assigneeDisplay(value) {
    const assignee = normalizedAssignee(value);
    return assignee.name || (assignee.username ? `@${assignee.username}` : '');
  }

  function assigneeTitle(value) {
    const assignee = normalizedAssignee(value);
    if (assignee.name && assignee.username) return `${assignee.name} (@${assignee.username})`;
    return assigneeDisplay(value);
  }

  function assigneeSearchValues(values) {
    return (values || []).flatMap(value => {
      const assignee = normalizedAssignee(value);
      return [assignee.username, assignee.name].filter(Boolean);
    });
  }

  function assigneeUsernames(values) {
    return (values || []).map(assigneeUsername).filter(Boolean);
  }

  function assigneeDisplayList(values) {
    return (values || []).map(assigneeDisplay).filter(Boolean);
  }

  function findAssignee(username) {
    const wanted = String(username || '').trim().toLowerCase();
    if (!wanted) return null;
    for (const item of [...(portfolioData.issues || []), ...(portfolioData.epics || [])]) {
      for (const value of item.assignees || []) {
        const assignee = normalizedAssignee(value);
        if (assignee.username.toLowerCase() === wanted) return assignee;
      }
    }
    return null;
  }

  function showDetail(n) {
    if (!n) { drawer.classList.remove('open'); detail.innerHTML=''; return; }

    const chips=(n.labels||[]).map(x=>`<span>${escapeHtml(x)}</span>`).join('');
    const assignees=(n.assignees||[]).map(x=>`<span title="${escapeAttr(assigneeTitle(x))}">${escapeHtml(assigneeDisplay(x))}</span>`).join('');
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

  function completionFieldHTML({name,label,key,selected='',multi=false,allowCustom=false,placeholder='Search…',emptyLabel='',exclude=''}) {
    const values = multi ? (Array.isArray(selected) ? selected : splitList(selected)) : [String(selected || '')].filter(Boolean);
    return `<div class="completion-field fallback-completion" data-name="${escapeAttr(name)}" data-key="${escapeAttr(key)}" data-values="${escapeAttr(JSON.stringify(values))}" data-multi="${multi?'1':'0'}" data-custom="${allowCustom?'1':'0'}" data-empty="${escapeAttr(emptyLabel)}" data-exclude="${escapeAttr(exclude)}">
      <span class="completion-label">${escapeHtml(label)}</span>
      <div class="completion-control">
        <div class="completion-chips"></div>
        <input type="hidden" name="${escapeAttr(name)}" class="completion-value" value="${escapeAttr(multi ? values.join(', ') : (values[0] || ''))}">
        <input class="completion-query" autocomplete="off" aria-label="${escapeAttr(label)}" placeholder="${escapeAttr(placeholder)}">
        <div class="completion-menu" role="listbox" hidden></div>
      </div>
    </div>`;
  }

  function initCompletionFields(root) {
    root.querySelectorAll('.fallback-completion').forEach(field => {
      const key = field.dataset.key || '';
      const multi = field.dataset.multi === '1';
      const allowCustom = field.dataset.custom === '1';
      const emptyLabel = field.dataset.empty || '';
      const exclude = field.dataset.exclude || '';
      let values = [];
      try { values = JSON.parse(field.dataset.values || '[]'); } catch (_) { values = []; }
      values = (Array.isArray(values) ? values : []).map(v=>String(v).trim()).filter(Boolean);
      const hidden = field.querySelector('.completion-value');
      const input = field.querySelector('.completion-query');
      const chips = field.querySelector('.completion-chips');
      const menu = field.querySelector('.completion-menu');
      let active = 0;

      const options = () => (completionCatalog[key] || []).filter(option => !exclude || option.value !== exclude);
      const optionFor = value => options().find(option => option.value === value) || {label:value,value,description:'',searchText:value};
      const sync = () => { hidden.value = multi ? values.join(', ') : (values[0] || ''); };
      const renderChips = () => {
        chips.innerHTML = values.map(value => {
          const option = optionFor(value);
          return `<span class="completion-chip" data-value="${escapeAttr(value)}"><span>${escapeHtml(option.label || value)}</span>${option.description?`<small>${escapeHtml(option.description)}</small>`:''}<button type="button" aria-label="Remove ${escapeAttr(option.label || value)}">×</button></span>`;
        }).join('');
        chips.querySelectorAll('.completion-chip button').forEach(button => {
          button.onclick = () => {
            const value = button.closest('.completion-chip').dataset.value;
            values = multi ? values.filter(v=>v!==value) : [];
            sync(); renderChips(); renderMenu();
          };
        });
      };
      const filtered = () => {
        const q = input.value.trim().toLowerCase();
        const selected = new Set(values.map(v=>v.toLowerCase()));
        return options().filter(option => {
          if (multi && selected.has(String(option.value).toLowerCase())) return false;
          if (!q) return true;
          return [option.label,option.value,option.description,option.searchText].filter(Boolean).join(' ').toLowerCase().includes(q);
        }).slice(0,30);
      };
      const choose = option => {
        const value = String(option?.value ?? '').trim();
        if (!value && !(!multi && emptyLabel)) return;
        if (multi) { if (value && !values.includes(value)) values.push(value); }
        else values = value ? [value] : [];
        input.value=''; active=0; sync(); renderChips(); renderMenu();
        if (!multi) { menu.hidden=true; }
      };
      const renderMenu = () => {
        const matches = filtered();
        const q = input.value.trim();
        const exact = options().some(option => [option.value,option.label].some(v=>String(v).toLowerCase()===q.toLowerCase()));
        let html = '';
        if (!multi && emptyLabel) html += `<button type="button" class="completion-option empty" data-empty-option="1"><span>${escapeHtml(emptyLabel)}</span></button>`;
        html += matches.map((option,index)=>`<button type="button" class="completion-option${index===active?' active':''}" data-option="${index}"><span>${escapeHtml(option.label)}</span>${option.description?`<small>${escapeHtml(option.description)}</small>`:''}</button>`).join('');
        if (allowCustom && q && !exact) html += `<button type="button" class="completion-option custom" data-custom-option="1"><span>Add “${escapeHtml(q)}”</span><small>custom value</small></button>`;
        if (!html) html = '<div class="completion-empty">No match</div>';
        menu.innerHTML=html; menu.hidden=false;
        menu.querySelectorAll('button').forEach(button=>button.onmousedown=e=>e.preventDefault());
        const empty = menu.querySelector('[data-empty-option]'); if(empty) empty.onclick=()=>choose({value:'',label:emptyLabel});
        menu.querySelectorAll('[data-option]').forEach(button=>button.onclick=()=>choose(matches[Number(button.dataset.option)]));
        const custom = menu.querySelector('[data-custom-option]'); if(custom) custom.onclick=()=>choose({value:q,label:q});
      };
      input.addEventListener('focus', renderMenu);
      input.addEventListener('input', ()=>{active=0;renderMenu();});
      input.addEventListener('keydown', event=>{
        const matches=filtered();
        if(event.key==='Escape'){menu.hidden=true;return;}
        if(event.key==='ArrowDown'){event.preventDefault();active=Math.min(active+1,Math.max(0,matches.length-1));renderMenu();return;}
        if(event.key==='ArrowUp'){event.preventDefault();active=Math.max(0,active-1);renderMenu();return;}
        if(event.key==='Enter'){
          event.preventDefault();
          if(matches[active]) choose(matches[active]);
          else if(allowCustom && input.value.trim()) choose({value:input.value.trim(),label:input.value.trim()});
        }
        if(event.key==='Backspace' && multi && !input.value && values.length){values=values.slice(0,-1);sync();renderChips();}
      });
      input.addEventListener('blur', ()=>{setTimeout(()=>{menu.hidden=true;},100);});
      sync(); renderChips();
    });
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
          ${isIssue?completionFieldHTML({name:'status',label:'Status',key:'statuses',selected:item.status||'',allowCustom:true,placeholder:'Search or enter status…'}):''}
        </div>
        ${isIssue?completionFieldHTML({name:'project',label:'Project',key:'projects',selected:item.project||'',placeholder:'Search project…'}):''}
        <div class="form-row">
          ${completionFieldHTML({name:'parent',label:'Parent epic',key:'epics',selected:item.parent||'',emptyLabel:'No parent',exclude:item.id,placeholder:'Search epic…'})}
          ${completionFieldHTML({name:'milestone',label:'Milestone',key:'milestones',selected:item.milestone||'',emptyLabel:'No milestone',placeholder:'Search milestone…'})}
        </div>
        ${completionFieldHTML({name:'labels',label:'Labels',key:'labels',selected:item.labels||[],multi:true,allowCustom:true,placeholder:'Search or add label…'})}
        ${completionFieldHTML({name:'assignees',label:'Assignees',key:'users',selected:assigneeUsernames(item.assignees),multi:true,allowCustom:true,placeholder:'Name or username…'})}
        ${completionFieldHTML({name:'dependsOn',label:'Depends on',key:'workItems',selected:item.dependsOn||[],multi:true,exclude:item.id,placeholder:'Title, ID or slug…'})}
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
    initCompletionFields(form);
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

  async function showCreateItem(defaultKind='issue', defaults={}) {
    const returnToBoard = currentView === 'board';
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
          ${completionFieldHTML({name:'project',label:'Project',key:'projects',selected:defaults.project||'',placeholder:'Search project…'})}
          ${completionFieldHTML({name:'status',label:'Status',key:'statuses',selected:defaults.status||'To do',allowCustom:true,placeholder:'Search or enter status…'})}
        </div>`:''}
        <div class="form-row">
          ${completionFieldHTML({name:'parent',label:'Parent epic',key:'epics',selected:defaults.parent||'',emptyLabel:'No parent',placeholder:'Search epic…'})}
          ${completionFieldHTML({name:'milestone',label:'Milestone',key:'milestones',selected:defaults.milestone||'',emptyLabel:'No milestone',placeholder:'Search milestone…'})}
        </div>
        ${completionFieldHTML({name:'template',label:'Template',key:isIssue?'issueTemplates':'epicTemplates',selected:defaults.template||'',emptyLabel:isIssue?'Project default':'Global default',placeholder:'Search template…'})}
        ${completionFieldHTML({name:'labels',label:'Labels',key:'labels',selected:[],multi:true,allowCustom:true,placeholder:'Search or add label…'})}
        ${completionFieldHTML({name:'assignees',label:'Assignees',key:'users',selected:[],multi:true,allowCustom:true,placeholder:'Name or username…'})}
        ${completionFieldHTML({name:'dependsOn',label:'Depends on',key:'workItems',selected:[],multi:true,placeholder:'Title, ID or slug…'})}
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
      button.onclick = () => showCreateItem(button.dataset.createKind, defaults);
    });
    detail.querySelector('#cancel-create').onclick = () => {
      showDetail(null);
      renderCurrentView();
    };

    const form = detail.querySelector('#create-form');
    initCompletionFields(form);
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
        template: form.elements.template.value,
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
        currentView = returnToBoard ? 'board' : 'portfolio';
        setViewVisibility(currentView);
        if (returnToBoard) renderBoard();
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
    switch (importState.kind) {
      case 'issues':
        return `${item.projectId || item.projectPath || 'unmapped'}:${item.iid}`;
      case 'epics':
        return `epic:${item.iid}`;
      case 'projects':
        return `project:${item.pathWithNamespace || item.path || item.id}`;
      case 'milestones':
        return `milestone:${item.iid}`;
      default:
        return `${importState.kind}:${item.id || item.iid || item.title}`;
    }
  }

  function visibleImportItems() {
    const q = importState.search.trim().toLowerCase();
    if (!q) return importState.items;
    return importState.items.filter(item => [
      item.title, item.name, item.state, item.projectName, item.projectPath,
      item.path, item.pathWithNamespace, item.iid, item.localId,
      item.startDate, item.dueDate
    ].filter(Boolean).join(' ').toLowerCase().includes(q));
  }

  function importItemEligible(item) {
    if (importState.kind === 'issues' && !item.mapped) return false;
    if (item.imported && !importState.includeImported) return false;
    return true;
  }

  function renderImportPanel() {
    drawer.classList.add('open');
    const visible = visibleImportItems();
    const eligible = visible.filter(importItemEligible);
    const allVisibleSelected = eligible.length > 0 && eligible.every(item => importState.selected.has(importItemKey(item)));
    const rows = visible.length ? visible.map(item => {
      const key = importItemKey(item);
      const disabled = !importItemEligible(item);
      const checked = !disabled && importState.selected.has(key);
      const title = item.title || item.name || item.pathWithNamespace || item.path || String(item.id || '');
      let meta = '';
      if (importState.kind === 'issues') {
        meta = [item.projectName || item.projectPath || 'Unmapped project', `#${item.iid}`, item.state].filter(Boolean).join(' · ');
      } else if (importState.kind === 'epics') {
        meta = [`&${item.iid}`, item.state].filter(Boolean).join(' · ');
      } else if (importState.kind === 'projects') {
        meta = [item.pathWithNamespace || item.path, item.localId ? `local: ${item.localId}` : ''].filter(Boolean).join(' · ');
      } else if (importState.kind === 'milestones') {
        meta = [`%${item.iid}`, item.state, item.dueDate ? `due ${item.dueDate}` : '', item.localId ? `local: ${item.localId}` : ''].filter(Boolean).join(' · ');
      }
      return `<label class="import-row ${disabled?'disabled':''}">
        <input type="checkbox" data-import-key="${escapeAttr(key)}"${checked?' checked':''}${disabled?' disabled':''}>
        <span class="import-row-main">
          <b>${escapeHtml(title)}</b>
          <small>${escapeHtml(meta)}</small>
        </span>
        ${item.imported?`<span class="import-badge">${importState.includeImported?'refresh':'imported'}</span>`:''}
        ${importState.kind==='issues' && !item.mapped?'<span class="import-badge warning">unmapped</span>':''}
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
          <button type="button" data-import-kind="projects" class="${importState.kind==='projects'?'active':''}">Projects</button>
          <button type="button" data-import-kind="milestones" class="${importState.kind==='milestones'?'active':''}">Milestones</button>
        </div>
        <div class="import-kind-hint">${
          importState.kind==='projects'
            ? 'Projects create or refresh local mappings and, by default, import their open issues.'
            : importState.kind==='milestones'
              ? 'Milestones import the group milestone and, by default, its open issues with collection baselines.'
              : importState.kind==='issues'
                ? 'Issues require a mapped local project before they can be imported.'
                : 'Epics are imported from the configured GitLab group.'
        }</div>
        <label>Filter<input id="import-search" value="${escapeAttr(importState.search)}" placeholder="title, path, project, IID…"></label>
        <label class="import-refresh-toggle">
          <input id="include-imported" type="checkbox"${importState.includeImported?' checked':''}>
          <span>
            <b>Refresh imported</b>
            <small>Allow selecting items already linked to local Markdown.</small>
          </span>
        </label>
        ${(importState.kind==='projects' || importState.kind==='milestones') ? `
          <div class="import-recursive-options">
            <label><input id="import-child-issues" type="checkbox"${importState.importIssues?' checked':''}><span><b>Import issues</b><small>Import issues contained by the selected ${importState.kind==='projects'?'projects':'milestones'}.</small></span></label>
            <label><input id="refresh-child-issues" type="checkbox"${importState.refreshIssues?' checked':''}${importState.importIssues?'':' disabled'}><span><b>Refresh existing issues</b><small>Refresh already imported issues while importing collection members.</small></span></label>
            <label><input id="include-closed-issues" type="checkbox"${importState.includeClosedIssues?' checked':''}${importState.importIssues?'':' disabled'}><span><b>Include closed issues</b><small>Closed issues are excluded by default from collection tracking.</small></span></label>
          </div>` : ''}
      </div>
      <div class="import-toolbar">
        <button type="button" id="select-visible" class="secondary-action">${allVisibleSelected?'Clear visible':'Select visible'}</button>
        <span>${importState.selected.size} selected</span>
      </div>
      ${importState.error?`<div class="form-error">${escapeHtml(importState.error)}</div>`:''}
      <div class="import-list">${rows}</div>
      <div class="drawer-actions">
        ${importState.hasNextPage?'<button type="button" class="secondary-action" id="load-more-import">Load more</button>':''}
        <button type="button" class="primary-action" id="run-import"${importState.selected.size?'':' disabled'}>${importState.includeImported?'Import / refresh':'Import'} ${importState.selected.size || ''}</button>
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
    const includeImported = detail.querySelector('#include-imported');
    if (includeImported) includeImported.onchange = () => {
      importState.includeImported = includeImported.checked;
      if (!importState.includeImported) {
        for (const item of importState.items) {
          if (item.imported) importState.selected.delete(importItemKey(item));
        }
      }
      renderImportPanel();
    };

    const importChildIssues = detail.querySelector('#import-child-issues');
    if (importChildIssues) importChildIssues.onchange = () => {
      importState.importIssues = importChildIssues.checked;
      renderImportPanel();
    };
    const refreshChildIssues = detail.querySelector('#refresh-child-issues');
    if (refreshChildIssues) refreshChildIssues.onchange = () => {
      importState.refreshIssues = refreshChildIssues.checked;
    };
    const includeClosedIssues = detail.querySelector('#include-closed-issues');
    if (includeClosedIssues) includeClosedIssues.onchange = () => {
      importState.includeClosedIssues = includeClosedIssues.checked;
    };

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
    importState.includeImported = false;
    importState.importIssues = true;
    importState.refreshIssues = true;
    importState.includeClosedIssues = false;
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
    const selectedItems = importState.items.filter(item =>
      importState.selected.has(importItemKey(item)) && importItemEligible(item)
    );
    if (!selectedItems.length) return;
    const button = detail.querySelector('#run-import');
    if (button) {
      button.disabled = true;
      button.textContent = 'Starting import…';
    }
    try {
      let body;
      if (importState.kind === 'issues') {
        body = {
          remote: importState.remote,
          update: importState.includeImported,
          items: selectedItems.map(item => ({project:item.projectId, iid:item.iid})),
        };
      } else if (importState.kind === 'epics') {
        body = {
          remote: importState.remote,
          update: importState.includeImported,
          withChildren: false,
          items: selectedItems.map(item => ({iid:item.iid})),
        };
      } else if (importState.kind === 'projects') {
        body = {
          remote: importState.remote,
          update: importState.includeImported,
          importIssues: importState.importIssues,
          refreshIssues: importState.refreshIssues,
          includeClosedIssues: importState.includeClosedIssues,
          items: selectedItems.map(item => ({path:item.pathWithNamespace || item.path})),
        };
      } else if (importState.kind === 'milestones') {
        body = {
          remote: importState.remote,
          update: importState.includeImported,
          importIssues: importState.importIssues,
          refreshIssues: importState.refreshIssues,
          includeClosedIssues: importState.includeClosedIssues,
          items: selectedItems.map(item => ({iid:String(item.iid)})),
        };
      } else {
        throw new Error(`unsupported import kind ${importState.kind}`);
      }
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
    return ({
      create:'+',update:'↑',pull:'↓',conflict:'!',blocked:'×',close:'−',noop:'=',
      import:'+',missing_remote:'?',remote_membership:'↓'
    })[action] || '·';
  }

  function syncAllChanges(plan = syncPlanState) {
    if (!plan) return [];
    return [...(plan.milestones || []), ...(plan.plan?.changes || [])]
      .filter(change => change.action !== 'noop');
  }

  function syncCollectionChanges(plan = syncPlanState) {
    return plan?.collections || [];
  }

  function syncConflicts(plan = syncPlanState) {
    return syncAllChanges(plan).filter(change => change.action === 'conflict');
  }

  function unresolvedSyncConflicts(plan = syncPlanState) {
    return syncConflicts(plan).filter(change => !syncOverrides[change.id]);
  }

  function syncFieldLabel(field='') {
    return ({
      title:'Title',
      description:'Description',
      state:'State',
      status:'Status',
      parent:'Parent',
      milestone:'Milestone',
      labels:'Labels',
      assignees:'Assignees',
      start_date:'Start date',
      due_date:'Due date',
      'sync baseline':'Sync baseline',
    })[field] || field.replaceAll('_',' ').replace(/\b\w/g, c => c.toUpperCase());
  }

  function syncDiffValue(field, value) {
    const text = String(value ?? '');
    if (!text.trim()) return '<span class="sync-empty-value">∅</span>';
    if (field === 'description') {
      return `<div class="sync-diff-markdown markdown-body">${renderMarkdown(text)}</div>`;
    }
    if (field === 'labels' || field === 'assignees') {
      const values = text.split(',').map(v => v.trim()).filter(Boolean);
      if (values.length) {
        return `<div class="sync-value-chips">${values.map(v => `<span>${escapeHtml(v)}</span>`).join('')}</div>`;
      }
    }
    return `<div class="sync-value-text">${escapeHtml(text)}</div>`;
  }

  function syncStateDiffs(change) {
    if (change.diffs?.length) return change.diffs;
    // A missing baseline can be a conflict even when all managed fields happen
    // to be identical. Keep that conflict visible and resolvable.
    return (change.fields || []).map(field => ({
      field,
      local: field === 'sync baseline' ? 'Local state has no accepted baseline' : '',
      remote: field === 'sync baseline' ? 'GitLab state has no accepted baseline' : '',
    }));
  }

  function renderSyncConflict(change) {
    const decision = syncOverrides[change.id] || '';
    const expanded = syncExpanded[change.id] !== false;
    const diffs = syncStateDiffs(change);
    const rows = diffs.map(diff => `
      <div class="sync-diff-field">
        <div class="sync-diff-field-name">${escapeHtml(syncFieldLabel(diff.field))}</div>
        <div class="sync-diff-grid">
          <div class="sync-diff-side local">
            <span class="sync-diff-side-label">LOCAL</span>
            ${syncDiffValue(diff.field, diff.local)}
          </div>
          <div class="sync-diff-side remote">
            <span class="sync-diff-side-label">GITLAB</span>
            ${syncDiffValue(diff.field, diff.remote)}
          </div>
        </div>
      </div>`).join('');

    return `
      <section class="sync-conflict-card ${decision ? 'resolved '+decision : 'unresolved'}" data-conflict="${escapeAttr(change.id)}">
        <button type="button" class="sync-conflict-head" data-sync-toggle="${escapeAttr(change.id)}">
          <span class="sync-symbol">!</span>
          <span class="sync-conflict-title">
            <b>${escapeHtml(change.title)}</b>
            <small>${escapeHtml(change.kind)} · ${escapeHtml(change.id)} · ${(change.diffs || []).length || (change.fields || []).length} field(s)</small>
          </span>
          <span class="sync-resolution-badge ${escapeAttr(decision || 'unresolved')}">
            ${decision === 'local' ? 'Keep local' : decision === 'remote' ? 'Take GitLab' : 'Decision required'}
          </span>
          <span class="sync-expand">${expanded ? '⌃' : '⌄'}</span>
        </button>
        <div class="sync-conflict-body" ${expanded ? '' : 'hidden'}>
          <div class="sync-resolution-actions">
            <button type="button" class="sync-resolution local ${decision==='local'?'selected':''}" data-sync-resolve="${escapeAttr(change.id)}" data-resolution="local">
              <span>←</span>
              <b>Keep local</b>
              <small>Push local Markdown to GitLab</small>
            </button>
            <button type="button" class="sync-resolution remote ${decision==='remote'?'selected':''}" data-sync-resolve="${escapeAttr(change.id)}" data-resolution="remote">
              <span>→</span>
              <b>Take GitLab</b>
              <small>Replace local Markdown with GitLab</small>
            </button>
          </div>
          <div class="sync-diff-list">${rows}</div>
        </div>
      </section>`;
  }

  function renderRegularSyncChange(change) {
    const diffs = change.diffs || [];
    const details = diffs.length ? `
      <details class="sync-nonconflict-details">
        <summary>View ${diffs.length} field difference${diffs.length === 1 ? '' : 's'}</summary>
        <div class="sync-diff-list">
          ${diffs.map(diff => `
            <div class="sync-diff-field">
              <div class="sync-diff-field-name">${escapeHtml(syncFieldLabel(diff.field))}</div>
              <div class="sync-diff-grid">
                <div class="sync-diff-side local"><span class="sync-diff-side-label">LOCAL</span>${syncDiffValue(diff.field, diff.local)}</div>
                <div class="sync-diff-side remote"><span class="sync-diff-side-label">GITLAB</span>${syncDiffValue(diff.field, diff.remote)}</div>
              </div>
            </div>`).join('')}
        </div>
      </details>` : '';

    return `
      <div class="sync-change ${escapeAttr(change.action)}">
        <span class="sync-symbol">${escapeHtml(actionSymbol(change.action))}</span>
        <div class="sync-change-main">
          <b>${escapeHtml(change.title)}</b>
          <small>${escapeHtml(change.kind)} · ${escapeHtml(change.action)}${change.fields?.length ? ' · '+escapeHtml(change.fields.join(', ')) : ''}</small>
          ${change.blockedReason ? `<div class="sync-blocked-reason">${escapeHtml(change.blockedReason)}</div>` : ''}
          ${details}
        </div>
      </div>`;
  }

  function renderCollectionChange(change) {
    const member = change.member || {};
    const actionLabel = change.action === 'import'
      ? 'IMPORT'
      : change.action === 'missing_remote'
        ? 'MISSING REMOTE'
        : 'REMOTE MEMBERSHIP';
    const tone = change.action === 'import' ? 'import' : change.action;
    return `
      <div class="sync-collection-change ${escapeAttr(tone)}">
        <span class="sync-symbol">${escapeHtml(actionSymbol(change.action))}</span>
        <div class="sync-change-main">
          <b>${escapeHtml(member.title || `${member.projectPath || ''}#${member.iid || ''}`)}</b>
          <small>${escapeHtml(actionLabel)} · ${escapeHtml(change.collectionKind || '')} ${escapeHtml(change.collectionTitle || change.collectionId || '')}</small>
          <div class="sync-collection-meta">${escapeHtml([
            member.projectPath,
            member.iid ? `#${member.iid}` : '',
            member.state,
            member.localId ? `local ${member.localId}` : '',
          ].filter(Boolean).join(' · '))}</div>
          ${change.reason ? `<div class="sync-collection-reason">${escapeHtml(change.reason)}</div>` : ''}
        </div>
      </div>`;
  }

  function wireSyncPlanActions() {
    detail.querySelectorAll('[data-sync-toggle]').forEach(button => {
      button.onclick = () => {
        const id = button.dataset.syncToggle;
        syncExpanded[id] = syncExpanded[id] === false;
        renderSyncPlan();
      };
    });

    detail.querySelectorAll('[data-sync-resolve]').forEach(button => {
      button.onclick = () => {
        const id = button.dataset.syncResolve;
        syncOverrides[id] = button.dataset.resolution;
        syncApplyError = '';
        renderSyncPlan();
      };
    });

    const localAll = detail.querySelector('#sync-all-local');
    if (localAll) localAll.onclick = () => {
      for (const change of syncConflicts()) syncOverrides[change.id] = 'local';
      syncApplyError = '';
      renderSyncPlan();
    };

    const remoteAll = detail.querySelector('#sync-all-remote');
    if (remoteAll) remoteAll.onclick = () => {
      for (const change of syncConflicts()) syncOverrides[change.id] = 'remote';
      syncApplyError = '';
      renderSyncPlan();
    };

    const clear = detail.querySelector('#sync-clear-resolutions');
    if (clear) clear.onclick = () => {
      syncOverrides = {};
      syncApplyError = '';
      renderSyncPlan();
    };

    const recalc = detail.querySelector('#sync-recalculate');
    if (recalc) recalc.onclick = () => showSyncPlan();

    const apply = detail.querySelector('#apply-sync');
    if (apply) apply.onclick = () => applySync();
  }

  function renderSyncPlan() {
    const plan = syncPlanState;
    if (!plan) return;

    const changes = syncAllChanges(plan);
    const collections = syncCollectionChanges(plan);
    const totalChanges = changes.length + collections.length;
    const conflicts = syncConflicts(plan);
    const unresolved = unresolvedSyncConflicts(plan);
    const regular = changes.filter(change => change.action !== 'conflict');
    const resolved = conflicts.length - unresolved.length;

    const conflictSection = conflicts.length ? `
      <div class="sync-conflict-toolbar">
        <div>
          <b>${conflicts.length} conflict${conflicts.length === 1 ? '' : 's'}</b>
          <small>${resolved} resolved · ${unresolved.length} remaining</small>
        </div>
        <div class="sync-bulk-actions">
          <button type="button" id="sync-all-local">Keep all local</button>
          <button type="button" id="sync-all-remote">Take all GitLab</button>
          <button type="button" id="sync-clear-resolutions"${resolved ? '' : ' disabled'}>Clear</button>
        </div>
      </div>
      <div class="sync-conflicts">${conflicts.map(renderSyncConflict).join('')}</div>` : '';

    const collectionSection = collections.length ? `
      <div class="sync-section-title">Tracked collections <span>${collections.length}</span></div>
      <div class="sync-collection-list">${collections.map(renderCollectionChange).join('')}</div>` : '';

    const regularSection = regular.length ? `
      <div class="sync-section-title">Other changes <span>${regular.length}</span></div>
      <div class="sync-list">${regular.map(renderRegularSyncChange).join('')}</div>` : '';

    const applyDisabled = unresolved.length > 0;
    const applyLabel = unresolved.length
      ? `Resolve ${unresolved.length} conflict${unresolved.length === 1 ? '' : 's'} to apply`
      : `Apply ${totalChanges} change${totalChanges === 1 ? '' : 's'}`;

    detail.innerHTML = `
      <span class="kind">sync</span>
      <h2>GitLab reconciliation</h2>
      <div class="sync-plan-meta">
        <span>${escapeHtml(plan.remote || 'GitLab')}</span>
        <span>revision ${plan.revision}</span>
        <button type="button" id="sync-recalculate">Recalculate</button>
      </div>
      <div class="sync-summary-grid">
        <div><b>${totalChanges}</b><span>changes</span></div>
        <div class="${conflicts.length ? 'attention' : ''}"><b>${conflicts.length}</b><span>conflicts</span></div>
        <div class="${unresolved.length ? 'attention' : 'ok'}"><b>${unresolved.length}</b><span>unresolved</span></div>
      </div>
      ${conflictSection}
      ${collectionSection}
      ${regularSection}
      ${!totalChanges ? '<div class="description empty">Local Markdown and GitLab are already synchronized.</div>' : ''}
      ${syncApplyError ? `<div class="sync-apply-error">${escapeHtml(syncApplyError)}</div>` : ''}
      ${totalChanges ? `
        <div class="sync-apply-bar">
          <div>
            ${unresolved.length
              ? `<b>Decisions required</b><small>Every conflict must be resolved before apply.</small>`
              : `<b>Ready to synchronize</b><small>${resolved ? `${resolved} conflict decision${resolved===1?'':'s'} will be applied.` : 'No conflicts require a decision.'}</small>`}
          </div>
          <button type="button" class="primary-action" id="apply-sync"${applyDisabled ? ' disabled' : ''}>${escapeHtml(applyLabel)}</button>
        </div>` : ''}
    `;

    wireSyncPlanActions();
  }

  async function showSyncPlan() {
    drawer.classList.add('open');
    syncPlanState = null;
    syncOverrides = {};
    syncExpanded = {};
    syncApplyError = '';
    detail.innerHTML='<span class="kind">sync</span><h2>GitLab reconciliation</h2><div class="description loading">Calculating three-way diff…</div>';
    try {
      const response = await apiFetch('/api/v1/sync/plan', {
        method: 'POST',
        headers: {'Content-Type':'application/json'},
        body: '{}',
      });
      if (!response.ok) throw new Error(`sync plan HTTP ${response.status}: ${await response.text()}`);
      syncPlanState = await response.json();
      for (const conflict of syncConflicts(syncPlanState)) {
        syncExpanded[conflict.id] = true;
      }
      renderSyncPlan();
    } catch(error) {
      detail.innerHTML=`<span class="kind">sync</span><h2>GitLab reconciliation</h2><div class="description error">${escapeHtml(error.message)}</div>`;
    }
  }

  function syncApplyPayload() {
    if (!syncPlanState) return null;
    return {
      remote: syncPlanState.remote,
      conflictPolicy: 'fail',
      conflictOverrides: {...syncOverrides},
    };
  }

  async function applySync() {
    if (!syncPlanState) return;
    const unresolved = unresolvedSyncConflicts();
    if (unresolved.length) {
      syncApplyError = `${unresolved.length} conflict(s) still require a decision.`;
      renderSyncPlan();
      return;
    }

    const button = detail.querySelector('#apply-sync');
    if (button) {
      button.disabled = true;
      button.textContent = 'Starting…';
    }
    syncApplyError = '';

    try {
      const response = await apiFetch('/api/v1/sync/apply', {
        method:'POST',
        headers:{
          'Content-Type':'application/json',
          'If-Match':`"${syncPlanState.revision}"`,
        },
        body:JSON.stringify(syncApplyPayload()),
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        if (response.status === 409) {
          throw new Error(`Portfolio changed since this plan was calculated (current revision ${problem.currentRevision ?? '?'}). Recalculate before applying.`);
        }
        throw new Error(problem.detail || `sync apply HTTP ${response.status}`);
      }
      const op = await response.json();
      await showOperation(op.id);
    } catch(error) {
      syncApplyError = error.message;
      renderSyncPlan();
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
      if(currentView==='milestones' || currentView==='board') loadMilestones().catch(()=>{});
    }
  }

  const BOARD_FALLBACK_STATUSES = ['To do', 'In progress', 'Done', "Won't do", 'Duplicate'];

  function ensureBoardMilestone() {
    const milestones = portfolioData.milestones || [];
    if (boardState.milestone && milestones.some(m => m.id === boardState.milestone)) return boardState.milestone;
    const active = milestones.find(m => ['active','open','opened'].includes(String(m.state || '').toLowerCase()));
    boardState.milestone = active?.id || milestones[0]?.id || '';
    return boardState.milestone;
  }

  function selectedBoardMilestone() {
    const id = ensureBoardMilestone();
    return (portfolioData.milestones || []).find(m => m.id === id) || null;
  }

  function boardEpicName(ref) {
    if (!ref) return '';
    const key = String(ref).trim().toLowerCase();
    const epic = (portfolioData.epics || []).find(item =>
      [item.id, item.slug, item.title].filter(Boolean).some(v => String(v).trim().toLowerCase() === key)
    );
    return epic?.title || ref;
  }

  function boardIssuesForMilestone() {
    const milestoneID = ensureBoardMilestone();
    if (!milestoneID) return [];
    const q = search.value.trim().toLowerCase();
    return (portfolioData.issues || []).filter(issue => {
      if (milestoneKey(issue.milestone) !== milestoneID) return false;
      if (!q) return true;
      return [
        issue.title,
        projectName(issue.project),
        boardEpicName(issue.parent),
        issue.status,
        issue.state,
        ...(issue.labels || []),
        ...assigneeSearchValues(issue.assignees),
      ].filter(Boolean).join(' ').toLowerCase().includes(q);
    });
  }

  function boardStatusDefinitions() {
    const seen = new Set();
    const out = [];
    const add = (name, category='') => {
      name = String(name || '').trim();
      if (!name) return;
      const key = name.toLowerCase();
      if (seen.has(key)) return;
      seen.add(key);
      out.push({name, category:String(category || '')});
    };
    for (const status of boardState.statuses || []) add(status.name, status.category);
    for (const name of BOARD_FALLBACK_STATUSES) add(name);
    return out;
  }

  function boardStatusForIssue(issue) {
    return String(issue.status || '').trim() || 'To do';
  }

  function boardColumns() {
    const issues = boardIssuesForMilestone();
    const defs = boardStatusDefinitions();
    const columns = defs.map(status => ({...status, items:[]}));
    const index = new Map(columns.map((column, i) => [column.name.toLowerCase(), i]));
    for (const issue of issues) {
      const status = boardStatusForIssue(issue);
      let idx = index.get(status.toLowerCase());
      if (idx === undefined) {
        idx = columns.length;
        index.set(status.toLowerCase(), idx);
        columns.push({name:status, category:'', items:[]});
      }
      columns[idx].items.push(issue);
    }
    for (const column of columns) {
      column.items.sort((a,b) => String(a.title || '').localeCompare(String(b.title || ''), undefined, {sensitivity:'base'}));
    }
    return columns;
  }

  function boardStatusTerminal(name, category='') {
    const n = String(name || '').trim().toLowerCase();
    const c = String(category || '').trim().toLowerCase();
    return ['done', "won't do", 'duplicate'].includes(n) || ['done','closed','canceled','cancelled'].includes(c);
  }

  function boardMilestoneOptions() {
    const q = boardState.milestoneSearch.trim().toLowerCase();
    const issues = portfolioData.issues || [];
    return (portfolioData.milestones || [])
      .map(milestone => ({
        ...milestone,
        issueCount: issues.filter(issue => milestoneKey(issue.milestone) === milestone.id).length,
      }))
      .filter(milestone => !q || [milestone.title,milestone.slug,milestone.state,milestone.dueDate]
        .filter(Boolean).join(' ').toLowerCase().includes(q))
      .sort((a,b) => {
        const aa = ['active','open','opened'].includes(String(a.state || '').toLowerCase()) ? 0 : 1;
        const bb = ['active','open','opened'].includes(String(b.state || '').toLowerCase()) ? 0 : 1;
        if (aa !== bb) return aa - bb;
        const ad = a.dueDate || '9999-99-99', bd = b.dueDate || '9999-99-99';
        if (ad !== bd) return ad.localeCompare(bd);
        return String(a.title || '').localeCompare(String(b.title || ''), undefined, {sensitivity:'base'});
      });
  }

  function boardMilestonePickerHTML() {
    const selected = selectedBoardMilestone();
    const options = boardMilestoneOptions();
    const visible = options.slice(0,20);
    return `<div class="board-milestone-picker ${boardState.milestoneOpen?'open':''}">
      <span class="board-control-label">Milestone</span>
      <button type="button" class="board-milestone-trigger" id="board-milestone-trigger">
        <span><b>${escapeHtml(selected?.title || 'No milestone')}</b>${selected?.dueDate?`<small>Due ${escapeHtml(selected.dueDate)}</small>`:''}</span>
        <i>⌄</i>
      </button>
      <div class="board-milestone-popover" ${boardState.milestoneOpen?'':'hidden'}>
        <div class="facet-search-wrap"><span>⌕</span><input id="board-milestone-search" value="${escapeAttr(boardState.milestoneSearch)}" placeholder="Search milestones…" autocomplete="off"></div>
        <div class="board-milestone-options">
          ${visible.length ? visible.map(m => `<button type="button" class="board-milestone-option ${m.id===boardState.milestone?'selected':''}" data-board-milestone="${escapeAttr(m.id)}">
            <span><b>${escapeHtml(m.title)}</b><small>${escapeHtml([m.state,m.dueDate?`Due ${m.dueDate}`:''].filter(Boolean).join(' · '))}</small></span>
            <em>${m.issueCount}</em>
          </button>`).join('') : '<div class="facet-empty">No matching milestones</div>'}
        </div>
        <div class="facet-footer">${options.length>20?`20 of ${options.length} results · continue typing to narrow`:`${options.length} result${options.length===1?'':'s'}`}</div>
      </div>
    </div>`;
  }

  async function loadBoardStatuses(force=false) {
    if (boardState.loadingStatuses) return;
    if (!force && boardState.statuses.length) return;
    boardState.loadingStatuses = true;
    boardState.statusError = '';
    try {
      await loadRemotes();
      const remote = portfolioData.remote || remoteOptions.find(r=>r.active)?.name || remoteOptions[0]?.name || '';
      if (!remote) throw new Error('No GitLab remote configured; using default statuses.');
      const path = `/api/v1/remotes/${encodeURIComponent(remote)}/statuses`;
      const response = await apiFetch(path);
      if (!response.ok) throw new Error(await apiHTTPError(path,response,'board statuses'));
      const payload = await response.json();
      boardState.statuses = payload.statuses || [];
    } catch (error) {
      boardState.statuses = [];
      boardState.statusError = error.message;
    } finally {
      boardState.loadingStatuses = false;
      if (currentView === 'board') renderBoard();
    }
  }

  async function moveBoardIssueStatus(issueID, status) {
    const issue = (portfolioData.issues || []).find(item => item.id === issueID);
    if (!issue || boardStatusForIssue(issue).toLowerCase() === String(status).toLowerCase()) return;
    boardState.statusError = '';
    try {
      const path = `/api/v1/issues/${encodeURIComponent(issueID)}`;
      const response = await apiFetch(path, {
        method:'PATCH',
        headers:{'Content-Type':'application/json','If-Match':`"${graph.revision}"`},
        body:JSON.stringify({status}),
      });
      if (!response.ok) {
        const problem = await response.json().catch(()=>({}));
        if (response.status === 409) {
          await load();
          throw new Error(`Portfolio changed while moving the issue. The board was reloaded; retry on revision ${problem.currentRevision ?? graph.revision}.`);
        }
        throw new Error(problem.detail || `move issue HTTP ${response.status}`);
      }
      boardState.droppedAt = Date.now();
      await load();
      lastEvent.textContent = `moved ${issue.title} → ${status}`;
    } catch (error) {
      boardState.statusError = error.message;
      renderBoard();
    }
  }

  function renderBoard() {
    ensureBoardMilestone();
    const milestone = selectedBoardMilestone();
    if (!milestone) {
      boardShell.innerHTML = `<div class="board-empty"><h2>Portfolio Board</h2><p>No milestone available. Create or import a milestone first.</p><button type="button" class="primary-action" id="board-create-milestone">+ Create milestone</button></div>`;
      const create = boardShell.querySelector('#board-create-milestone');
      if (create) create.onclick=()=>showMilestoneForm();
      return;
    }

    const columns = boardColumns();
    const allIssues = (portfolioData.issues || []).filter(issue => milestoneKey(issue.milestone) === milestone.id);
    let terminal = 0;
    for (const issue of allIssues) {
      const def = columns.find(column => column.name.toLowerCase() === boardStatusForIssue(issue).toLowerCase());
      if (String(issue.state || '').toLowerCase() === 'closed' || boardStatusTerminal(boardStatusForIssue(issue), def?.category)) terminal++;
    }
    const progress = allIssues.length ? Math.round(terminal * 100 / allIssues.length) : 0;

    const columnHTML = columns.map(column => {
      const cards = column.items.length ? column.items.map(issue => {
        const labels=(issue.labels || []).slice(0,2).map(label=>`<span>${escapeHtml(label)}</span>`).join('');
        const more=(issue.labels || []).length>2?`<em>+${issue.labels.length-2}</em>`:'';
        const epic=boardEpicName(issue.parent);
        const assignees=assigneeDisplayList(issue.assignees).join(', ');
        return `<article class="board-card ${String(issue.state || '').toLowerCase()==='closed'?'closed':''}" draggable="true" data-board-issue="${escapeAttr(issue.id)}">
          <div class="board-card-title"><b>${escapeHtml(issue.title)}</b><small>${escapeHtml(issue.id)}</small></div>
          <div class="board-card-project">${escapeHtml(projectName(issue.project) || issue.project || 'No project')}</div>
          ${epic?`<div class="board-card-epic">◈ ${escapeHtml(epic)}</div>`:''}
          ${(labels||more)?`<div class="board-card-labels">${labels}${more}</div>`:''}
          ${assignees?`<div class="board-card-assignees" title="${escapeAttr((issue.assignees || []).map(assigneeTitle).join(', '))}">${escapeHtml(assignees)}</div>`:''}
        </article>`;
      }).join('') : '<div class="board-column-empty">No issues</div>';
      return `<section class="board-column" data-board-status="${escapeAttr(column.name)}">
        <header><span><b>${escapeHtml(column.name)}</b>${column.category?`<small>${escapeHtml(column.category)}</small>`:''}</span><em>${column.items.length}</em></header>
        <div class="board-drop-zone">${cards}</div>
      </section>`;
    }).join('');

    boardShell.innerHTML = `<div class="board-toolbar">
      ${boardMilestonePickerHTML()}
      <div class="board-progress-summary"><div><b>${allIssues.length}</b><span>issues</span></div><div><b>${progress}%</b><span>terminal</span></div></div>
      <button type="button" class="secondary-action" id="board-refresh-statuses" title="Reload statuses from GitLab">↻ Statuses</button>
      <button type="button" class="primary-action" id="board-new-issue">+ Issue</button>
    </div>
    ${boardState.statusError?`<div class="board-status-warning">${escapeHtml(boardState.statusError)} <span>Fallback/local statuses are still available.</span></div>`:''}
    <div class="board-progress"><i style="width:${progress}%"></i></div>
    <div class="board-columns">${columnHTML}</div>`;

    const trigger=boardShell.querySelector('#board-milestone-trigger');
    if(trigger) trigger.onclick=()=>{boardState.milestoneOpen=!boardState.milestoneOpen;renderBoard();};
    const msSearch=boardShell.querySelector('#board-milestone-search');
    if(msSearch){
      msSearch.oninput=()=>{boardState.milestoneSearch=msSearch.value;renderBoard();setTimeout(()=>{const i=boardShell.querySelector('#board-milestone-search');if(i){i.focus();i.setSelectionRange(i.value.length,i.value.length)}},0)};
      setTimeout(()=>{if(boardState.milestoneOpen){const i=boardShell.querySelector('#board-milestone-search');if(i)i.focus()}},0);
    }
    boardShell.querySelectorAll('[data-board-milestone]').forEach(button=>{
      button.onclick=()=>{boardState.milestone=button.dataset.boardMilestone;boardState.milestoneOpen=false;boardState.milestoneSearch='';renderBoard();};
    });
    const refresh=boardShell.querySelector('#board-refresh-statuses'); if(refresh) refresh.onclick=()=>loadBoardStatuses(true);
    const create=boardShell.querySelector('#board-new-issue'); if(create) create.onclick=()=>showCreateItem('issue',{milestone:boardState.milestone});

    boardShell.querySelectorAll('[data-board-issue]').forEach(card=>{
      card.ondragstart=event=>{
        boardState.draggingIssue=card.dataset.boardIssue;
        event.dataTransfer.effectAllowed='move';
        event.dataTransfer.setData('text/plain',boardState.draggingIssue);
        card.classList.add('dragging');
      };
      card.ondragend=()=>{boardState.draggingIssue='';card.classList.remove('dragging');boardShell.querySelectorAll('.board-column.drag-over').forEach(c=>c.classList.remove('drag-over'));};
      card.onclick=async()=>{
        if(Date.now()-boardState.droppedAt<350)return;
        const issue=(portfolioData.issues || []).find(item=>item.id===card.dataset.boardIssue);if(!issue)return;
        const node=graph.nodes.find(candidate=>candidate.id===issue.id)||{...issue,projectName:projectName(issue.project)};
        selected=node;await loadDetail(node);
      };
    });
    boardShell.querySelectorAll('[data-board-status]').forEach(column=>{
      column.ondragover=event=>{event.preventDefault();event.dataTransfer.dropEffect='move';column.classList.add('drag-over');};
      column.ondragleave=event=>{if(!column.contains(event.relatedTarget))column.classList.remove('drag-over');};
      column.ondrop=event=>{
        event.preventDefault();column.classList.remove('drag-over');
        const issueID=event.dataTransfer.getData('text/plain')||boardState.draggingIssue;
        if(issueID)moveBoardIssueStatus(issueID,column.dataset.boardStatus);
      };
    });
  }

  function renderCurrentView() {
    if (currentView === 'board') {
      renderBoard();
    } else if (currentView === 'milestones') {
      renderMilestones();
    } else if (currentView === 'projects') {
      renderProjects();
    } else if (currentView === 'issues' || currentView === 'epics') {
      renderWorkItemsTable();
    } else {
      render();
    }
  }

  function setViewVisibility(view) {
    const portfolioMode = view === 'portfolio';
    const boardMode = view === 'board';
    const workItemsMode = view === 'issues' || view === 'epics';
    const projectMode = view === 'projects';
    const milestoneMode = view === 'milestones';

    canvas.hidden = !portfolioMode;
    boardView.hidden = !boardMode;
    workItemsView.hidden = !workItemsMode;
    projectsView.hidden = !projectMode;
    milestonesView.hidden = !milestoneMode;

    viewPortfolio.classList.toggle('active', portfolioMode);
    viewBoard.classList.toggle('active', boardMode);
    viewIssues.classList.toggle('active', view === 'issues');
    viewEpics.classList.toggle('active', view === 'epics');
    viewProjects.classList.toggle('active', projectMode);
    viewMilestones.classList.toggle('active', milestoneMode);

    fitButton.hidden = !portfolioMode;
    search.placeholder = milestoneMode
      ? 'Filter milestones by title, state or date…'
      : boardMode
        ? 'Filter board cards by title, project, epic, label or assignee…'
      : projectMode
        ? 'Search projects by name, ID, GitLab path, owner or default label…'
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

    if (view === 'board') {
      ensureBoardMilestone();
      renderBoard();
      loadBoardStatuses().catch(()=>{});
    } else if (view === 'milestones') {
      await loadMilestones();
    } else if (view === 'projects') {
      renderProjects();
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

  function projectDTO(projectID) {
    return (portfolioData.projects || []).find(project => project.id === projectID) || null;
  }

  function projectName(projectID) {
    return projectDTO(projectID)?.name || projectID || '';
  }

  function milestoneDTO(ref) {
    if (!ref) return null;
    const normalized = String(ref).trim().toLowerCase();
    return (portfolioData.milestones || []).find(milestone =>
      [milestone.id, milestone.slug, milestone.title]
        .filter(Boolean)
        .some(candidate => String(candidate).trim().toLowerCase() === normalized)
    ) || null;
  }

  function milestoneName(ref) {
    if (!ref) return '';
    return milestoneDTO(ref)?.title || ref;
  }

  function milestoneKey(ref) {
    if (!String(ref || '').trim()) return '__none__';
    return milestoneDTO(ref)?.id || String(ref).trim();
  }

  function matchesSearch(item) {
    const q = search.value.trim().toLowerCase();
    if (!q) return true;
    return [
      item.title,
      item.project,
      projectName(item.project),
      item.status,
      item.state,
      item.milestone,
      milestoneName(item.milestone),
      ...(item.labels || []),
      ...assigneeSearchValues(item.assignees),
    ].filter(Boolean).join(' ').toLowerCase().includes(q);
  }

  function facetMatches(item, facet, value) {
    if (value === '__none__') {
      if (facet === 'milestone') return !String(item.milestone || '').trim();
      if (facet === 'assignee') return !(item.assignees || []).length;
    }
    switch (facet) {
      case 'project': return item.project === value;
      case 'status': return item.status === value;
      case 'state': return item.state === value;
      case 'milestone': return milestoneKey(item.milestone) === value;
      case 'assignee': return assigneeUsernames(item.assignees).includes(value);
      case 'labels': return (item.labels || []).includes(value);
      default: return true;
    }
  }

  function matchesTableFilters(item, excludeFacet='') {
    if (!matchesSearch(item)) return false;
    if (currentView === 'issues') {
      if (excludeFacet !== 'project' && tableFilters.project && !facetMatches(item, 'project', tableFilters.project)) return false;
      if (excludeFacet !== 'status' && tableFilters.status && !facetMatches(item, 'status', tableFilters.status)) return false;
    }
    if (excludeFacet !== 'state' && tableFilters.state && !facetMatches(item, 'state', tableFilters.state)) return false;
    if (excludeFacet !== 'milestone' && tableFilters.milestone && !facetMatches(item, 'milestone', tableFilters.milestone)) return false;
    if (excludeFacet !== 'assignee' && tableFilters.assignee && !facetMatches(item, 'assignee', tableFilters.assignee)) return false;
    if (excludeFacet !== 'labels' && tableFilters.labels.length) {
      const labels = item.labels || [];
      if (!tableFilters.labels.every(label => labels.includes(label))) return false;
    }
    return true;
  }

  function facetLabel(facet, value) {
    if (value === '__none__') return facet === 'milestone' ? 'No milestone' : 'Unassigned';
    switch (facet) {
      case 'project': return projectName(value);
      case 'milestone': return milestoneName(value);
      case 'assignee': return findAssignee(value)?.name || `@${value}`;
      default: return value;
    }
  }

  function facetMeta(facet, value) {
    if (value === '__none__') return '';
    if (facet === 'project') {
      const project = projectDTO(value);
      return project?.gitlabPath || value;
    }
    if (facet === 'milestone') {
      const milestone = milestoneDTO(value);
      if (!milestone) return '';
      return [
        milestone.dueDate ? `Due ${milestone.dueDate}` : '',
        milestone.state || '',
      ].filter(Boolean).join(' · ');
    }
    if (facet === 'assignee') {
      const assignee = findAssignee(value);
      return assignee?.name ? `@${assignee.username}` : '';
    }
    return '';
  }

  function facetIsSelected(facet, value) {
    if (facet === 'labels') return tableFilters.labels.includes(value);
    return tableFilters[facet] === value;
  }

  function facetCandidates(facet) {
    let base = tableItems().filter(item => matchesTableFilters(item, facet));

    // Label counts represent the result of ADDING the candidate to the current
    // AND-selection, so keep already-selected labels in the counting base.
    if (facet === 'labels' && tableFilters.labels.length) {
      base = base.filter(item => tableFilters.labels.every(label => (item.labels || []).includes(label)));
    }

    const counts = new Map();
    const add = value => {
      value = String(value || '').trim();
      if (!value) return;
      counts.set(value, (counts.get(value) || 0) + 1);
    };

    for (const item of base) {
      switch (facet) {
        case 'project':
          add(item.project);
          break;
        case 'milestone':
          add(milestoneKey(item.milestone));
          break;
        case 'assignee':
          if ((item.assignees || []).length) {
            for (const assignee of new Set(assigneeUsernames(item.assignees))) add(assignee);
          } else {
            add('__none__');
          }
          break;
        case 'labels':
          for (const label of new Set(item.labels || [])) add(label);
          break;
      }
    }

    // Preserve a selected value even when another facet temporarily drives its
    // count to zero, so it can always be cleared from the combobox.
    if (facet === 'labels') {
      for (const label of tableFilters.labels) {
        if (!counts.has(label)) counts.set(label, 0);
      }
    } else if (tableFilters[facet] && !counts.has(tableFilters[facet])) {
      counts.set(tableFilters[facet], 0);
    }

    const q = String(tableComboboxSearch[facet] || '').trim().toLowerCase();
    return [...counts.entries()]
      .map(([value,count]) => ({
        value,
        label: facetLabel(facet, value),
        meta: facetMeta(facet, value),
        count,
        selected: facetIsSelected(facet, value),
      }))
      .filter(candidate => {
        if (!q) return true;
        return [candidate.label, candidate.meta, candidate.value]
          .filter(Boolean).join(' ').toLowerCase().includes(q);
      })
      .sort((a,b) => {
        if (a.selected !== b.selected) return a.selected ? -1 : 1;
        if (a.count !== b.count) return b.count - a.count;
        return a.label.localeCompare(b.label, undefined, {sensitivity:'base'});
      });
  }

  function facetOptionsHTML(facet) {
    const all = facetCandidates(facet);
    const visible = all.slice(0, 20);
    const active = Math.max(0, Math.min(tableComboboxActive[facet] || 0, Math.max(visible.length - 1, 0)));
    tableComboboxActive[facet] = active;

    const options = visible.length ? visible.map((candidate,index) => `
      <button
        type="button"
        class="facet-option ${candidate.selected?'selected':''} ${index===active?'active':''}"
        role="option"
        aria-selected="${candidate.selected?'true':'false'}"
        data-facet-option="${escapeAttr(facet)}"
        data-facet-value="${escapeAttr(candidate.value)}"
      >
        <span class="facet-option-check">${candidate.selected?'✓':''}</span>
        <span class="facet-option-main">
          <b>${escapeHtml(candidate.label)}</b>
          ${candidate.meta?`<small>${escapeHtml(candidate.meta)}</small>`:''}
        </span>
        <span class="facet-count">${candidate.count}</span>
      </button>`).join('')
      : `<div class="facet-empty">No matching values</div>`;

    const footer = all.length > 20
      ? `<div class="facet-footer">20 of ${all.length} results · continue typing to narrow</div>`
      : `<div class="facet-footer">${all.length} result${all.length===1?'':'s'}</div>`;

    return options + footer;
  }

  function singleFacetCombobox(facet, label, placeholder) {
    const selectedValue = tableFilters[facet];
    const selectedLabel = selectedValue ? facetLabel(facet, selectedValue) : '';
    const open = tableComboboxOpen === facet;
    return `
      <div class="facet-field">
        <span class="facet-label">${escapeHtml(label)}</span>
        <div class="facet-combobox ${open?'open':''}" data-facet="${escapeAttr(facet)}">
          <button type="button" class="facet-trigger ${selectedValue?'has-value':''}" data-facet-open="${escapeAttr(facet)}" aria-expanded="${open?'true':'false'}">
            <span>${selectedValue?escapeHtml(selectedLabel):escapeHtml(placeholder)}</span>
            ${selectedValue
              ? `<i data-facet-clear="${escapeAttr(facet)}" title="Clear">×</i>`
              : '<i class="facet-chevron">⌄</i>'}
          </button>
          <div class="facet-popover" ${open?'':'hidden'}>
            <div class="facet-search-wrap">
              <span>⌕</span>
              <input data-facet-search="${escapeAttr(facet)}" value="${escapeAttr(tableComboboxSearch[facet] || '')}" placeholder="Search ${escapeAttr(label.toLowerCase())}…" autocomplete="off">
            </div>
            <div class="facet-options" role="listbox">${facetOptionsHTML(facet)}</div>
          </div>
        </div>
      </div>`;
  }

  function labelsFacetCombobox() {
    const facet = 'labels';
    const open = tableComboboxOpen === facet;
    const chips = tableFilters.labels.map(label => `
      <button type="button" class="facet-chip" data-label-remove="${escapeAttr(label)}">
        ${escapeHtml(label)} <span>×</span>
      </button>`).join('');

    return `
      <div class="facet-field facet-field-labels">
        <span class="facet-label">Labels <small>all selected</small></span>
        <div class="facet-combobox multi ${open?'open':''}" data-facet="labels">
          <div class="facet-multi-control" data-facet-open="labels">
            <div class="facet-chips">${chips}</div>
            <input
              data-facet-search="labels"
              value="${escapeAttr(tableComboboxSearch.labels || '')}"
              placeholder="${tableFilters.labels.length?'Add label…':'Search labels…'}"
              autocomplete="off"
            >
          </div>
          <div class="facet-popover" ${open?'':'hidden'}>
            <div class="facet-options" role="listbox">${facetOptionsHTML('labels')}</div>
          </div>
        </div>
      </div>`;
  }

  function smallFacetSelect(facet, label, values) {
    const base = tableItems().filter(item => matchesTableFilters(item, facet));
    const options = values.map(value => ({
      value,
      count: base.filter(item => facetMatches(item, facet, value)).length,
    })).filter(option => option.count > 0 || tableFilters[facet] === option.value);

    return `<label class="compact-filter">${escapeHtml(label)}
      <select data-table-filter="${escapeAttr(facet)}">
        <option value="">All</option>
        ${options.map(option => `<option value="${escapeAttr(option.value)}"${option.value===tableFilters[facet]?' selected':''}>${escapeHtml(option.value)} · ${option.count}</option>`).join('')}
      </select>
    </label>`;
  }

  function wireFacetOptionButtons(container) {
    if (!container) return;
    container.querySelectorAll('[data-facet-option]').forEach(option => {
      option.onclick = event => {
        event.preventDefault();
        event.stopPropagation();
        applyFacetSelection(option.dataset.facetOption, option.dataset.facetValue);
      };
    });
  }

  function refreshFacetDropdown(facet) {
    const container = workItemsShell.querySelector(`.facet-combobox[data-facet="${CSS.escape(facet)}"]`);
    if (!container) return;
    const options = container.querySelector('.facet-options');
    if (options) options.innerHTML = facetOptionsHTML(facet);
    wireFacetOptionButtons(container);
  }

  function closeFacetCombobox() {
    if (!tableComboboxOpen) return;
    tableComboboxOpen = '';
    workItemsShell.querySelectorAll('.facet-combobox.open').forEach(combo => combo.classList.remove('open'));
    workItemsShell.querySelectorAll('.facet-popover').forEach(popover => popover.hidden = true);
  }

  function openFacetCombobox(facet) {
    tableComboboxOpen = facet;
    tableComboboxActive[facet] = 0;
    workItemsShell.querySelectorAll('.facet-combobox').forEach(combo => {
      const open = combo.dataset.facet === facet;
      combo.classList.toggle('open', open);
      const popover = combo.querySelector('.facet-popover');
      if (popover) popover.hidden = !open;
    });
    refreshFacetDropdown(facet);
    const input = workItemsShell.querySelector(`[data-facet-search="${CSS.escape(facet)}"]`);
    if (input) {
      input.focus();
      input.setSelectionRange(input.value.length, input.value.length);
    }
  }

  function applyFacetSelection(facet, value) {
    if (facet === 'labels') {
      tableFilters.labels = tableFilters.labels.includes(value)
        ? tableFilters.labels.filter(label => label !== value)
        : [...tableFilters.labels, value];
      tableComboboxSearch.labels = '';
      tableComboboxActive.labels = 0;
      tableComboboxOpen = 'labels';
    } else {
      tableFilters[facet] = value;
      tableComboboxOpen = '';
      tableComboboxSearch[facet] = '';
    }
    renderWorkItemsTable();
    if (facet === 'labels') {
      setTimeout(() => openFacetCombobox('labels'), 0);
    }
  }

  function handleFacetKeydown(event, facet) {
    const candidates = facetCandidates(facet).slice(0,20);
    if (event.key === 'Escape') {
      event.preventDefault();
      closeFacetCombobox();
      return;
    }
    if (!candidates.length) return;

    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const delta = event.key === 'ArrowDown' ? 1 : -1;
      tableComboboxActive[facet] = (tableComboboxActive[facet] + delta + candidates.length) % candidates.length;
      refreshFacetDropdown(facet);
      return;
    }
    if (event.key === 'Enter') {
      event.preventDefault();
      const candidate = candidates[tableComboboxActive[facet] || 0];
      if (candidate) applyFacetSelection(facet, candidate.value);
    }
  }

  function sortTableItems(items) {
    const key = tableFilters.sort;
    const direction = tableFilters.direction === 'asc' ? 1 : -1;
    const value = item => {
      switch (key) {
        case 'project': return projectName(item.project);
        case 'milestone': return milestoneName(item.milestone);
        case 'labels': return (item.labels || []).join(', ');
        case 'assignees': return assigneeDisplayList(item.assignees).join(', ');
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

  function sortIndicator(key) {
    if (tableFilters.sort !== key) return '';
    return tableFilters.direction === 'asc' ? ' ↑' : ' ↓';
  }

  function activeTableFilterCount() {
    return [
      currentView === 'issues' ? tableFilters.project : '',
      currentView === 'issues' ? tableFilters.status : '',
      tableFilters.state,
      tableFilters.milestone,
      tableFilters.assignee,
      ...tableFilters.labels,
    ].filter(Boolean).length;
  }

  function renderWorkItemsTable() {
    const kind = currentView === 'issues' ? 'issue' : 'epic';
    const items = tableItems();
    const visible = sortTableItems(items.filter(item => matchesTableFilters(item)));
    const activeFilters = activeTableFilterCount();

    const statuses = uniqueValues(items, item => item.status);
    const states = uniqueValues(items, item => item.state);

    const filters = [
      currentView === 'issues'
        ? singleFacetCombobox('project', 'Project', 'All projects')
        : '',
      currentView === 'issues'
        ? smallFacetSelect('status', 'Status', statuses)
        : '',
      smallFacetSelect('state', 'State', states),
      singleFacetCombobox('milestone', 'Milestone', 'All milestones'),
      labelsFacetCombobox(),
      singleFacetCombobox('assignee', 'Assignee', 'All assignees'),
    ].filter(Boolean).join('');

    const rows = visible.length ? visible.map(item => {
      const labels = (item.labels || []).slice(0,3).map(label => `<span>${escapeHtml(label)}</span>`).join('');
      const moreLabels = (item.labels || []).length > 3 ? `<em>+${item.labels.length-3}</em>` : '';
      const assignees = assigneeDisplayList(item.assignees).join(', ') || '—';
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
        <td title="${escapeAttr((item.assignees || []).map(assigneeTitle).filter(Boolean).join(', ') || assignees)}">${escapeHtml(assignees)}</td>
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

    workItemsShell.querySelectorAll('[data-facet-open]').forEach(trigger => {
      trigger.onclick = event => {
        const facet = trigger.dataset.facetOpen;
        if (event.target.closest('[data-facet-clear]') || event.target.closest('[data-label-remove]')) return;
        // The multi-label search input opens on focus. Do not immediately
        // toggle it closed again when that click bubbles through the control.
        if (event.target.closest('[data-facet-search]')) {
          if (tableComboboxOpen !== facet) openFacetCombobox(facet);
          return;
        }
        if (tableComboboxOpen === facet) closeFacetCombobox();
        else openFacetCombobox(facet);
      };
    });

    workItemsShell.querySelectorAll('[data-facet-search]').forEach(input => {
      input.onfocus = () => {
        const facet = input.dataset.facetSearch;
        if (tableComboboxOpen !== facet) openFacetCombobox(facet);
      };
      input.oninput = () => {
        const facet = input.dataset.facetSearch;
        tableComboboxSearch[facet] = input.value;
        tableComboboxActive[facet] = 0;
        refreshFacetDropdown(facet);
      };
      input.onkeydown = event => handleFacetKeydown(event, input.dataset.facetSearch);
    });

    workItemsShell.querySelectorAll('.facet-combobox').forEach(wireFacetOptionButtons);

    workItemsShell.querySelectorAll('[data-facet-clear]').forEach(clear => {
      clear.onclick = event => {
        event.preventDefault();
        event.stopPropagation();
        const facet = clear.dataset.facetClear;
        tableFilters[facet] = '';
        tableComboboxSearch[facet] = '';
        tableComboboxOpen = '';
        renderWorkItemsTable();
      };
    });

    workItemsShell.querySelectorAll('[data-label-remove]').forEach(remove => {
      remove.onclick = event => {
        event.preventDefault();
        event.stopPropagation();
        tableFilters.labels = tableFilters.labels.filter(label => label !== remove.dataset.labelRemove);
        renderWorkItemsTable();
      };
    });

    const clear = workItemsShell.querySelector('#clear-table-filters');
    if (clear) clear.onclick = () => {
      tableFilters.project = '';
      tableFilters.status = '';
      tableFilters.state = '';
      tableFilters.milestone = '';
      tableFilters.assignee = '';
      tableFilters.labels = [];
      tableComboboxOpen = '';
      tableComboboxSearch = { project: '', milestone: '', labels: '', assignee: '' };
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

    if (tableComboboxOpen) {
      const input = workItemsShell.querySelector(`[data-facet-search="${CSS.escape(tableComboboxOpen)}"]`);
      if (input) setTimeout(() => {
        input.focus();
        input.setSelectionRange(input.value.length, input.value.length);
      }, 0);
    }
  }

  function projectIssueCount(projectID) {
    return (portfolioData.issues || []).filter(issue => issue.project === projectID).length;
  }

  function renderProjects() {
    const q = search.value.trim().toLowerCase();
    const projects = (portfolioData.projects || [])
      .filter(project => !q || [
        project.id, project.name, project.remote, project.gitlabPath,
        ...(project.owners || []), ...(project.defaultLabels || []),
        ...(project.defaultAssignees || []),
      ].filter(Boolean).join(' ').toLowerCase().includes(q))
      .slice()
      .sort((a,b) => a.name.localeCompare(b.name, undefined, {sensitivity:'base'}));

    const rows = projects.length ? projects.map(project => {
      const issueCount = projectIssueCount(project.id);
      const labels = (project.defaultLabels || []).slice(0,3)
        .map(label => `<span>${escapeHtml(label)}</span>`).join('');
      const more = (project.defaultLabels || []).length > 3
        ? `<em>+${project.defaultLabels.length - 3}</em>` : '';
      return `<tr data-project="${escapeAttr(project.id)}" tabindex="0">
        <td class="project-title-cell"><b>${escapeHtml(project.name)}</b><small>${escapeHtml(project.id)}</small></td>
        <td>${escapeHtml(project.gitlabPath || '—')}</td>
        <td>${escapeHtml(project.remote || portfolioData.remote || '—')}</td>
        <td><div class="wi-labels">${labels}${more}</div></td>
        <td>${escapeHtml((project.owners || []).join(', ') || '—')}</td>
        <td><span class="project-issue-count">${issueCount}</span></td>
      </tr>`;
    }).join('') : '<tr><td colspan="6" class="work-items-empty">No projects match this view.</td></tr>';

    projectsShell.innerHTML = `
      <div class="work-items-header">
        <div>
          <span class="kind">project list</span>
          <h2>Projects</h2>
          <p>${projects.length} of ${(portfolioData.projects || []).length} shown</p>
        </div>
      </div>
      <div class="work-items-table-wrap">
        <table class="work-items-table project-table">
          <thead><tr>
            <th>Project</th><th>GitLab path</th><th>Remote</th><th>Default labels</th><th>Owners</th><th>Issues</th>
          </tr></thead>
          <tbody>${rows}</tbody>
        </table>
      </div>`;

    projectsShell.querySelectorAll('[data-project]').forEach(row => {
      const open = () => showProjectDetail(row.dataset.project);
      row.onclick = open;
      row.onkeydown = event => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          open();
        }
      };
    });
  }

  async function projectRemoteOptions(selected='') {
    try { await loadRemotes(); } catch (_) {}
    const names = new Set((remoteOptions || []).map(remote => remote.name));
    if (selected) names.add(selected);
    if (portfolioData.remote) names.add(portfolioData.remote);
    return [...names].sort().map(name =>
      `<option value="${escapeAttr(name)}"${name===selected?' selected':''}>${escapeHtml(name)}</option>`
    ).join('');
  }

  async function showProjectDetail(id) {
    drawer.classList.add('open');
    detail.innerHTML = '<span class="kind">project</span><h2>Loading…</h2><div class="description loading">Loading project…</div>';
    try {
      const path = `/api/v1/projects/${encodeURIComponent(id)}`;
      const response = await apiFetch(path);
      if (!response.ok) throw new Error(await apiHTTPError(path, response, 'project detail'));
      const project = await response.json();
      detailRevision = responseRevision(response) || graph.revision;
      const issueCount = projectIssueCount(project.id);
      detail.innerHTML = `
        <span class="kind">project</span>
        <h2>${escapeHtml(project.name)}</h2>
        <dl>
          <div><dt>ID</dt><dd>${escapeHtml(project.id)}</dd></div>
          ${project.remote ? `<div><dt>Remote</dt><dd>${escapeHtml(project.remote)}</dd></div>` : ''}
          ${project.gitlabPath ? `<div><dt>GitLab path</dt><dd>${escapeHtml(project.gitlabPath)}</dd></div>` : ''}
          ${project.issueTemplate ? `<div><dt>Issue template</dt><dd>${escapeHtml(project.issueTemplate)}</dd></div>` : ''}
          <div><dt>Issues</dt><dd>${issueCount}</dd></div>
        </dl>
        ${(project.defaultLabels || []).length ? `<h3>Default labels</h3><div class="chips">${project.defaultLabels.map(v=>`<span>${escapeHtml(v)}</span>`).join('')}</div>` : ''}
        ${(project.defaultAssignees || []).length ? `<h3>Default assignees</h3><div class="chips">${project.defaultAssignees.map(v=>`<span>${escapeHtml(v)}</span>`).join('')}</div>` : ''}
        ${(project.owners || []).length ? `<h3>Owners</h3><div class="chips">${project.owners.map(v=>`<span>${escapeHtml(v)}</span>`).join('')}</div>` : ''}
        ${project.description ? `<h3>Description</h3><div class="description markdown-body">${renderMarkdown(project.description)}</div>` : ''}
        <div class="crud-error" id="project-crud-error"></div>
        ${issueCount ? `<div class="crud-guard">Delete is protected while ${issueCount} issue${issueCount===1?'':'s'} reference this project.</div>` : ''}
        <div class="drawer-actions">
          <button type="button" class="secondary-action" id="edit-project">Edit</button>
          <button type="button" class="danger-action" id="delete-project"${issueCount?' disabled':''}>Delete</button>
        </div>
        ${project.gitlabUrl ? `<a class="remote" href="${escapeAttr(project.gitlabUrl)}" target="_blank" rel="noopener noreferrer">Open in GitLab ↗</a>` : ''}
      `;
      detail.querySelector('#edit-project').onclick = () => showProjectForm(project);
      const del = detail.querySelector('#delete-project');
      if (del) del.onclick = () => deleteProject(project);
    } catch (error) {
      detail.innerHTML = `<span class="kind">project</span><h2>Project</h2><div class="description error">${escapeHtml(error.message)}</div>`;
    }
  }

  async function showProjectForm(project=null) {
    drawer.classList.add('open');
    const editing = !!project;
    const remoteHTML = await projectRemoteOptions(project?.remote || portfolioData.remote || '');
    detail.innerHTML = `
      <span class="kind">${editing?'project edit':'project create'}</span>
      <h2>${editing ? `Edit ${escapeHtml(project.name)}` : 'Create project'}</h2>
      <form id="project-form" class="item-form">
        ${editing
          ? `<label>ID<input value="${escapeAttr(project.id)}" disabled></label>`
          : `<label>ID <small>optional</small><input name="id" placeholder="platform-api"></label>`}
        <label>Name<input name="name" required value="${escapeAttr(project?.name || '')}" placeholder="Platform API"></label>
        <div class="form-row">
          <label>Remote<select name="remote"><option value="">No remote</option>${remoteHTML}</select></label>
          ${completionFieldHTML({name:'gitlabPath',label:'GitLab path',key:'projectPaths',selected:project?.gitlabPath||'',allowCustom:true,placeholder:'group/project'})}
        </div>
        ${completionFieldHTML({name:'issueTemplate',label:'Issue template',key:'issueTemplates',selected:project?.issueTemplate||'',emptyLabel:'Global/default',placeholder:'Search template…'})}
        ${completionFieldHTML({name:'labels',label:'Default labels',key:'labels',selected:project?.defaultLabels||[],multi:true,allowCustom:true,placeholder:'Search or add label…'})}
        ${completionFieldHTML({name:'assignees',label:'Default assignees',key:'users',selected:project?.defaultAssignees||[],multi:true,allowCustom:true,placeholder:'Name or username…'})}
        ${completionFieldHTML({name:'owners',label:'Owners',key:'users',selected:project?.owners||[],multi:true,allowCustom:true,placeholder:'Name or username…'})}
        <div class="markdown-editor">
          <div class="editor-head"><b>Description</b><button type="button" id="project-preview-toggle">Preview</button></div>
          <textarea name="description" rows="12">${escapeHtml(project?.description || '')}</textarea>
          <div class="markdown-preview markdown-body" hidden></div>
        </div>
        <div class="form-error" id="project-form-error"></div>
        <div class="drawer-actions">
          <button type="button" class="secondary-action" id="project-cancel">Cancel</button>
          <button type="submit" class="primary-action">${editing?'Save':'Create project'}</button>
        </div>
      </form>`;

    const form = detail.querySelector('#project-form');
    initCompletionFields(form);
    const textarea = form.elements.description;
    const preview = detail.querySelector('.markdown-preview');
    const toggle = detail.querySelector('#project-preview-toggle');
    let previewing=false;
    toggle.onclick=()=>{
      previewing=!previewing;
      textarea.hidden=previewing; preview.hidden=!previewing;
      toggle.textContent=previewing?'Edit Markdown':'Preview';
      if(previewing) preview.innerHTML=renderMarkdown(textarea.value);
    };
    detail.querySelector('#project-cancel').onclick=()=>editing?showProjectDetail(project.id):(showDetail(null),renderProjects());

    form.onsubmit=async event=>{
      event.preventDefault();
      const errorBox=detail.querySelector('#project-form-error');
      errorBox.textContent='';
      const body={
        name:form.elements.name.value.trim(),
        description:textarea.value,
        remote:form.elements.remote.value,
        gitlabPath:form.elements.gitlabPath.value.trim(),
        issueTemplate:form.elements.issueTemplate.value.trim(),
        labels:splitList(form.elements.labels.value),
        assignees:splitList(form.elements.assignees.value),
        owners:splitList(form.elements.owners.value),
      };
      if(!editing) body.id=form.elements.id.value.trim();
      const path=editing?`/api/v1/projects/${encodeURIComponent(project.id)}`:'/api/v1/projects';
      try{
        const response=await apiFetch(path,{
          method:editing?'PATCH':'POST',
          headers:{'Content-Type':'application/json','If-Match':`"${editing?detailRevision:graph.revision}"`},
          body:JSON.stringify(body),
        });
        if(!response.ok){
          const problem=await response.json().catch(()=>({}));
          throw new Error(problem.detail || `${editing?'update':'create'} project HTTP ${response.status}`);
        }
        const saved=await response.json();
        await load();
        currentView='projects'; setViewVisibility('projects'); renderProjects();
        await showProjectDetail(saved.id);
      }catch(error){ errorBox.textContent=error.message; }
    };
  }

  async function deleteProject(project) {
    if (!window.confirm(`Delete project "${project.name}"? This only succeeds when no issues reference it.`)) return;
    const errorBox=detail.querySelector('#project-crud-error');
    if(errorBox) errorBox.textContent='';
    try{
      const path=`/api/v1/projects/${encodeURIComponent(project.id)}`;
      const response=await apiFetch(path,{method:'DELETE',headers:{'If-Match':`"${detailRevision || graph.revision}"`}});
      if(!response.ok){
        const problem=await response.json().catch(()=>({}));
        throw new Error(problem.detail || `delete project HTTP ${response.status}`);
      }
      await load();
      selected=null; showDetail(null);
      currentView='projects'; setViewVisibility('projects'); renderProjects();
    }catch(error){ if(errorBox) errorBox.textContent=error.message; else alert(error.message); }
  }

  async function loadMilestones() {
    const path = '/api/v1/milestones-view';
    const response = await apiFetch(path);
    if (!response.ok) throw new Error(await apiHTTPError(path, response, 'milestones'));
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
      const path = `/api/v1/milestones/${encodeURIComponent(id)}/view`;
      const response = await apiFetch(path);
      if (!response.ok) throw new Error(await apiHTTPError(path, response, 'milestone detail'));
      const m = await response.json();
      detailRevision = responseRevision(response) || graph.revision;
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
          <div><dt>ID</dt><dd>${escapeHtml(m.id)}</dd></div>
          <div><dt>Slug</dt><dd>${escapeHtml(m.slug)}</dd></div>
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
        <div class="crud-error" id="milestone-crud-error"></div>
        ${m.totalItems ? `<div class="crud-guard">Delete is protected while ${m.totalItems} work item${m.totalItems===1?'':'s'} reference this milestone.</div>` : ''}
        <div class="drawer-actions">
          <button type="button" class="secondary-action" id="edit-milestone">Edit</button>
          <button type="button" class="danger-action" id="delete-milestone"${m.totalItems?' disabled':''}>Delete</button>
        </div>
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
      detail.querySelector('#edit-milestone').onclick=()=>showMilestoneForm(m);
      const del=detail.querySelector('#delete-milestone');
      if(del) del.onclick=()=>deleteMilestone(m);
    } catch (error) {
      detail.innerHTML = `<span class="kind">milestone</span><h2>Milestone</h2>
        <div class="description error">${escapeHtml(error.message)}</div>`;
    }
  }

  function showMilestoneForm(milestone=null) {
    const editing=!!milestone;
    drawer.classList.add('open');
    detail.innerHTML=`
      <span class="kind">${editing?'milestone edit':'milestone create'}</span>
      <h2>${editing?`Edit ${escapeHtml(milestone.title)}`:'Create milestone'}</h2>
      <form id="milestone-form" class="item-form">
        ${editing?`<label>ID<input value="${escapeAttr(milestone.id)}" disabled></label>`:''}
        <label>Title<input name="title" required value="${escapeAttr(milestone?.title || '')}" placeholder="Release 2.0"></label>
        <label>Slug <small>${editing?'changing it renames the Markdown file':'optional'}</small><input name="slug" value="${escapeAttr(milestone?.slug || '')}" placeholder="release-2-0"></label>
        <div class="form-row">
          <label>State<select name="state">
            <option value="active"${(milestone?.state || 'active')!=='closed'?' selected':''}>Active</option>
            <option value="closed"${milestone?.state==='closed'?' selected':''}>Closed</option>
          </select></label>
          <label>Start date<input name="startDate" type="date" value="${escapeAttr(milestone?.startDate || '')}"></label>
        </div>
        <label>Due date<input name="dueDate" type="date" value="${escapeAttr(milestone?.dueDate || '')}"></label>
        <div class="markdown-editor">
          <div class="editor-head"><b>Description</b><button type="button" id="milestone-preview-toggle">Preview</button></div>
          <textarea name="description" rows="14">${escapeHtml(milestone?.description || '')}</textarea>
          <div class="markdown-preview markdown-body" hidden></div>
        </div>
        <div class="form-error" id="milestone-form-error"></div>
        <div class="drawer-actions">
          <button type="button" class="secondary-action" id="milestone-cancel">Cancel</button>
          <button type="submit" class="primary-action">${editing?'Save':'Create milestone'}</button>
        </div>
      </form>`;

    const form=detail.querySelector('#milestone-form');
    const textarea=form.elements.description;
    const preview=detail.querySelector('.markdown-preview');
    const toggle=detail.querySelector('#milestone-preview-toggle');
    let previewing=false;
    toggle.onclick=()=>{
      previewing=!previewing;
      textarea.hidden=previewing;preview.hidden=!previewing;
      toggle.textContent=previewing?'Edit Markdown':'Preview';
      if(previewing) preview.innerHTML=renderMarkdown(textarea.value);
    };
    detail.querySelector('#milestone-cancel').onclick=()=>editing?showMilestoneDetail(milestone.id):(showDetail(null),renderMilestones());

    form.onsubmit=async event=>{
      event.preventDefault();
      const errorBox=detail.querySelector('#milestone-form-error');
      errorBox.textContent='';
      const body={
        title:form.elements.title.value.trim(),
        slug:form.elements.slug.value.trim(),
        state:form.elements.state.value,
        startDate:form.elements.startDate.value,
        dueDate:form.elements.dueDate.value,
        description:textarea.value,
      };
      if(!editing && !body.slug) delete body.slug;
      const path=editing?`/api/v1/milestones/${encodeURIComponent(milestone.id)}`:'/api/v1/milestones';
      try{
        const response=await apiFetch(path,{
          method:editing?'PATCH':'POST',
          headers:{'Content-Type':'application/json','If-Match':`"${editing?detailRevision:graph.revision}"`},
          body:JSON.stringify(body),
        });
        if(!response.ok){
          const problem=await response.json().catch(()=>({}));
          throw new Error(problem.detail || `${editing?'update':'create'} milestone HTTP ${response.status}`);
        }
        const saved=await response.json();
        await load();
        currentView='milestones';setViewVisibility('milestones');
        await loadMilestones();
        await showMilestoneDetail(saved.id);
      }catch(error){ errorBox.textContent=error.message; }
    };
  }

  async function deleteMilestone(milestone) {
    if (!window.confirm(`Delete milestone "${milestone.title}"? This only succeeds when no work items reference it.`)) return;
    const errorBox=detail.querySelector('#milestone-crud-error');
    if(errorBox) errorBox.textContent='';
    try{
      const path=`/api/v1/milestones/${encodeURIComponent(milestone.id)}`;
      const response=await apiFetch(path,{method:'DELETE',headers:{'If-Match':`"${detailRevision || graph.revision}"`}});
      if(!response.ok){
        const problem=await response.json().catch(()=>({}));
        throw new Error(problem.detail || `delete milestone HTTP ${response.status}`);
      }
      await load();
      currentView='milestones';setViewVisibility('milestones');
      await loadMilestones();
      selected=null;showDetail(null);
    }catch(error){ if(errorBox) errorBox.textContent=error.message; else alert(error.message); }
  }

  async function load() {
    const [gr,pr,cr]=await Promise.all([apiFetch('/api/v1/graph'),apiFetch('/api/v1/portfolio'),apiFetch('/api/v1/completions')]);
    if(!gr.ok||!pr.ok||!cr.ok)throw new Error(`HTTP ${gr.status}/${pr.status}/${cr.status}`);
    graph=await gr.json();const p=await pr.json();
    portfolioData=p; completionCatalog=await cr.json();
    revision.textContent=`revision ${graph.revision}`;
    counts.innerHTML=`<span><b>${p.counts.epics}</b> epics</span><span><b>${p.counts.issues}</b> issues</span><span><b>${p.counts.milestones}</b> milestones</span><span><b>${p.counts.projects}</b> projects</span>`;
    renderCurrentView();setConnection('connected');
  }

  search.addEventListener('input',renderCurrentView);
  document.addEventListener('click', event => {
    if (currentView === 'board') {
      if (event.target.closest('.board-milestone-picker')) return;
      if (boardState.milestoneOpen) {
        boardState.milestoneOpen = false;
        renderBoard();
      }
      return;
    }
    if (currentView !== 'issues' && currentView !== 'epics') return;
    if (event.target.closest('.facet-combobox')) return;
    closeFacetCombobox();
  });
  document.querySelector('#close').onclick=()=>{selected=null;showDetail(null);renderCurrentView()};
  document.querySelector('#fit').onclick=fit;
  document.querySelector('#create-item').onclick=()=>{
    if(currentView==='board') return showCreateItem('issue',{milestone:ensureBoardMilestone()});
    if(currentView==='projects') return showProjectForm();
    if(currentView==='milestones') return showMilestoneForm();
    return showCreateItem(currentView==='epics'?'epic':'issue');
  };
  document.querySelector('#import-gitlab').onclick=showImportGitLab;
  viewPortfolio.onclick=()=>switchView('portfolio').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  viewBoard.onclick=()=>switchView('board').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  viewIssues.onclick=()=>switchView('issues').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  viewEpics.onclick=()=>switchView('epics').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
  viewProjects.onclick=()=>switchView('projects').catch(e=>{setConnection('error');lastEvent.textContent=e.message});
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
        const path = '/api/v1/events';
        const response = await apiFetch(path);
        if (!response.ok) throw new Error(await apiHTTPError(path, response, 'events'));
        if (!response.body) throw new Error('events stream has no response body');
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
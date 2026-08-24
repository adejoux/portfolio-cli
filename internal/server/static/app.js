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

  let graph = { revision: 0, nodes: [], edges: [] };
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
      selected = node;
      render();
      drawer.classList.add('open');
      detail.innerHTML=`<span class="kind">${escapeHtml(node.kind)}</span>
        <h2>${escapeHtml(node.title)}</h2>
        <div class="description error">Could not load content: ${escapeHtml(error.message)}</div>`;
    }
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

      <h3>Content</h3>
      <div class="description">${n.description?escapeHtml(n.description):'<span class="empty">No Markdown content.</span>'}</div>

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

  async function load() {
    const [gr,pr]=await Promise.all([apiFetch('/api/v1/graph'),apiFetch('/api/v1/portfolio')]);
    if(!gr.ok||!pr.ok)throw new Error(`HTTP ${gr.status}/${pr.status}`);
    graph=await gr.json();const p=await pr.json();
    revision.textContent=`revision ${graph.revision}`;
    counts.innerHTML=`<span><b>${p.counts.epics}</b> epics</span><span><b>${p.counts.issues}</b> issues</span><span><b>${p.counts.projects}</b> projects</span>`;
    render();setConnection('connected');
  }

  search.addEventListener('input',render);
  document.querySelector('#close').onclick=()=>{selected=null;showDetail(null);render()};
  document.querySelector('#fit').onclick=fit;
  document.querySelector('#sync-plan').onclick=showSyncPlan;
  document.querySelector('#operations').onclick=showOperations;
  svg.addEventListener('click',()=>{selected=null;showDetail(null);render()});
  svg.addEventListener('wheel',e=>{e.preventDefault();const rect=svg.getBoundingClientRect();const mx=e.clientX-rect.left,my=e.clientY-rect.top;const old=scale;scale=Math.max(.25,Math.min(2.5,scale*(e.deltaY<0?1.1:.9)));tx=mx-(mx-tx)*(scale/old);ty=my-(my-ty)*(scale/old);applyTransform()},{passive:false});
  svg.addEventListener('pointerdown',e=>{dragging=true;svg.classList.add('dragging');startX=e.clientX;startY=e.clientY;baseX=tx;baseY=ty;svg.setPointerCapture(e.pointerId)});
  svg.addEventListener('pointermove',e=>{if(!dragging)return;tx=baseX+(e.clientX-startX);ty=baseY+(e.clientY-startY);applyTransform()});
  svg.addEventListener('pointerup',()=>{dragging=false;svg.classList.remove('dragging')});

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
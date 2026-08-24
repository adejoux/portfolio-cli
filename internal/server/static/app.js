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
      g.addEventListener('click',ev=>{ev.stopPropagation();selected=n;render();showDetail(n);});
      nodesLayer.appendChild(g);
    });
    applyTransform();
  }

  function showDetail(n) {
    if (!n) { drawer.classList.remove('open'); detail.innerHTML=''; return; }
    const chips=(n.labels||[]).map(x=>`<span>${escapeHtml(x)}</span>`).join('');
    detail.innerHTML=`<span class="kind">${escapeHtml(n.kind)}</span><h2>${escapeHtml(n.title)}</h2>
      <dl>
        <div><dt>State</dt><dd>${escapeHtml(n.state||'')}</dd></div>
        ${n.status?`<div><dt>Status</dt><dd>${escapeHtml(n.status)}</dd></div>`:''}
        ${n.projectName?`<div><dt>Project</dt><dd>${escapeHtml(n.projectName)}</dd></div>`:''}
        ${n.milestone?`<div><dt>Milestone</dt><dd>${escapeHtml(n.milestone)}</dd></div>`:''}
      </dl>
      ${chips?`<div class="chips">${chips}</div>`:''}
      ${n.description?`<div class="description">${escapeHtml(n.description)}</div>`:''}
      ${n.url?`<a class="remote" target="_blank" rel="noopener noreferrer" href="${escapeAttr(n.url)}">Open in GitLab ↗</a>`:''}`;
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
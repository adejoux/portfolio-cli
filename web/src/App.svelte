<script>
  import {
    SvelteFlow,
    Controls,
    MiniMap,
    Background,
    BackgroundVariant,
  } from '@xyflow/svelte';
  import '@xyflow/svelte/dist/style.css';
  import { renderMarkdown } from './markdown.js';

  let nodes = $state.raw([]);
  let edges = $state.raw([]);
  let graph = $state.raw({ revision: 0, nodes: [], edges: [] });
  let milestones = $state.raw([]);
  let currentView = $state('portfolio');
  let selectedMilestone = $state(null);
  let selected = $state(null);
  let selectedLoading = $state(false);
  let selectedError = $state('');
  let panel = $state('node');
  let syncPlan = $state(null);
  let operations = $state.raw([]);
  let activeOperation = $state(null);
  let panelError = $state('');
  let query = $state('');
  let status = $state('loading');
  let lastEvent = $state('');
  let counts = $state({ epics: 0, issues: 0, projects: 0, milestones: 0 });
  let apiToken = sessionStorage.getItem('portfolioToken') ?? '';

  async function apiFetch(path, options = {}, retry = true) {
    const headers = new Headers(options.headers ?? {});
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

  const NODE_W = 250;
  const COL_X = 330;
  const ROW_Y = 115;

  function depthMap(items, links) {
    const incoming = new Map(items.map((n) => [n.id, []]));
    for (const e of links.filter((e) => e.kind === 'hierarchy')) {
      if (incoming.has(e.target)) incoming.get(e.target).push(e.source);
    }
    const memo = new Map();
    const visiting = new Set();
    function depth(id) {
      if (memo.has(id)) return memo.get(id);
      if (visiting.has(id)) return 0;
      visiting.add(id);
      const parents = incoming.get(id) ?? [];
      const d = parents.length ? 1 + Math.max(...parents.map(depth)) : 0;
      visiting.delete(id);
      memo.set(id, d);
      return d;
    }
    for (const n of items) depth(n.id);
    return memo;
  }

  function rebuildFlow() {
    const q = query.trim().toLowerCase();
    const visible = graph.nodes.filter((n) => {
      if (!q) return true;
      return [n.title, n.projectName, n.project, n.status, ...(n.labels ?? [])]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
        .includes(q);
    });
    const ids = new Set(visible.map((n) => n.id));
    const links = graph.edges.filter((e) => ids.has(e.source) && ids.has(e.target));
    const depths = depthMap(visible, links);
    const rows = new Map();

    nodes = visible.map((n) => {
      const depth = depths.get(n.id) ?? 0;
      const row = rows.get(depth) ?? 0;
      rows.set(depth, row + 1);
      return {
        id: n.id,
        position: { x: depth * COL_X, y: row * ROW_Y },
        data: {
          label: `${n.kind === 'epic' ? '◈' : '●'} ${n.title}`,
          portfolio: n,
        },
        class: `portfolio-node ${n.kind} ${n.state === 'closed' ? 'closed' : 'open'}`,
        draggable: true,
        selectable: true,
        width: NODE_W,
      };
    });

    edges = links.map((e) => ({
      id: e.id,
      source: e.source,
      target: e.target,
      type: e.kind === 'dependency' ? 'smoothstep' : 'default',
      animated: e.kind === 'dependency',
      class: `portfolio-edge ${e.kind}`,
    }));
  }

  async function loadGraph() {
    const [graphRes, portfolioRes] = await Promise.all([
      apiFetch('/api/v1/graph'),
      apiFetch('/api/v1/portfolio'),
    ]);
    if (!graphRes.ok) throw new Error(`graph: HTTP ${graphRes.status}`);
    if (!portfolioRes.ok) throw new Error(`portfolio: HTTP ${portfolioRes.status}`);
    graph = await graphRes.json();
    const portfolio = await portfolioRes.json();
    counts = portfolio.counts;
    rebuildFlow();
    status = 'connected';
  }

  async function loadMilestones() {
    const response = await apiFetch('/api/v1/milestones-view');
    if (!response.ok) throw new Error(`milestones: HTTP ${response.status}`);
    const payload = await response.json();
    milestones = payload.milestones ?? [];
  }

  async function switchView(view) {
    currentView = view;
    closeDrawer();
    if (view === 'milestones') {
      await loadMilestones();
    }
  }

  function visibleMilestones() {
    const q = query.trim().toLowerCase();
    if (!q) return milestones;
    return milestones.filter((milestone) =>
      [milestone.title, milestone.state, milestone.startDate, milestone.dueDate]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
        .includes(q)
    );
  }

  function milestoneDateLabel(milestone) {
    if (milestone.startDate && milestone.dueDate) return `${milestone.startDate} → ${milestone.dueDate}`;
    if (milestone.dueDate) return `Due ${milestone.dueDate}`;
    if (milestone.startDate) return `Starts ${milestone.startDate}`;
    return 'No dates';
  }

  async function selectMilestone(milestone) {
    panel = 'milestone';
    selected = null;
    selectedMilestone = null;
    panelError = '';
    try {
      const response = await apiFetch(`/api/v1/milestones/${encodeURIComponent(milestone.id)}/view`);
      if (!response.ok) throw new Error(`milestone detail HTTP ${response.status}`);
      selectedMilestone = await response.json();
    } catch (error) {
      panelError = error.message;
    }
  }

  async function openMilestoneItem(item) {
    const node = graph.nodes.find((candidate) => candidate.id === item.id);
    if (!node) {
      panelError = `Graph node ${item.id} is not available`;
      return;
    }
    await selectNode({ node });
  }

  async function selectNode(payload) {
    const flowNode = payload?.node ?? payload?.detail?.node ?? payload;
    const graphNode = graph.nodes.find((n) => n.id === flowNode?.id);
    if (!graphNode) return;

    panel = 'node';
    selected = graphNode;
    selectedLoading = true;
    selectedError = '';

    try {
      const collection = graphNode.kind === 'epic' ? 'epics' : 'issues';
      const response = await apiFetch(`/api/v1/${collection}/${encodeURIComponent(graphNode.id)}`);
      if (!response.ok) throw new Error(`detail HTTP ${response.status}`);
      const full = await response.json();

      selected = {
        ...graphNode,
        ...full,
        projectName: graphNode.projectName || full.project,
        url: full.remote?.url || graphNode.url || '',
      };
    } catch (error) {
      selectedError = error.message;
    } finally {
      selectedLoading = false;
    }
  }

  function actionSymbol(action) {
    return ({ create: '+', update: '↑', pull: '↓', conflict: '!', blocked: '×', close: '−', noop: '=' })[action] ?? '·';
  }

  async function showSyncPlan() {
    panel = 'sync';
    selected = null;
    syncPlan = null;
    panelError = '';
    try {
      const response = await apiFetch('/api/v1/sync/plan', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      if (!response.ok) throw new Error(`sync plan HTTP ${response.status}: ${await response.text()}`);
      syncPlan = await response.json();
    } catch (error) {
      panelError = error.message;
    }
  }

  async function applySync() {
    if (!syncPlan) return;
    panelError = '';
    try {
      const response = await apiFetch('/api/v1/sync/apply', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'If-Match': `"${syncPlan.revision}"`,
        },
        body: JSON.stringify({ conflictPolicy: 'fail' }),
      });
      if (!response.ok) throw new Error(`sync apply HTTP ${response.status}: ${await response.text()}`);
      activeOperation = await response.json();
      panel = 'operation';
      pollOperation(activeOperation.id);
    } catch (error) {
      panelError = error.message;
    }
  }

  async function showOperations() {
    panel = 'operations';
    selected = null;
    panelError = '';
    try {
      const response = await apiFetch('/api/v1/operations');
      if (!response.ok) throw new Error(`operations HTTP ${response.status}`);
      operations = await response.json();
    } catch (error) {
      panelError = error.message;
    }
  }

  async function showOperation(id) {
    panel = 'operation';
    selected = null;
    panelError = '';
    await pollOperation(id);
  }

  async function pollOperation(id) {
    try {
      const response = await apiFetch(`/api/v1/operations/${encodeURIComponent(id)}`);
      if (!response.ok) throw new Error(`operation HTTP ${response.status}`);
      activeOperation = await response.json();
      if (activeOperation.status === 'queued' || activeOperation.status === 'running') {
        setTimeout(() => pollOperation(id), 700);
      }
    } catch (error) {
      panelError = error.message;
    }
  }

  function closeDrawer() {
    selected = null;
    selectedMilestone = null;
    panel = 'node';
    syncPlan = null;
    activeOperation = null;
    panelError = '';
  }

  function openRemote() {
    const url = selected?.remote?.url || selected?.url;
    if (url) window.open(url, '_blank', 'noopener,noreferrer');
  }

  $effect(() => {
    query;
    graph;
    rebuildFlow();
  });

  $effect(() => {
    loadGraph().catch((error) => {
      status = 'error';
      lastEvent = error.message;
    });

    const controller = new AbortController();

    async function streamEvents() {
      while (!controller.signal.aborted) {
        try {
          const response = await apiFetch('/api/v1/events', { signal: controller.signal });
          if (!response.ok || !response.body) throw new Error(`events HTTP ${response.status}`);
          status = 'connected';

          const reader = response.body.getReader();
          const decoder = new TextDecoder();
          let buffer = '';
          while (!controller.signal.aborted) {
            const { value, done } = await reader.read();
            if (done) break;
            buffer += decoder.decode(value, { stream: true });
            let boundary;
            while ((boundary = buffer.indexOf('\n\n')) >= 0) {
              const block = buffer.slice(0, boundary);
              buffer = buffer.slice(boundary + 2);
              let type = 'message';
              let data = '';
              for (const line of block.split('\n')) {
                if (line.startsWith('event:')) type = line.slice(6).trim();
                if (line.startsWith('data:')) data += line.slice(5).trim();
              }
              if (!data) continue;
              const event = JSON.parse(data);
              if (type === 'portfolio.ready') {
                lastEvent = `ready r${event.revision}`;
              } else if (type === 'portfolio.changed') {
                lastEvent = `changed r${event.revision}`;
                await loadGraph();
                if (currentView === 'milestones') await loadMilestones();
              } else if (type === 'portfolio.reload_failed') {
                status = 'error';
                lastEvent = event?.data?.error ?? 'reload failed';
              }
            }
          }
        } catch (error) {
          if (controller.signal.aborted) return;
          status = 'reconnecting';
          lastEvent = error.message;
        }
        await new Promise((resolve) => setTimeout(resolve, 1200));
      }
    }

    streamEvents();
    return () => controller.abort();
  });
</script>

<div class="shell">
  <header class="topbar">
    <div class="brand">
      <span class="logo">P</span>
      <div>
        <h1>Portfolio</h1>
        <p>Markdown workspace · revision {graph.revision}</p>
      </div>
    </div>

    <div class="metrics">
      <span><strong>{counts.epics}</strong> epics</span>
      <span><strong>{counts.issues}</strong> issues</span>
      <span><strong>{counts.milestones}</strong> milestones</span>
      <span><strong>{counts.projects}</strong> projects</span>
    </div>

    <div class="connection {status}">
      <span class="dot"></span>
      {status}
    </div>
  </header>

  <div class="toolbar">
    <div class="view-tabs">
      <button class:active={currentView === 'portfolio'} onclick={() => switchView('portfolio')}>Portfolio</button>
      <button class:active={currentView === 'milestones'} onclick={() => switchView('milestones')}>Milestones</button>
    </div>
    <label class="search">
      <span>⌕</span>
      <input
        bind:value={query}
        placeholder={currentView === 'milestones'
          ? 'Filter milestones by title, state or date…'
          : 'Filter title, project, status or label…'}
      />
      {#if query}<button onclick={() => (query = '')}>×</button>{/if}
    </label>
    <button class="toolbar-action" onclick={showSyncPlan}>Sync plan</button>
    <button class="toolbar-action" onclick={showOperations}>Operations</button>
    <span class="event">{lastEvent}</span>
  </div>

  <main class="workspace">
    {#if currentView === 'portfolio'}
      <section class="flow">
        <SvelteFlow
          bind:nodes
          bind:edges
          fitView
          colorMode="dark"
          nodesConnectable={false}
          nodeClickDistance={8}
          nodeDragThreshold={4}
          onnodeclick={selectNode}
        >
          <Controls />
          <MiniMap />
          <Background variant={BackgroundVariant.Dots} gap={18} size={1} />
        </SvelteFlow>
      </section>
    {:else}
      <section class="milestones-view">
        <div class="milestone-grid">
          {#each visibleMilestones() as milestone}
            <button class="milestone-card {milestone.state?.toLowerCase() ?? ''}" onclick={() => selectMilestone(milestone)}>
              <div class="milestone-card-head">
                <span class="milestone-state">{milestone.state || 'open'}</span>
                <span class="milestone-progress-value">{milestone.progress || 0}%</span>
              </div>
              <h3>{milestone.title}</h3>
              <div class="milestone-dates">{milestoneDateLabel(milestone)}</div>
              <div class="milestone-progress">
                <i style:width={`${Math.max(0, Math.min(100, milestone.progress || 0))}%`}></i>
              </div>
              <div class="milestone-stats">
                <span><b>{milestone.totalItems || 0}</b> items</span>
                <span><b>{milestone.openItems || 0}</b> open</span>
                <span><b>{milestone.closedItems || 0}</b> closed</span>
              </div>
              <div class="milestone-kinds">
                <span>◈ {milestone.epics || 0} epics</span>
                <span>● {milestone.issues || 0} issues</span>
              </div>
            </button>
          {:else}
            <div class="milestone-empty">No milestones match this view.</div>
          {/each}
        </div>
      </section>
    {/if}

    <aside class:open={selected !== null || panel !== 'node'} class="drawer">
      {#if selected || panel !== 'node'}
        <button class="close" onclick={closeDrawer}>×</button>
      {/if}

      {#if panel === 'node' && selected}
        <div class="kind">{selected.kind}</div>
        <h2>{selected.title}</h2>

        <dl>
          <div><dt>State</dt><dd>{selected.state}</dd></div>
          {#if selected.status}<div><dt>Status</dt><dd>{selected.status}</dd></div>{/if}
          {#if selected.projectName || selected.project}
            <div><dt>Project</dt><dd>{selected.projectName || selected.project}</dd></div>
          {/if}
          {#if selected.parent}<div><dt>Parent</dt><dd>{selected.parent}</dd></div>{/if}
          {#if selected.milestone}<div><dt>Milestone</dt><dd>{selected.milestone}</dd></div>{/if}
          {#if selected.remote?.reference}<div><dt>GitLab</dt><dd>{selected.remote.reference}</dd></div>{/if}
        </dl>

        {#if selected.labels?.length}
          <h3>Labels</h3>
          <div class="chips">{#each selected.labels as label}<span>{label}</span>{/each}</div>
        {/if}

        {#if selected.assignees?.length}
          <h3>Assignees</h3>
          <div class="chips">{#each selected.assignees as assignee}<span>{assignee}</span>{/each}</div>
        {/if}

        {#if selected.dependsOn?.length}
          <h3>Depends on</h3>
          <div class="chips">{#each selected.dependsOn as dependency}<span>{dependency}</span>{/each}</div>
        {/if}

        <h3>
          Content
          {#if selected.contentSource}<span class="content-source">{selected.contentSource}</span>{/if}
        </h3>
        {#if selectedLoading}
          <div class="description loading">Loading content…</div>
        {:else if selected.content || selected.description}
          <div class="description markdown-body">{@html renderMarkdown(selected.content || selected.description)}</div>
        {:else}
          <div class="description empty">No content available.</div>
        {/if}
        {#if selectedError}
          <div class="content-warning">Detail endpoint: {selectedError}</div>
        {/if}
        {#if selected.contentError}
          <div class="content-warning">{selected.contentError}</div>
        {/if}

        {#if selected.remote?.url || selected.url}
          <button class="remote" onclick={openRemote}>Open in GitLab ↗</button>
        {/if}

      {:else if panel === 'milestone'}
        <div class="kind">milestone</div>
        {#if panelError}
          <h2>Milestone</h2>
          <div class="description error">{panelError}</div>
        {:else if !selectedMilestone}
          <h2>Loading…</h2>
          <div class="description loading">Loading milestone details…</div>
        {:else}
          <h2>{selectedMilestone.title}</h2>
          <dl>
            <div><dt>State</dt><dd>{selectedMilestone.state}</dd></div>
            {#if selectedMilestone.startDate}<div><dt>Start</dt><dd>{selectedMilestone.startDate}</dd></div>{/if}
            {#if selectedMilestone.dueDate}<div><dt>Due</dt><dd>{selectedMilestone.dueDate}</dd></div>{/if}
            <div><dt>Progress</dt><dd>{selectedMilestone.progress}% · {selectedMilestone.closedItems}/{selectedMilestone.totalItems} closed</dd></div>
            <div><dt>Work items</dt><dd>{selectedMilestone.epics} epics · {selectedMilestone.issues} issues</dd></div>
          </dl>

          <div class="milestone-progress detail-progress">
            <i style:width={`${Math.max(0, Math.min(100, selectedMilestone.progress || 0))}%`}></i>
          </div>

          {#if selectedMilestone.description}
            <h3>Description</h3>
            <div class="description markdown-body">{@html renderMarkdown(selectedMilestone.description)}</div>
          {/if}

          <h3>Work items</h3>
          {#if selectedMilestone.items?.length}
            <div class="milestone-item-list">
              {#each selectedMilestone.items as item}
                <button class="milestone-item" onclick={() => openMilestoneItem(item)}>
                  <span class="milestone-item-kind">{item.kind === 'epic' ? '◈' : '●'}</span>
                  <span class="milestone-item-main">
                    <b>{item.title}</b>
                    <small>{[item.project, item.status || item.state].filter(Boolean).join(' · ')}</small>
                  </span>
                  <span class="milestone-item-state {item.state?.toLowerCase() ?? ''}">{item.state}</span>
                </button>
              {/each}
            </div>
          {:else}
            <div class="description empty">No work items attached.</div>
          {/if}

          {#if selectedMilestone.remote?.url}
            <button class="remote" onclick={() => window.open(selectedMilestone.remote.url, '_blank', 'noopener,noreferrer')}>Open in GitLab ↗</button>
          {/if}
        {/if}

      {:else if panel === 'sync'}
        <div class="kind">sync</div>
        <h2>GitLab sync plan</h2>
        {#if panelError}
          <div class="description error">{panelError}</div>
        {:else if !syncPlan}
          <div class="description loading">Calculating three-way diff…</div>
        {:else}
          {@const changes = [...(syncPlan.milestones ?? []), ...(syncPlan.plan?.changes ?? [])].filter((change) => change.action !== 'noop')}
          <div class="sync-summary">{changes.length} change(s) · revision {syncPlan.revision}</div>
          <div class="sync-list">
            {#each changes as change}
              <div class="sync-change {change.action}">
                <span class="sync-symbol">{actionSymbol(change.action)}</span>
                <div>
                  <b>{change.title}</b>
                  <small>{change.kind} · {change.action}{change.fields?.length ? ` · ${change.fields.join(', ')}` : ''}</small>
                </div>
              </div>
            {/each}
          </div>
          {#if changes.length}
            <button class="remote" onclick={applySync}>Apply plan</button>
          {:else}
            <div class="description empty">No changes.</div>
          {/if}
        {/if}

      {:else if panel === 'operations'}
        <div class="kind">operations</div>
        <h2>Recent operations</h2>
        {#if panelError}
          <div class="description error">{panelError}</div>
        {:else if operations.length === 0}
          <div class="description empty">No operations yet.</div>
        {:else}
          <div class="operation-list">
            {#each operations as op}
              <button class="operation-row" onclick={() => showOperation(op.id)}>
                <b>{op.kind}</b>
                <small>{op.status} · {op.progress}/{op.total || '—'}</small>
              </button>
            {/each}
          </div>
        {/if}

      {:else if panel === 'operation'}
        <div class="kind">{activeOperation?.status ?? 'operation'}</div>
        <h2>{activeOperation?.kind ?? 'Operation'}</h2>
        {#if panelError}
          <div class="description error">{panelError}</div>
        {:else if !activeOperation}
          <div class="description loading">Loading…</div>
        {:else}
          <dl>
            <div><dt>ID</dt><dd>{activeOperation.id}</dd></div>
            <div><dt>Progress</dt><dd>{activeOperation.progress}/{activeOperation.total || '—'}</dd></div>
          </dl>
          {#if activeOperation.message}<div class="description">{activeOperation.message}</div>{/if}
          {#if activeOperation.error}<div class="description error">{activeOperation.error}</div>{/if}
          {#if activeOperation.result}
            <pre class="operation-result">{JSON.stringify(activeOperation.result, null, 2)}</pre>
          {/if}
        {/if}
      {/if}
    </aside>
  </main>
</div>

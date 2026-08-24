<script>
  import {
    SvelteFlow,
    Controls,
    MiniMap,
    Background,
    BackgroundVariant,
  } from '@xyflow/svelte';
  import '@xyflow/svelte/dist/style.css';

  let nodes = $state.raw([]);
  let edges = $state.raw([]);
  let graph = $state.raw({ revision: 0, nodes: [], edges: [] });
  let selected = $state(null);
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

  function selectNode(payload) {
    const node = payload?.node;
    if (!node) return;
    selected = graph.nodes.find((n) => n.id === node.id) ?? null;
  }

  function openRemote() {
    if (selected?.url) window.open(selected.url, '_blank', 'noopener,noreferrer');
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
      <span><strong>{counts.projects}</strong> projects</span>
    </div>

    <div class="connection {status}">
      <span class="dot"></span>
      {status}
    </div>
  </header>

  <div class="toolbar">
    <label class="search">
      <span>⌕</span>
      <input bind:value={query} placeholder="Filter title, project, status or label…" />
      {#if query}<button onclick={() => (query = '')}>×</button>{/if}
    </label>
    <span class="event">{lastEvent}</span>
  </div>

  <main class="workspace">
    <section class="flow">
      <SvelteFlow
        bind:nodes
        bind:edges
        fitView
        colorMode="dark"
        nodesConnectable={false}
        onnodeclick={selectNode}
      >
        <Controls />
        <MiniMap />
        <Background variant={BackgroundVariant.Dots} gap={18} size={1} />
      </SvelteFlow>
    </section>

    <aside class:open={selected !== null} class="drawer">
      {#if selected}
        <button class="close" onclick={() => (selected = null)}>×</button>
        <div class="kind">{selected.kind}</div>
        <h2>{selected.title}</h2>

        <dl>
          <div><dt>State</dt><dd>{selected.state}</dd></div>
          {#if selected.status}<div><dt>Status</dt><dd>{selected.status}</dd></div>{/if}
          {#if selected.projectName}<div><dt>Project</dt><dd>{selected.projectName}</dd></div>{/if}
          {#if selected.milestone}<div><dt>Milestone</dt><dd>{selected.milestone}</dd></div>{/if}
        </dl>

        {#if selected.labels?.length}
          <div class="chips">
            {#each selected.labels as label}<span>{label}</span>{/each}
          </div>
        {/if}

        {#if selected.description}
          <div class="description">{selected.description}</div>
        {/if}

        {#if selected.url}
          <button class="remote" onclick={openRemote}>Open in GitLab ↗</button>
        {/if}
      {/if}
    </aside>
  </main>
</div>

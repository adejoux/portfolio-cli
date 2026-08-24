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
  let portfolioData = $state.raw({ remote: '', projects: [], epics: [], issues: [], milestones: [], counts: {} });
  let milestones = $state.raw([]);
  let currentView = $state('portfolio');
  let tableFilters = $state({
    project: '',
    status: '',
    state: '',
    milestone: '',
    label: '',
    assignee: '',
    sort: 'updatedAt',
    direction: 'desc',
  });
  let selectedMilestone = $state(null);
  let selected = $state(null);
  let selectedLoading = $state(false);
  let selectedError = $state('');
  let detailRevision = $state(0);
  let editorPreview = $state(false);
  let editDraft = $state({});
  let createKind = $state('issue');
  let createDraft = $state({});
  let remoteOptions = $state.raw([]);
  let importKind = $state('issues');
  let importRemote = $state('');
  let importItems = $state.raw([]);
  let importSelected = $state.raw([]);
  let importSearch = $state('');
  let importCursor = $state('');
  let importHasNextPage = $state(false);
  let importLoading = $state(false);
  let importError = $state('');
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
    portfolioData = portfolio;
    counts = portfolio.counts;
    rebuildFlow();
    status = 'connected';
  }

  function tableItems() {
    return currentView === 'issues'
      ? (portfolioData.issues ?? [])
      : (portfolioData.epics ?? []);
  }

  function projectName(projectID) {
    return (portfolioData.projects ?? []).find((project) => project.id === projectID)?.name || projectID || '';
  }

  function milestoneName(ref) {
    if (!ref) return '';
    const normalized = String(ref).trim().toLowerCase();
    const milestone = (portfolioData.milestones ?? []).find((candidate) =>
      [candidate.id, candidate.slug, candidate.title]
        .filter(Boolean)
        .some((value) => String(value).trim().toLowerCase() === normalized)
    );
    return milestone?.title || ref;
  }

  function uniqueTableValues(items, getter) {
    const values = new Set();
    for (const item of items) {
      const raw = getter(item);
      for (const value of Array.isArray(raw) ? raw : [raw]) {
        const normalized = String(value || '').trim();
        if (normalized) values.add(normalized);
      }
    }
    return [...values].sort((a, b) => a.localeCompare(b, undefined, {sensitivity: 'base'}));
  }

  function tableFilterOptions() {
    const items = tableItems();
    return {
      projects: (portfolioData.projects ?? []).slice().sort((a, b) => a.name.localeCompare(b.name)),
      statuses: uniqueTableValues(items, (item) => item.status),
      states: uniqueTableValues(items, (item) => item.state),
      milestones: uniqueTableValues(items, (item) => item.milestone),
      labels: uniqueTableValues(items, (item) => item.labels ?? []),
      assignees: uniqueTableValues(items, (item) => item.assignees ?? []),
    };
  }

  function matchesTableFilters(item) {
    const q = query.trim().toLowerCase();
    if (q) {
      const haystack = [
        item.title,
        item.project,
        projectName(item.project),
        item.status,
        item.state,
        item.milestone,
        milestoneName(item.milestone),
        ...(item.labels ?? []),
        ...(item.assignees ?? []),
      ].filter(Boolean).join(' ').toLowerCase();
      if (!haystack.includes(q)) return false;
    }

    if (currentView === 'issues') {
      if (tableFilters.project && item.project !== tableFilters.project) return false;
      if (tableFilters.status && item.status !== tableFilters.status) return false;
    }
    if (tableFilters.state && item.state !== tableFilters.state) return false;
    if (tableFilters.milestone && item.milestone !== tableFilters.milestone) return false;
    if (tableFilters.label && !(item.labels ?? []).includes(tableFilters.label)) return false;
    if (tableFilters.assignee && !(item.assignees ?? []).includes(tableFilters.assignee)) return false;
    return true;
  }

  function tableSortValue(item, key) {
    switch (key) {
      case 'project': return projectName(item.project);
      case 'milestone': return milestoneName(item.milestone);
      case 'labels': return (item.labels ?? []).join(', ');
      case 'assignees': return (item.assignees ?? []).join(', ');
      case 'updatedAt': return item.updatedAt ?? '';
      default: return item[key] ?? '';
    }
  }

  function visibleTableItems() {
    const direction = tableFilters.direction === 'asc' ? 1 : -1;
    return tableItems()
      .filter(matchesTableFilters)
      .slice()
      .sort((a, b) => {
        const av = String(tableSortValue(a, tableFilters.sort)).toLowerCase();
        const bv = String(tableSortValue(b, tableFilters.sort)).toLowerCase();
        const compare = av.localeCompare(bv, undefined, {numeric: true, sensitivity: 'base'});
        if (compare !== 0) return compare * direction;
        return String(a.title || '').localeCompare(String(b.title || '')) * direction;
      });
  }

  function activeTableFilterCount() {
    return ['project', 'status', 'state', 'milestone', 'label', 'assignee']
      .filter((key) => {
        if (currentView === 'epics' && (key === 'project' || key === 'status')) return false;
        return !!tableFilters[key];
      }).length;
  }

  function clearTableFilters() {
    tableFilters.project = '';
    tableFilters.status = '';
    tableFilters.state = '';
    tableFilters.milestone = '';
    tableFilters.label = '';
    tableFilters.assignee = '';
  }

  function toggleTableSort(key) {
    if (tableFilters.sort === key) {
      tableFilters.direction = tableFilters.direction === 'asc' ? 'desc' : 'asc';
    } else {
      tableFilters.sort = key;
      tableFilters.direction = key === 'updatedAt' ? 'desc' : 'asc';
    }
  }

  function sortIndicator(key) {
    if (tableFilters.sort !== key) return '';
    return tableFilters.direction === 'asc' ? ' ↑' : ' ↓';
  }

  async function openTableItem(item) {
    const node = graph.nodes.find((candidate) => candidate.id === item.id);
    if (!node) {
      panelError = `Graph node ${item.id} is not available`;
      return;
    }
    await selectNode({node});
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
    detailRevision = graph.revision;
    selectedLoading = true;
    selectedError = '';

    try {
      const collection = graphNode.kind === 'epic' ? 'epics' : 'issues';
      const response = await apiFetch(`/api/v1/${collection}/${encodeURIComponent(graphNode.id)}`);
      if (!response.ok) throw new Error(`detail HTTP ${response.status}`);
      const full = await response.json();
      detailRevision = responseRevision(response) || graph.revision;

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

  function responseRevision(response) {
    const raw = response.headers.get('X-Portfolio-Revision') || response.headers.get('ETag') || '';
    const parsed = Number(raw.replace(/^W\//, '').replaceAll('"', '').trim());
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
  }

  function splitList(value = '') {
    return String(value).split(/[\n,]/).map((entry) => entry.trim()).filter(Boolean);
  }

  function selectedReference(items, value) {
    const normalized = String(value || '').trim().toLowerCase();
    return items.find((item) =>
      [item.id, item.slug, item.title].filter(Boolean).some((candidate) =>
        String(candidate).trim().toLowerCase() === normalized
      )
    )?.id ?? '';
  }

  function startEdit() {
    if (!selected) return;
    panel = 'edit';
    editorPreview = false;
    panelError = '';
    editDraft = {
      title: selected.title ?? '',
      state: selected.state ?? 'open',
      status: selected.status ?? '',
      project: selected.project ?? '',
      parent: selectedReference(portfolioData.epics ?? [], selected.parent),
      milestone: selectedReference(portfolioData.milestones ?? [], selected.milestone),
      labels: (selected.labels ?? []).join(', '),
      assignees: (selected.assignees ?? []).join(', '),
      dependsOn: (selected.dependsOn ?? []).join(', '),
      description: selected.content ?? selected.description ?? '',
    };
  }

  async function saveEdit() {
    if (!selected) return;
    panelError = '';
    const isIssue = selected.kind === 'issue';
    const body = {
      title: editDraft.title.trim(),
      state: editDraft.state,
      parent: editDraft.parent,
      milestone: editDraft.milestone,
      labels: splitList(editDraft.labels),
      assignees: splitList(editDraft.assignees),
      dependsOn: splitList(editDraft.dependsOn),
      description: editDraft.description,
    };
    if (isIssue) {
      body.project = editDraft.project;
      body.status = editDraft.status.trim();
    }
    try {
      const response = await apiFetch(`/api/v1/${isIssue ? 'issues' : 'epics'}/${encodeURIComponent(selected.id)}`, {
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
          throw new Error(`Concurrent modification detected. Current revision: ${problem.currentRevision ?? responseRevision(response) ?? '?'}.`);
        }
        throw new Error(problem.detail || `save HTTP ${response.status}`);
      }
      const updated = await response.json();
      detailRevision = responseRevision(response) || detailRevision;
      await loadGraph();
      const graphNode = graph.nodes.find((candidate) => candidate.id === updated.id) ?? updated;
      selected = {
        ...graphNode,
        ...updated,
        projectName: graphNode.projectName || updated.project,
      };
      panel = 'node';
      editorPreview = false;
      lastEvent = `saved ${updated.kind} · r${detailRevision || graph.revision}`;
    } catch (error) {
      panelError = error.message;
    }
  }

  function showCreate(kind = 'issue') {
    selected = null;
    panel = 'create';
    createKind = kind;
    editorPreview = false;
    panelError = '';
    createDraft = {
      title: '',
      project: '',
      status: 'To do',
      parent: '',
      milestone: '',
      labels: '',
      assignees: '',
      dependsOn: '',
      description: '',
    };
  }

  async function submitCreate() {
    panelError = '';
    const isIssue = createKind === 'issue';
    const body = {
      title: createDraft.title.trim(),
      parent: createDraft.parent,
      milestone: createDraft.milestone,
      labels: splitList(createDraft.labels),
      assignees: splitList(createDraft.assignees),
      dependsOn: splitList(createDraft.dependsOn),
      description: createDraft.description,
    };
    if (isIssue) {
      body.project = createDraft.project;
      body.status = createDraft.status.trim();
    }
    try {
      const response = await apiFetch(`/api/v1/${isIssue ? 'issues' : 'epics'}`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'If-Match': `"${graph.revision}"`,
        },
        body: JSON.stringify(body),
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        if (response.status === 409) {
          throw new Error(`Portfolio changed while creating. Current revision: ${problem.currentRevision ?? '?'}.`);
        }
        throw new Error(problem.detail || `create HTTP ${response.status}`);
      }
      const created = await response.json();
      detailRevision = responseRevision(response) || graph.revision;
      await loadGraph();
      currentView = 'portfolio';
      const node = graph.nodes.find((candidate) => candidate.id === created.id) ?? created;
      selected = {...node, ...created, projectName: node.projectName || created.project};
      panel = 'node';
      lastEvent = `created ${created.kind} · r${detailRevision || graph.revision}`;
    } catch (error) {
      panelError = error.message;
    }
  }

  async function loadRemotes() {
    if (remoteOptions.length) return;
    const response = await apiFetch('/api/v1/remotes');
    if (!response.ok) throw new Error(`remotes HTTP ${response.status}`);
    remoteOptions = await response.json();
    importRemote =
      remoteOptions.find((remote) => remote.active)?.name ||
      portfolioData.remote ||
      remoteOptions[0]?.name ||
      '';
  }

  function importItemKey(item) {
    return importKind === 'issues'
      ? `${item.projectId || item.projectPath || 'unmapped'}:${item.iid}`
      : `epic:${item.iid}`;
  }

  function importVisibleItems() {
    const query = importSearch.trim().toLowerCase();
    if (!query) return importItems;
    return importItems.filter((item) =>
      [item.title, item.state, item.projectName, item.projectPath, item.iid]
        .filter(Boolean).join(' ').toLowerCase().includes(query)
    );
  }

  function importIsSelected(item) {
    return importSelected.includes(importItemKey(item));
  }

  function toggleImportItem(item) {
    const key = importItemKey(item);
    importSelected = importSelected.includes(key)
      ? importSelected.filter((candidate) => candidate !== key)
      : [...importSelected, key];
  }

  function importAllVisibleSelected() {
    const eligible = importVisibleItems().filter((item) => importKind === 'epics' || item.mapped);
    return eligible.length > 0 && eligible.every(importIsSelected);
  }

  function toggleVisibleImport() {
    const eligible = importVisibleItems().filter((item) => importKind === 'epics' || item.mapped);
    const allSelected = eligible.length > 0 && eligible.every(importIsSelected);
    const next = new Set(importSelected);
    for (const item of eligible) {
      const key = importItemKey(item);
      if (allSelected) next.delete(key);
      else next.add(key);
    }
    importSelected = [...next];
  }

  async function loadRemoteItems(reset = true) {
    if (!importRemote) {
      importError = 'No GitLab remote selected.';
      return;
    }
    if (reset) {
      importItems = [];
      importCursor = '';
      importHasNextPage = false;
    }
    importLoading = true;
    importError = '';
    try {
      const params = new URLSearchParams({limit: '50'});
      if (!reset && importCursor) params.set('after', importCursor);
      const response = await apiFetch(`/api/v1/remotes/${encodeURIComponent(importRemote)}/${importKind}?${params}`);
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        throw new Error(problem.detail || `GitLab browse HTTP ${response.status}`);
      }
      const page = await response.json();
      const existing = new Map(importItems.map((item) => [importItemKey(item), item]));
      for (const item of page.items ?? []) existing.set(importItemKey(item), item);
      importItems = [...existing.values()];
      importCursor = page.endCursor || '';
      importHasNextPage = !!page.hasNextPage;
    } catch (error) {
      importError = error.message;
    } finally {
      importLoading = false;
    }
  }

  async function showImport() {
    selected = null;
    panel = 'import';
    panelError = '';
    importError = '';
    importSelected = [];
    try {
      await loadRemotes();
      await loadRemoteItems(true);
    } catch (error) {
      importError = error.message;
    }
  }

  async function changeImportKind(kind) {
    if (kind === importKind) return;
    importKind = kind;
    importSelected = [];
    await loadRemoteItems(true);
  }

  async function changeImportRemote(remote) {
    importRemote = remote;
    importSelected = [];
    await loadRemoteItems(true);
  }

  async function runSelectedImport() {
    const selectedItems = importItems.filter(importIsSelected);
    if (!selectedItems.length) return;
    importError = '';
    try {
      const isIssues = importKind === 'issues';
      const body = isIssues ? {
        remote: importRemote,
        update: true,
        items: selectedItems.map((item) => ({project: item.projectId, iid: item.iid})),
      } : {
        remote: importRemote,
        update: true,
        withChildren: false,
        items: selectedItems.map((item) => ({iid: item.iid})),
      };
      const response = await apiFetch(`/api/v1/import/${importKind}`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'If-Match': `"${graph.revision}"`,
        },
        body: JSON.stringify(body),
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        if (response.status === 409) throw new Error(`Portfolio changed before import. Current revision: ${problem.currentRevision ?? '?'}.`);
        throw new Error(problem.detail || `import HTTP ${response.status}`);
      }
      const operation = await response.json();
      importSelected = [];
      activeOperation = operation;
      panel = 'operation';
      pollOperation(operation.id);
    } catch (error) {
      importError = error.message;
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
      } else if (activeOperation.status === 'completed') {
        await loadGraph();
        if (currentView === 'milestones') await loadMilestones();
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
    editorPreview = false;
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
      <button class:active={currentView === 'issues'} onclick={() => switchView('issues')}>Issues</button>
      <button class:active={currentView === 'epics'} onclick={() => switchView('epics')}>Epics</button>
      <button class:active={currentView === 'milestones'} onclick={() => switchView('milestones')}>Milestones</button>
    </div>
    <label class="search">
      <span>⌕</span>
      <input
        bind:value={query}
        placeholder={currentView === 'milestones'
          ? 'Filter milestones by title, state or date…'
          : currentView === 'issues'
            ? 'Search issues by title, project, label, assignee…'
            : currentView === 'epics'
              ? 'Search epics by title, milestone, label, assignee…'
              : 'Filter title, project, status or label…'}
      />
      {#if query}<button onclick={() => (query = '')}>×</button>{/if}
    </label>
    <button class="toolbar-action primary-toolbar" onclick={() => showCreate(currentView === 'epics' ? 'epic' : 'issue')}>+ Create</button>
    <button class="toolbar-action" onclick={showImport}>Import GitLab</button>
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
    {:else if currentView === 'issues' || currentView === 'epics'}
      {@const filterOptions = tableFilterOptions()}
      {@const visibleItems = visibleTableItems()}
      <section class="work-items-view">
        <div class="work-items-shell">
          <div class="work-items-header">
            <div>
              <span class="kind">{currentView === 'issues' ? 'issue' : 'epic'} list</span>
              <h2>{currentView === 'issues' ? 'Issues' : 'Epics'}</h2>
              <p>
                {visibleItems.length} of {tableItems().length} shown
                {#if activeTableFilterCount()} · {activeTableFilterCount()} active filter{activeTableFilterCount() > 1 ? 's' : ''}{/if}
              </p>
            </div>
            <button class="secondary-action" onclick={clearTableFilters} disabled={!activeTableFilterCount()}>Clear filters</button>
          </div>

          <div class="work-items-filters">
            {#if currentView === 'issues'}
              <label>Project
                <select bind:value={tableFilters.project}>
                  <option value="">All</option>
                  {#each filterOptions.projects as project}
                    <option value={project.id}>{project.name} ({project.id})</option>
                  {/each}
                </select>
              </label>
              <label>Status
                <select bind:value={tableFilters.status}>
                  <option value="">All</option>
                  {#each filterOptions.statuses as status}
                    <option value={status}>{status}</option>
                  {/each}
                </select>
              </label>
            {/if}
            <label>State
              <select bind:value={tableFilters.state}>
                <option value="">All</option>
                {#each filterOptions.states as state}
                  <option value={state}>{state}</option>
                {/each}
              </select>
            </label>
            <label>Milestone
              <select bind:value={tableFilters.milestone}>
                <option value="">All</option>
                {#each filterOptions.milestones as milestone}
                  <option value={milestone}>{milestoneName(milestone)}</option>
                {/each}
              </select>
            </label>
            <label>Label
              <select bind:value={tableFilters.label}>
                <option value="">All</option>
                {#each filterOptions.labels as label}
                  <option value={label}>{label}</option>
                {/each}
              </select>
            </label>
            <label>Assignee
              <select bind:value={tableFilters.assignee}>
                <option value="">All</option>
                {#each filterOptions.assignees as assignee}
                  <option value={assignee}>{assignee}</option>
                {/each}
              </select>
            </label>
          </div>

          <div class="work-items-table-wrap">
            <table class="work-items-table">
              <thead>
                <tr>
                  <th onclick={() => toggleTableSort('title')}>Title{sortIndicator('title')}</th>
                  {#if currentView === 'issues'}
                    <th onclick={() => toggleTableSort('project')}>Project{sortIndicator('project')}</th>
                    <th onclick={() => toggleTableSort('status')}>Status{sortIndicator('status')}</th>
                  {/if}
                  <th onclick={() => toggleTableSort('state')}>State{sortIndicator('state')}</th>
                  <th onclick={() => toggleTableSort('milestone')}>Milestone{sortIndicator('milestone')}</th>
                  <th onclick={() => toggleTableSort('labels')}>Labels{sortIndicator('labels')}</th>
                  <th onclick={() => toggleTableSort('assignees')}>Assignees{sortIndicator('assignees')}</th>
                  <th onclick={() => toggleTableSort('updatedAt')}>Updated{sortIndicator('updatedAt')}</th>
                </tr>
              </thead>
              <tbody>
                {#each visibleItems as item (item.id)}
                  <tr
                    tabindex="0"
                    onclick={() => openTableItem(item)}
                    onkeydown={(event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault();
                        openTableItem(item);
                      }
                    }}
                  >
                    <td class="wi-title-cell">
                      <span class="wi-kind">{currentView === 'issues' ? '●' : '◈'}</span>
                      <div><b>{item.title}</b><small>{item.id}</small></div>
                    </td>
                    {#if currentView === 'issues'}
                      <td>{projectName(item.project) || '—'}</td>
                      <td><span class="wi-status">{item.status || '—'}</span></td>
                    {/if}
                    <td><span class="wi-state {item.state?.toLowerCase() ?? ''}">{item.state || '—'}</span></td>
                    <td>{milestoneName(item.milestone) || '—'}</td>
                    <td>
                      <div class="wi-labels">
                        {#each (item.labels ?? []).slice(0, 3) as label}<span>{label}</span>{/each}
                        {#if (item.labels ?? []).length > 3}<em>+{item.labels.length - 3}</em>{/if}
                      </div>
                    </td>
                    <td title={(item.assignees ?? []).join(', ')}>{(item.assignees ?? []).join(', ') || '—'}</td>
                    <td>{item.updatedAt?.slice(0, 10) || '—'}</td>
                  </tr>
                {:else}
                  <tr><td class="work-items-empty" colspan={currentView === 'issues' ? 8 : 6}>No {currentView} match the current filters.</td></tr>
                {/each}
              </tbody>
            </table>
          </div>
        </div>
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

        <div class="drawer-actions">
          <button class="secondary-action" onclick={startEdit}>Edit</button>
          {#if selected.remote?.url || selected.url}
            <button class="remote compact" onclick={openRemote}>Open in GitLab ↗</button>
          {/if}
        </div>

      {:else if panel === 'edit' && selected}
        <div class="kind">{selected.kind}</div>
        <h2>Edit {selected.title}</h2>
        <form class="item-form" onsubmit={(event) => { event.preventDefault(); saveEdit(); }}>
          <label>Title<input required bind:value={editDraft.title}></label>
          <div class="form-row">
            <label>State
              <select bind:value={editDraft.state}>
                <option value="open">Open</option>
                <option value="closed">Closed</option>
              </select>
            </label>
            {#if selected.kind === 'issue'}
              <label>Status<input bind:value={editDraft.status} placeholder="To do"></label>
            {/if}
          </div>

          {#if selected.kind === 'issue'}
            <label>Project
              <select bind:value={editDraft.project} required>
                <option value="">Select project…</option>
                {#each portfolioData.projects ?? [] as project}
                  <option value={project.id}>{project.name} ({project.id})</option>
                {/each}
              </select>
            </label>
          {/if}

          <div class="form-row">
            <label>Parent epic
              <select bind:value={editDraft.parent}>
                <option value="">No parent</option>
                {#each (portfolioData.epics ?? []).filter((epic) => epic.id !== selected.id) as epic}
                  <option value={epic.id}>{epic.title}</option>
                {/each}
              </select>
            </label>
            <label>Milestone
              <select bind:value={editDraft.milestone}>
                <option value="">No milestone</option>
                {#each portfolioData.milestones ?? [] as milestone}
                  <option value={milestone.id}>{milestone.title}</option>
                {/each}
              </select>
            </label>
          </div>

          <label>Labels<input bind:value={editDraft.labels} placeholder="backend, oauth"></label>
          <label>Assignees<input bind:value={editDraft.assignees} placeholder="alice, bob"></label>
          <label>Depends on<input bind:value={editDraft.dependsOn} placeholder="iss_xxx, epc_xxx"></label>

          <div class="markdown-editor">
            <div class="editor-head">
              <b>Markdown</b>
              <button type="button" onclick={() => (editorPreview = !editorPreview)}>
                {editorPreview ? 'Edit Markdown' : 'Preview'}
              </button>
            </div>
            {#if editorPreview}
              <div class="markdown-preview markdown-body">{@html renderMarkdown(editDraft.description)}</div>
            {:else}
              <textarea rows="18" bind:value={editDraft.description}></textarea>
            {/if}
          </div>

          {#if panelError}<div class="form-error">{panelError}</div>{/if}
          <div class="drawer-actions">
            <button type="button" class="secondary-action" onclick={() => { panel = 'node'; panelError = ''; editorPreview = false; }}>Cancel</button>
            <button type="submit" class="primary-action">Save</button>
          </div>
        </form>

      {:else if panel === 'create'}
        <div class="kind">create</div>
        <h2>Create work item</h2>
        <div class="kind-tabs">
          <button class:active={createKind === 'issue'} onclick={() => showCreate('issue')}>Issue</button>
          <button class:active={createKind === 'epic'} onclick={() => showCreate('epic')}>Epic</button>
        </div>

        <form class="item-form" onsubmit={(event) => { event.preventDefault(); submitCreate(); }}>
          <label>Title<input required bind:value={createDraft.title} placeholder={createKind === 'issue' ? 'Add OAuth tracing' : 'Authentication roadmap'}></label>

          {#if createKind === 'issue'}
            <div class="form-row">
              <label>Project
                <select bind:value={createDraft.project} required>
                  <option value="">Select project…</option>
                  {#each portfolioData.projects ?? [] as project}
                    <option value={project.id}>{project.name} ({project.id})</option>
                  {/each}
                </select>
              </label>
              <label>Status<input bind:value={createDraft.status}></label>
            </div>
          {/if}

          <div class="form-row">
            <label>Parent epic
              <select bind:value={createDraft.parent}>
                <option value="">No parent</option>
                {#each portfolioData.epics ?? [] as epic}
                  <option value={epic.id}>{epic.title}</option>
                {/each}
              </select>
            </label>
            <label>Milestone
              <select bind:value={createDraft.milestone}>
                <option value="">No milestone</option>
                {#each portfolioData.milestones ?? [] as milestone}
                  <option value={milestone.id}>{milestone.title}</option>
                {/each}
              </select>
            </label>
          </div>

          <label>Labels<input bind:value={createDraft.labels} placeholder="backend, oauth"></label>
          <label>Assignees<input bind:value={createDraft.assignees} placeholder="alice, bob"></label>
          <label>Depends on<input bind:value={createDraft.dependsOn} placeholder="iss_xxx, epc_xxx"></label>

          <div class="markdown-editor">
            <div class="editor-head">
              <b>Markdown</b>
              <button type="button" onclick={() => (editorPreview = !editorPreview)}>
                {editorPreview ? 'Edit Markdown' : 'Preview'}
              </button>
            </div>
            {#if editorPreview}
              <div class="markdown-preview markdown-body">{@html renderMarkdown(createDraft.description)}</div>
            {:else}
              <textarea rows="18" bind:value={createDraft.description} placeholder="Describe the work item…"></textarea>
            {/if}
          </div>

          {#if panelError}<div class="form-error">{panelError}</div>{/if}
          <div class="drawer-actions">
            <button type="button" class="secondary-action" onclick={closeDrawer}>Cancel</button>
            <button type="submit" class="primary-action">Create {createKind}</button>
          </div>
        </form>

      {:else if panel === 'import'}
        <div class="kind">gitlab import</div>
        <h2>Import from GitLab</h2>

        <div class="import-controls">
          <label>Remote
            <select value={importRemote} onchange={(event) => changeImportRemote(event.currentTarget.value)}>
              {#each remoteOptions as remote}
                <option value={remote.name} selected={remote.name === importRemote}>{remote.name}{remote.active ? ' · active' : ''}</option>
              {/each}
            </select>
          </label>
          <div class="kind-tabs">
            <button class:active={importKind === 'issues'} onclick={() => changeImportKind('issues')}>Issues</button>
            <button class:active={importKind === 'epics'} onclick={() => changeImportKind('epics')}>Epics</button>
          </div>
          <label>Filter<input bind:value={importSearch} placeholder="title, project, IID…"></label>
        </div>

        <div class="import-toolbar">
          <button type="button" class="secondary-action" onclick={toggleVisibleImport}>
            {importAllVisibleSelected() ? 'Clear visible' : 'Select visible'}
          </button>
          <span>{importSelected.length} selected</span>
        </div>

        {#if importError}<div class="form-error">{importError}</div>{/if}

        <div class="import-list">
          {#each importVisibleItems() as item (importItemKey(item))}
            {@const disabled = importKind === 'issues' && !item.mapped}
            <label class="import-row" class:disabled={disabled}>
              <input
                type="checkbox"
                disabled={disabled}
                checked={importIsSelected(item)}
                onchange={() => toggleImportItem(item)}
              >
              <span class="import-row-main">
                <b>{item.title}</b>
                <small>
                  {importKind === 'issues'
                    ? [item.projectName || item.projectPath || 'Unmapped project', `#${item.iid}`, item.state].filter(Boolean).join(' · ')
                    : [`&${item.iid}`, item.state].filter(Boolean).join(' · ')}
                </small>
              </span>
              {#if item.imported}<span class="import-badge">imported</span>{/if}
              {#if disabled}<span class="import-badge warning">unmapped</span>{/if}
            </label>
          {:else}
            <div class="description empty">{importLoading ? 'Loading GitLab items…' : 'No items match the current filter.'}</div>
          {/each}
        </div>

        <div class="drawer-actions">
          {#if importHasNextPage}
            <button type="button" class="secondary-action" onclick={() => loadRemoteItems(false)} disabled={importLoading}>Load more</button>
          {/if}
          <button type="button" class="primary-action" onclick={runSelectedImport} disabled={!importSelected.length || importLoading}>
            Import {importSelected.length || ''}
          </button>
        </div>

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

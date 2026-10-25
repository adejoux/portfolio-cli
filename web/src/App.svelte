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
  import FacetCombobox from './FacetCombobox.svelte';
  import LabelFacet from './LabelFacet.svelte';
  import ClickableLabels from './ClickableLabels.svelte';
  import CompletionCombobox from './CompletionCombobox.svelte';
  import Visualizations from './Visualizations.svelte';

  let nodes = $state.raw([]);
  let edges = $state.raw([]);
  let graph = $state.raw({ revision: 0, nodes: [], edges: [] });
  let portfolioData = $state.raw({ remote: '', projects: [], epics: [], issues: [], milestones: [], counts: {} });
  let completions = $state.raw({ projects: [], epics: [], milestones: [], labels: [], users: [], workItems: [], projectPaths: [], statuses: [], issueTemplates: [], epicTemplates: [] });
  let visualizations = $state.raw({ revision: 0, items: [], relations: [], projects: [], milestones: [], dimensions: {} });
  let milestones = $state.raw([]);
  let currentView = $state('portfolio');
  let boardMilestone = $state('');
  let boardStatuses = $state.raw([]);
  let boardStatusError = $state('');
  let boardDraggingIssue = $state('');
  let boardDragOverStatus = $state('');
  let boardDroppedAt = $state(0);
  let tableFilters = $state({
    project: '',
    status: '',
    state: '',
    milestone: '',
    labels: [],
    labelMode: 'any',
    assignee: '',
    sort: 'updatedAt',
    direction: 'desc',
  });
  let portfolioFilters = $state({
    project: '',
    status: '',
    state: '',
    milestone: '',
    labels: [],
    labelMode: 'any',
    assignee: '',
  });
  let selectedMilestone = $state(null);
  let selectedProject = $state(null);
  let projectDraft = $state({});
  let milestoneDraft = $state({});
  let selected = $state(null);
  let selectedLoading = $state(false);
  let selectedError = $state('');
  let detailRevision = $state(0);
  let editorPreview = $state(false);
  let editDraft = $state({});
  let createKind = $state('issue');
  let createDraft = $state({});
  let llmStatus = $state.raw({enabled: false, available: false});
  let llmPrompt = $state('');
  let llmMode = $state('generate');
  let llmBusy = $state(false);
  let llmProposal = $state.raw(null);
  let llmError = $state('');
  let llmUseAgentsContext = $state(true);
  let llmContextProject = $state('');
  let llmContextPreview = $state.raw(null);
  let llmContextBusy = $state(false);
  let llmContextOpen = $state(false);
  let llmContextMetadata = $state.raw([]);
  let llmWarnings = $state.raw([]);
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
  let importIncludeImported = $state(false);
  let importStatusFilter = $state('actionable');
  let importStateFilter = $state('all');
  let importGroupBy = $state('none');
  let importLabelFilter = $state('');
  let importLabelMode = $state('any');
  let importExpanded = $state({});
  let importWithChildren = $state(false);
  let importLastItems = $state.raw([]);
  let importLastKind = $state('');
  let importIssues = $state(true);
  let importRefreshIssues = $state(true);
  let importIncludeClosedIssues = $state(false);
  let panel = $state('node');
  let syncPlan = $state(null);
  let syncOverrides = $state({});
  let syncSource = $state('auto');
  let syncSourceOverrides = $state({});
  let syncDependencyResolutions = $state({});
  let syncExpanded = $state({});
  let operations = $state.raw([]);
  let activeOperation = $state(null);
  let panelError = $state('');
  let query = $state('');
  let status = $state('loading');
  let lastEvent = $state('');
  let counts = $state({ epics: 0, issues: 0, projects: 0, milestones: 0 });
  let apiToken = sessionStorage.getItem('portfolioToken') ?? '';
  let serverInstanceID = $state('');

  function observeServerInstance(response) {
    const id = response?.headers?.get?.('X-Portfolio-Server-ID') ?? '';
    if (!id) return '';
    if (serverInstanceID && id !== serverInstanceID) {
      lastEvent = `server changed ${serverInstanceID} → ${id}`;
    }
    serverInstanceID = id;
    return id;
  }

  async function diagnoseAPI404(path, response) {
    const responseServer = observeServerInstance(response);
    const headers = new Headers();
    if (apiToken) headers.set('Authorization', `Bearer ${apiToken}`);
    try {
      const health = await fetch('/api/v1/health', {headers, cache: 'no-store'});
      const healthServer = observeServerInstance(health);
      if (health.ok) {
        const payload = await health.json().catch(() => ({}));
        const id = healthServer || payload.serverId || 'unknown';
        if (!responseServer) {
          return `404 ${path}: response did not come from the Portfolio API, while health is OK on ${id}. Check proxy/base URL or whether another server is answering this origin.`;
        }
        if (healthServer && responseServer !== healthServer) {
          return `404 ${path}: backend instance changed (${responseServer} → ${healthServer}).`;
        }
        return `404 ${path} from Portfolio server ${id}. The request reached Portfolio but the route did not match.`;
      }
      return `404 ${path}; health probe also returned HTTP ${health.status}${healthServer ? ` from ${healthServer}` : ' without a Portfolio server ID'}.`;
    } catch (error) {
      return `404 ${path}; health probe failed: ${error.message}.`;
    }
  }

  async function apiHTTPError(path, response, label = 'API') {
    if (response.status === 404) return diagnoseAPI404(path, response);
    return `${label} HTTP ${response.status}`;
  }

  async function apiFetch(path, options = {}, retry = true) {
    const headers = new Headers(options.headers ?? {});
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
    const visible = graph.nodes.filter((node) => matchesPortfolioFilters(node));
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
    const [graphRes, portfolioRes, completionRes, visualizationRes] = await Promise.all([
      apiFetch('/api/v1/graph'),
      apiFetch('/api/v1/portfolio'),
      apiFetch('/api/v1/completions'),
      apiFetch('/api/v1/visualizations'),
    ]);
    if (!graphRes.ok) throw new Error(`graph: HTTP ${graphRes.status}`);
    if (!portfolioRes.ok) throw new Error(`portfolio: HTTP ${portfolioRes.status}`);
    if (!completionRes.ok) throw new Error(`completions: HTTP ${completionRes.status}`);
    if (!visualizationRes.ok) throw new Error(`visualizations: HTTP ${visualizationRes.status}`);
    graph = await graphRes.json();
    const portfolio = await portfolioRes.json();
    portfolioData = portfolio;
    completions = await completionRes.json();
    visualizations = await visualizationRes.json();
    counts = portfolio.counts;
    rebuildFlow();
    status = 'connected';
  }

  async function loadLLMStatus() {
    try {
      const response = await apiFetch('/api/v1/llm/status');
      if (response.ok) llmStatus = await response.json();
    } catch (_) {
      llmStatus = {enabled: false, available: false};
    }
  }

  function completionWithout(options, value) {
    if (!value) return options ?? [];
    return (options ?? []).filter((option) => option.value !== value);
  }

  function tableItems() {
    return currentView === 'issues'
      ? (portfolioData.issues ?? [])
      : (portfolioData.epics ?? []);
  }

  function projectDTO(projectID) {
    return (portfolioData.projects ?? []).find((project) => project.id === projectID) ?? null;
  }

  function projectName(projectID) {
    return projectDTO(projectID)?.name || projectID || '';
  }

  function milestoneDTO(ref) {
    if (!ref) return null;
    const normalized = String(ref).trim().toLowerCase();
    return (portfolioData.milestones ?? []).find((candidate) =>
      [candidate.id, candidate.slug, candidate.title]
        .filter(Boolean)
        .some((value) => String(value).trim().toLowerCase() === normalized)
    ) ?? null;
  }

  function milestoneName(ref) {
    if (!ref) return '';
    return milestoneDTO(ref)?.title || ref;
  }

  function milestoneKey(ref) {
    if (!String(ref || '').trim()) return '__none__';
    return milestoneDTO(ref)?.id || String(ref).trim();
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

  function normalizedAssignee(value) {
    if (typeof value === 'string') return { username: value, name: '' };
    return {
      username: String(value?.username ?? '').trim(),
      name: String(value?.name ?? '').trim(),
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
    return (values ?? []).flatMap((value) => {
      const assignee = normalizedAssignee(value);
      return [assignee.username, assignee.name].filter(Boolean);
    });
  }

  function assigneeUsernames(values) {
    return (values ?? []).map(assigneeUsername).filter(Boolean);
  }

  function assigneeDisplayList(values) {
    return (values ?? []).map(assigneeDisplay).filter(Boolean);
  }

  function findAssignee(username) {
    const wanted = String(username ?? '').trim().toLowerCase();
    if (!wanted) return null;
    for (const item of [...(portfolioData.issues ?? []), ...(portfolioData.epics ?? [])]) {
      for (const value of item.assignees ?? []) {
        const assignee = normalizedAssignee(value);
        if (assignee.username.toLowerCase() === wanted) return assignee;
      }
    }
    return null;
  }

  function matchesSearch(item) {
    const needle = query.trim().toLowerCase();
    if (!needle) return true;
    return [
      item.title,
      item.project,
      projectName(item.project),
      item.status,
      item.weight,
      item.state,
      item.milestone,
      milestoneName(item.milestone),
      ...(item.labels ?? []),
      ...assigneeSearchValues(item.assignees),
    ].filter(Boolean).join(' ').toLowerCase().includes(needle);
  }

  function facetMatches(item, facet, value) {
    if (value === '__none__') {
      if (facet === 'milestone') return !String(item.milestone || '').trim();
      if (facet === 'assignee') return !(item.assignees ?? []).length;
    }
    switch (facet) {
      case 'project': return item.project === value;
      case 'status': return item.status === value;
      case 'state': return item.state === value;
      case 'milestone': return milestoneKey(item.milestone) === value;
      case 'assignee': return assigneeUsernames(item.assignees).includes(value);
      case 'labels': return (item.labels ?? []).includes(value);
      default: return true;
    }
  }

  function matchesPortfolioFilters(item, excludeFacet = '') {
    if (!matchesSearch(item)) return false;
    if (excludeFacet !== 'project' && portfolioFilters.project && !facetMatches(item, 'project', portfolioFilters.project)) return false;
    if (excludeFacet !== 'status' && portfolioFilters.status && !facetMatches(item, 'status', portfolioFilters.status)) return false;
    if (excludeFacet !== 'state' && portfolioFilters.state && !facetMatches(item, 'state', portfolioFilters.state)) return false;
    if (excludeFacet !== 'milestone' && portfolioFilters.milestone && !facetMatches(item, 'milestone', portfolioFilters.milestone)) return false;
    if (excludeFacet !== 'assignee' && portfolioFilters.assignee && !facetMatches(item, 'assignee', portfolioFilters.assignee)) return false;
    if (excludeFacet !== 'labels' && portfolioFilters.labels.length) {
      const labels = item.labels ?? [];
      const matches = portfolioFilters.labelMode === 'all'
        ? portfolioFilters.labels.every((label) => labels.includes(label))
        : portfolioFilters.labels.some((label) => labels.includes(label));
      if (!matches) return false;
    }
    return true;
  }

  function portfolioFacetOptions(facet) {
    let base = (graph.nodes ?? []).filter((item) => matchesPortfolioFilters(item, facet));
    if (facet === 'labels' && portfolioFilters.labelMode === 'all' && portfolioFilters.labels.length) {
      base = base.filter((item) =>
        portfolioFilters.labels.every((label) => (item.labels ?? []).includes(label))
      );
    }
    const counts = new Map();
    const add = (rawValue) => {
      const value = String(rawValue || '').trim();
      if (!value) return;
      counts.set(value, (counts.get(value) ?? 0) + 1);
    };
    for (const item of base) {
      if (facet === 'project') add(item.project);
      else if (facet === 'milestone') add(milestoneKey(item.milestone));
      else if (facet === 'assignee') {
        if ((item.assignees ?? []).length) {
          for (const assignee of new Set(assigneeUsernames(item.assignees))) add(assignee);
        } else add('__none__');
      } else if (facet === 'labels') {
        for (const label of new Set(item.labels ?? [])) add(label);
      }
    }
    const selectedValues = facet === 'labels' ? portfolioFilters.labels : [portfolioFilters[facet]].filter(Boolean);
    for (const selected of selectedValues) {
      if (!counts.has(selected)) counts.set(selected, 0);
    }
    return [...counts.entries()]
      .map(([value, count]) => ({
        value,
        label: facetLabel(facet, value),
        meta: facetMeta(facet, value),
        count,
        selected: selectedValues.includes(value),
      }))
      .sort((a, b) => {
        if (a.selected !== b.selected) return a.selected ? -1 : 1;
        if (a.count !== b.count) return b.count - a.count;
        return a.label.localeCompare(b.label, undefined, {sensitivity: 'base'});
      });
  }

  function portfolioSmallFacetOptions(facet) {
    const base = (graph.nodes ?? []).filter((item) => matchesPortfolioFilters(item, facet));
    const values = uniqueTableValues(graph.nodes ?? [], (item) => item[facet]);
    return values
      .map((value) => ({value, count: base.filter((item) => facetMatches(item, facet, value)).length}))
      .filter((option) => option.count > 0 || portfolioFilters[facet] === option.value);
  }

  function activePortfolioFilterCount() {
    return [
      portfolioFilters.project,
      portfolioFilters.status,
      portfolioFilters.state,
      portfolioFilters.milestone,
      portfolioFilters.assignee,
      ...portfolioFilters.labels,
    ].filter(Boolean).length;
  }

  function clearPortfolioFilters() {
    portfolioFilters.project = '';
    portfolioFilters.status = '';
    portfolioFilters.state = '';
    portfolioFilters.milestone = '';
    portfolioFilters.labels = [];
    portfolioFilters.labelMode = 'any';
    portfolioFilters.assignee = '';
  }

  function matchesTableFilters(item, excludeFacet = '') {
    if (!matchesSearch(item)) return false;

    if (currentView === 'issues') {
      if (excludeFacet !== 'project' && tableFilters.project && !facetMatches(item, 'project', tableFilters.project)) return false;
      if (excludeFacet !== 'status' && tableFilters.status && !facetMatches(item, 'status', tableFilters.status)) return false;
    }
    if (excludeFacet !== 'state' && tableFilters.state && !facetMatches(item, 'state', tableFilters.state)) return false;
    if (excludeFacet !== 'milestone' && tableFilters.milestone && !facetMatches(item, 'milestone', tableFilters.milestone)) return false;
    if (excludeFacet !== 'assignee' && tableFilters.assignee && !facetMatches(item, 'assignee', tableFilters.assignee)) return false;
    if (excludeFacet !== 'labels' && tableFilters.labels.length) {
      const labels = item.labels ?? [];
      const matches = tableFilters.labelMode === 'all'
        ? tableFilters.labels.every((label) => labels.includes(label))
        : tableFilters.labels.some((label) => labels.includes(label));
      if (!matches) return false;
    }
    return true;
  }

  function facetLabel(facet, value) {
    if (value === '__none__') return facet === 'milestone' ? 'No milestone' : 'Unassigned';
    if (facet === 'project') return projectName(value);
    if (facet === 'milestone') return milestoneName(value);
    if (facet === 'assignee') return findAssignee(value)?.name || `@${value}`;
    return value;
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

  function facetOptions(facet) {
    let base = tableItems().filter((item) => matchesTableFilters(item, facet));

    // In ALL mode, label counts model the result of adding another required
    // label. In ANY mode, they show every option available with other facets.
    if (facet === 'labels' && tableFilters.labelMode === 'all' && tableFilters.labels.length) {
      base = base.filter((item) =>
        tableFilters.labels.every((label) => (item.labels ?? []).includes(label))
      );
    }

    const counts = new Map();
    const add = (rawValue) => {
      const value = String(rawValue || '').trim();
      if (!value) return;
      counts.set(value, (counts.get(value) ?? 0) + 1);
    };

    for (const item of base) {
      if (facet === 'project') {
        add(item.project);
      } else if (facet === 'milestone') {
        add(milestoneKey(item.milestone));
      } else if (facet === 'assignee') {
        if ((item.assignees ?? []).length) {
          for (const assignee of new Set(assigneeUsernames(item.assignees))) add(assignee);
        } else {
          add('__none__');
        }
      } else if (facet === 'labels') {
        for (const label of new Set(item.labels ?? [])) add(label);
      }
    }

    if (facet === 'labels') {
      for (const selected of tableFilters.labels) {
        if (!counts.has(selected)) counts.set(selected, 0);
      }
    } else if (tableFilters[facet] && !counts.has(tableFilters[facet])) {
      counts.set(tableFilters[facet], 0);
    }

    return [...counts.entries()]
      .map(([value, count]) => ({
        value,
        label: facetLabel(facet, value),
        meta: facetMeta(facet, value),
        count,
        selected: facet === 'labels'
          ? tableFilters.labels.includes(value)
          : tableFilters[facet] === value,
      }))
      .sort((a, b) => {
        if (a.selected !== b.selected) return a.selected ? -1 : 1;
        if (a.count !== b.count) return b.count - a.count;
        return a.label.localeCompare(b.label, undefined, {sensitivity: 'base'});
      });
  }

  function smallFacetOptions(facet) {
    const base = tableItems().filter((item) => matchesTableFilters(item, facet));
    const values = uniqueTableValues(tableItems(), (item) => item[facet]);
    return values
      .map((value) => ({
        value,
        count: base.filter((item) => facetMatches(item, facet, value)).length,
      }))
      .filter((option) => option.count > 0 || tableFilters[facet] === option.value);
  }

  function tableSortValue(item, key) {
    switch (key) {
      case 'project': return projectName(item.project);
      case 'milestone': return milestoneName(item.milestone);
      case 'labels': return (item.labels ?? []).join(', ');
      case 'assignees': return assigneeDisplayList(item.assignees).join(', ');
      case 'weight': return item.weight ?? -1;
      case 'updatedAt': return item.updatedAt ?? '';
      default: return item[key] ?? '';
    }
  }

  function visibleTableItems() {
    const direction = tableFilters.direction === 'asc' ? 1 : -1;
    return tableItems()
      .filter((item) => matchesTableFilters(item))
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
    return [
      currentView === 'issues' ? tableFilters.project : '',
      currentView === 'issues' ? tableFilters.status : '',
      tableFilters.state,
      tableFilters.milestone,
      tableFilters.assignee,
      ...tableFilters.labels,
    ].filter(Boolean).length;
  }

  function clearTableFilters() {
    tableFilters.project = '';
    tableFilters.status = '';
    tableFilters.state = '';
    tableFilters.milestone = '';
    tableFilters.labels = [];
    tableFilters.labelMode = 'any';
    tableFilters.assignee = '';
  }

  function filterTableByLabel(label) {
    tableFilters.labels = [label];
    tableFilters.labelMode = 'any';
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

  async function openVisualizationItem(item) {
    await openTableItem(item);
  }

  const BOARD_FALLBACK_STATUSES = ['To do', 'In progress', 'Done', "Won't do", 'Duplicate'];

  function ensureBoardMilestone() {
    const all = portfolioData.milestones ?? [];
    if (boardMilestone && all.some((milestone) => milestone.id === boardMilestone)) return boardMilestone;
    const active = all.find((milestone) => ['active','open','opened'].includes(String(milestone.state ?? '').toLowerCase()));
    boardMilestone = active?.id ?? all[0]?.id ?? '';
    return boardMilestone;
  }

  function boardSelectedMilestone() {
    const id = ensureBoardMilestone();
    return (portfolioData.milestones ?? []).find((milestone) => milestone.id === id) ?? null;
  }

  function boardEpicName(ref) {
    if (!ref) return '';
    const key = String(ref).trim().toLowerCase();
    const epic = (portfolioData.epics ?? []).find((item) =>
      [item.id, item.slug, item.title].filter(Boolean).some((value) => String(value).trim().toLowerCase() === key)
    );
    return epic?.title ?? ref;
  }

  function boardIssueStatus(issue) {
    return String(issue.status ?? '').trim() || 'To do';
  }

  function boardMilestoneOptions() {
    const issues = portfolioData.issues ?? [];
    return (portfolioData.milestones ?? [])
      .map((milestone) => ({
        value: milestone.id,
        label: milestone.title,
        meta: [milestone.state, milestone.dueDate ? `Due ${milestone.dueDate}` : ''].filter(Boolean).join(' · '),
        count: issues.filter((issue) => milestoneKey(issue.milestone) === milestone.id).length,
      }))
      .sort((a,b) => b.count - a.count || a.label.localeCompare(b.label, undefined, {sensitivity:'base'}));
  }

  function boardIssues() {
    const milestoneID = ensureBoardMilestone();
    if (!milestoneID) return [];
    const needle = query.trim().toLowerCase();
    return (portfolioData.issues ?? []).filter((issue) => {
      if (milestoneKey(issue.milestone) !== milestoneID) return false;
      if (!needle) return true;
      return [
        issue.title,
        projectName(issue.project),
        boardEpicName(issue.parent),
        issue.status,
        issue.state,
        ...(issue.labels ?? []),
        ...assigneeSearchValues(issue.assignees),
      ].filter(Boolean).join(' ').toLowerCase().includes(needle);
    });
  }

  function boardStatusDefinitions() {
    const seen = new Set();
    const out = [];
    const add = (name, category = '') => {
      name = String(name ?? '').trim();
      if (!name) return;
      const key = name.toLowerCase();
      if (seen.has(key)) return;
      seen.add(key);
      out.push({name, category: String(category ?? '')});
    };
    for (const status of boardStatuses) add(status.name, status.category);
    for (const name of BOARD_FALLBACK_STATUSES) add(name);
    return out;
  }

  function boardColumns() {
    const columns = boardStatusDefinitions().map((status) => ({...status, items: []}));
    const index = new Map(columns.map((column, idx) => [column.name.toLowerCase(), idx]));
    for (const issue of boardIssues()) {
      const status = boardIssueStatus(issue);
      let idx = index.get(status.toLowerCase());
      if (idx === undefined) {
        idx = columns.length;
        index.set(status.toLowerCase(), idx);
        columns.push({name: status, category: '', items: []});
      }
      columns[idx].items.push(issue);
    }
    for (const column of columns) {
      column.items.sort((a,b) => String(a.title ?? '').localeCompare(String(b.title ?? ''), undefined, {sensitivity:'base'}));
    }
    return columns;
  }

  function boardTerminalStatus(name, category = '') {
    const normalized = String(name ?? '').trim().toLowerCase();
    const cat = String(category ?? '').trim().toLowerCase();
    return ['done', "won't do", 'duplicate'].includes(normalized) || ['done','closed','canceled','cancelled'].includes(cat);
  }

  function boardProgress() {
    const milestoneID = ensureBoardMilestone();
    const all = (portfolioData.issues ?? []).filter((issue) => milestoneKey(issue.milestone) === milestoneID);
    if (!all.length) return {total: 0, terminal: 0, percent: 0};
    const defs = boardStatusDefinitions();
    let terminal = 0;
    for (const issue of all) {
      const status = boardIssueStatus(issue);
      const def = defs.find((candidate) => candidate.name.toLowerCase() === status.toLowerCase());
      if (String(issue.state ?? '').toLowerCase() === 'closed' || boardTerminalStatus(status, def?.category)) terminal++;
    }
    return {total: all.length, terminal, percent: Math.round(terminal * 100 / all.length)};
  }

  async function loadBoardStatuses(force = false) {
    if (!force && boardStatuses.length) return;
    boardStatusError = '';
    try {
      await loadRemotes();
      const remote = portfolioData.remote || remoteOptions.find((candidate) => candidate.active)?.name || remoteOptions[0]?.name || '';
      if (!remote) throw new Error('No GitLab remote configured; using default statuses.');
      const path = `/api/v1/remotes/${encodeURIComponent(remote)}/statuses`;
      const response = await apiFetch(path);
      if (!response.ok) throw new Error(await apiHTTPError(path, response, 'board statuses'));
      const payload = await response.json();
      boardStatuses = payload.statuses ?? [];
    } catch (error) {
      boardStatuses = [];
      boardStatusError = error.message;
    }
  }

  function startBoardDrag(event, issue) {
    boardDraggingIssue = issue.id;
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', issue.id);
  }

  function finishBoardDrag() {
    boardDraggingIssue = '';
    boardDragOverStatus = '';
  }

  async function dropBoardIssue(event, statusName) {
    event.preventDefault();
    const issueID = event.dataTransfer.getData('text/plain') || boardDraggingIssue;
    boardDragOverStatus = '';
    if (!issueID) return;
    const issue = (portfolioData.issues ?? []).find((candidate) => candidate.id === issueID);
    if (!issue || boardIssueStatus(issue).toLowerCase() === statusName.toLowerCase()) return;

    boardStatusError = '';
    try {
      const path = `/api/v1/issues/${encodeURIComponent(issue.id)}`;
      const response = await apiFetch(path, {
        method: 'PATCH',
        headers: {'Content-Type':'application/json', 'If-Match': `"${graph.revision}"`},
        body: JSON.stringify({status: statusName}),
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        if (response.status === 409) {
          await loadGraph();
          throw new Error(`Portfolio changed while moving the issue. The board was reloaded; retry on revision ${problem.currentRevision ?? graph.revision}.`);
        }
        throw new Error(problem.detail || `move issue HTTP ${response.status}`);
      }
      boardDroppedAt = Date.now();
      await loadGraph();
      lastEvent = `moved ${issue.title} → ${statusName}`;
    } catch (error) {
      boardStatusError = error.message;
    } finally {
      finishBoardDrag();
    }
  }

  async function openBoardIssue(issue) {
    if (Date.now() - boardDroppedAt < 350) return;
    await openTableItem(issue);
  }

  async function loadMilestones() {
    const path = '/api/v1/milestones-view';
    const response = await apiFetch(path);
    if (!response.ok) throw new Error(await apiHTTPError(path, response, 'milestones'));
    const payload = await response.json();
    milestones = payload.milestones ?? [];
  }

  async function switchView(view) {
    currentView = view;
    closeDrawer();
    if (view === 'board') {
      ensureBoardMilestone();
      await loadBoardStatuses();
    } else if (view === 'milestones') {
      await loadMilestones();
    }
  }

  function visibleMilestones() {
    const q = query.trim().toLowerCase();
    if (!q) return milestones;
    return milestones.filter((milestone) =>
      [milestone.title, milestone.state, milestone.startDate, milestone.dueDate]
        .filter(Boolean).join(' ').toLowerCase().includes(q)
    );
  }

  function milestoneDateLabel(milestone) {
    if (milestone.startDate && milestone.dueDate) return `${milestone.startDate} → ${milestone.dueDate}`;
    if (milestone.dueDate) return `Due ${milestone.dueDate}`;
    if (milestone.startDate) return `Starts ${milestone.startDate}`;
    return 'No dates';
  }

  function projectIssueCount(projectID) {
    return (portfolioData.issues ?? []).filter((issue) => issue.project === projectID).length;
  }

  function visibleProjects() {
    const q = query.trim().toLowerCase();
    return (portfolioData.projects ?? [])
      .filter((project) => !q || [
        project.id, project.name, project.remote, project.gitlabPath,
        ...(project.owners ?? []), ...(project.defaultLabels ?? []),
        ...(project.defaultAssignees ?? []),
      ].filter(Boolean).join(' ').toLowerCase().includes(q))
      .slice()
      .sort((a,b) => a.name.localeCompare(b.name, undefined, {sensitivity:'base'}));
  }

  async function selectProject(project) {
    panel = 'project';
    selected = null;
    selectedProject = null;
    panelError = '';
    try {
      const path = `/api/v1/projects/${encodeURIComponent(project.id)}`;
      const response = await apiFetch(path);
      if (!response.ok) throw new Error(await apiHTTPError(path, response, 'project detail'));
      selectedProject = await response.json();
      detailRevision = responseRevision(response) || graph.revision;
    } catch (error) {
      panelError = error.message;
    }
  }

  async function showProjectForm(project = null) {
    panelError = '';
    editorPreview = false;
    if (!remoteOptions.length) {
      try { await loadRemotes(); } catch (_) {}
    }
    selectedProject = project;
    projectDraft = {
      id: project?.id ?? '',
      name: project?.name ?? '',
      remote: project?.remote ?? portfolioData.remote ?? '',
      gitlabPath: project?.gitlabPath ?? '',
      issueTemplate: project?.issueTemplate ?? '',
      workspace: project?.workspace ?? '',
      agentsFile: project?.agentsFile ?? '',
      authoringRef: project?.authoringRef ?? '',
      labels: [...(project?.defaultLabels ?? [])],
      assignees: [...(project?.defaultAssignees ?? [])],
      owners: [...(project?.owners ?? [])],
      description: project?.description ?? '',
    };
    panel = project ? 'project-edit' : 'project-create';
  }

  async function saveProject() {
    const editing = panel === 'project-edit' && selectedProject;
    panelError = '';
    const body = {
      name: projectDraft.name.trim(),
      description: projectDraft.description,
      remote: projectDraft.remote,
      gitlabPath: projectDraft.gitlabPath.trim(),
      issueTemplate: projectDraft.issueTemplate.trim(),
      workspace: projectDraft.workspace.trim(),
      agentsFile: projectDraft.agentsFile.trim(),
      authoringRef: projectDraft.authoringRef.trim(),
      labels: [...(projectDraft.labels ?? [])],
      assignees: [...(projectDraft.assignees ?? [])],
      owners: [...(projectDraft.owners ?? [])],
    };
    if (!editing && projectDraft.id.trim()) body.id = projectDraft.id.trim();

    const path = editing
      ? `/api/v1/projects/${encodeURIComponent(selectedProject.id)}`
      : '/api/v1/projects';
    try {
      const response = await apiFetch(path, {
        method: editing ? 'PATCH' : 'POST',
        headers: {
          'Content-Type': 'application/json',
          'If-Match': `"${editing ? detailRevision : graph.revision}"`,
        },
        body: JSON.stringify(body),
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        throw new Error(problem.detail || `${editing ? 'update' : 'create'} project HTTP ${response.status}`);
      }
      const saved = await response.json();
      await loadGraph();
      currentView = 'projects';
      await selectProject(saved);
    } catch (error) {
      panelError = error.message;
    }
  }

  async function deleteProject(project) {
    if (!window.confirm(`Delete project "${project.name}"? This only succeeds when no issues reference it.`)) return;
    panelError = '';
    try {
      const path = `/api/v1/projects/${encodeURIComponent(project.id)}`;
      const response = await apiFetch(path, {
        method: 'DELETE',
        headers: {'If-Match': `"${detailRevision || graph.revision}"`},
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        throw new Error(problem.detail || `delete project HTTP ${response.status}`);
      }
      await loadGraph();
      currentView = 'projects';
      closeDrawer();
    } catch (error) {
      panelError = error.message;
    }
  }

  async function selectMilestone(milestone) {
    panel = 'milestone';
    selected = null;
    selectedMilestone = null;
    panelError = '';
    try {
      const path = `/api/v1/milestones/${encodeURIComponent(milestone.id)}/view`;
      const response = await apiFetch(path);
      if (!response.ok) throw new Error(await apiHTTPError(path, response, 'milestone detail'));
      selectedMilestone = await response.json();
      detailRevision = responseRevision(response) || graph.revision;
    } catch (error) {
      panelError = error.message;
    }
  }

  function showMilestoneForm(milestone = null) {
    selectedMilestone = milestone;
    milestoneDraft = {
      title: milestone?.title ?? '',
      slug: milestone?.slug ?? '',
      state: milestone?.state === 'closed' ? 'closed' : 'active',
      startDate: milestone?.startDate ?? '',
      dueDate: milestone?.dueDate ?? '',
      description: milestone?.description ?? '',
    };
    editorPreview = false;
    panelError = '';
    panel = milestone ? 'milestone-edit' : 'milestone-create';
  }

  async function saveMilestone() {
    const editing = panel === 'milestone-edit' && selectedMilestone;
    panelError = '';
    const body = {
      title: milestoneDraft.title.trim(),
      slug: milestoneDraft.slug.trim(),
      state: milestoneDraft.state,
      startDate: milestoneDraft.startDate,
      dueDate: milestoneDraft.dueDate,
      description: milestoneDraft.description,
    };
    if (!editing && !body.slug) delete body.slug;

    const path = editing
      ? `/api/v1/milestones/${encodeURIComponent(selectedMilestone.id)}`
      : '/api/v1/milestones';
    try {
      const response = await apiFetch(path, {
        method: editing ? 'PATCH' : 'POST',
        headers: {
          'Content-Type': 'application/json',
          'If-Match': `"${editing ? detailRevision : graph.revision}"`,
        },
        body: JSON.stringify(body),
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        throw new Error(problem.detail || `${editing ? 'update' : 'create'} milestone HTTP ${response.status}`);
      }
      const saved = await response.json();
      await loadGraph();
      await loadMilestones();
      currentView = 'milestones';
      await selectMilestone(saved);
    } catch (error) {
      panelError = error.message;
    }
  }

  async function deleteMilestone(milestone) {
    if (!window.confirm(`Delete milestone "${milestone.title}"? This only succeeds when no work items reference it.`)) return;
    panelError = '';
    try {
      const path = `/api/v1/milestones/${encodeURIComponent(milestone.id)}`;
      const response = await apiFetch(path, {
        method: 'DELETE',
        headers: {'If-Match': `"${detailRevision || graph.revision}"`},
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        throw new Error(problem.detail || `delete milestone HTTP ${response.status}`);
      }
      await loadGraph();
      await loadMilestones();
      currentView = 'milestones';
      closeDrawer();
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

  function showContextCreate() {
    if (currentView === 'board') return showCreate('issue', {milestone: ensureBoardMilestone()});
    if (currentView === 'projects') return showProjectForm();
    if (currentView === 'milestones') return showMilestoneForm();
    return showCreate(currentView === 'epics' ? 'epic' : 'issue');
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
      weight: selected.weight ?? '',
      project: selected.project ?? '',
      parent: selectedReference(portfolioData.epics ?? [], selected.parent),
      milestone: selectedReference(portfolioData.milestones ?? [], selected.milestone),
      labels: [...(selected.labels ?? [])],
      assignees: assigneeUsernames(selected.assignees),
      dependsOn: [...(selected.dependsOn ?? [])],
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
      weight: editDraft.weight === '' || editDraft.weight == null ? null : Number(editDraft.weight),
      parent: editDraft.parent,
      milestone: editDraft.milestone,
      labels: [...(editDraft.labels ?? [])],
      assignees: [...(editDraft.assignees ?? [])],
      dependsOn: [...(editDraft.dependsOn ?? [])],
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

  function showCreate(kind = 'issue', defaults = {}) {
    selected = null;
    panel = 'create';
    createKind = kind;
    editorPreview = false;
    panelError = '';
    llmPrompt = '';
    llmMode = 'generate';
    llmProposal = null;
    llmError = '';
    llmUseAgentsContext = true;
    llmContextProject = defaults.project ?? '';
    llmContextPreview = null;
    llmContextOpen = false;
    llmContextMetadata = [];
    llmWarnings = [];
    createDraft = {
      title: '',
      project: defaults.project ?? '',
      status: defaults.status ?? 'To do',
      weight: defaults.weight ?? '',
      parent: defaults.parent ?? '',
      milestone: defaults.milestone ?? '',
      template: defaults.template ?? '',
      labels: [],
      assignees: [],
      dependsOn: [],
      description: '',
    };
  }

  async function previewLLMContext() {
    llmContextBusy = true;
    llmError = '';
    try {
      const project = llmContextProject || createDraft.project || '';
      const response = await apiFetch(`/api/v1/llm/context?project=${encodeURIComponent(project)}`);
      const payload = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(payload.detail || `context HTTP ${response.status}`);
      llmContextPreview = payload;
      llmContextOpen = true;
    } catch (error) {
      llmError = error.message;
    } finally {
      llmContextBusy = false;
    }
  }

  async function requestLLMDraft() {
    llmBusy = true;
    llmError = '';
    llmProposal = null;
    try {
      const response = await apiFetch('/api/v1/llm/draft', {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          mode: llmMode, kind: createKind, instruction: llmPrompt,
          title: createDraft.title, description: createDraft.description,
          project: createDraft.project, parent: createDraft.parent,
          milestone: createDraft.milestone, template: createDraft.template,
          labels: createDraft.labels ?? [],
          useAgentsContext: llmUseAgentsContext,
          contextProject: llmContextProject || createDraft.project || '',
        }),
      });
      const payload = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(payload.detail || `LLM draft HTTP ${response.status}`);
      llmProposal = payload.proposal;
      llmContextMetadata = payload.context ?? [];
      llmWarnings = payload.warnings ?? [];
    } catch (error) {
      llmError = error.message;
    } finally {
      llmBusy = false;
    }
  }

  function applyLLMProposal(fields = ['title', 'description', 'labels']) {
    if (!llmProposal) return;
    if (fields.includes('title') && llmProposal.title) createDraft.title = llmProposal.title;
    if (fields.includes('description') && llmProposal.description) createDraft.description = llmProposal.description;
    if (fields.includes('labels')) createDraft.labels = [...(llmProposal.labels ?? [])];
    createDraft = {...createDraft};
  }

  async function submitCreate() {
    panelError = '';
    const isIssue = createKind === 'issue';
    const body = {
      title: createDraft.title.trim(),
      weight: createDraft.weight === '' || createDraft.weight == null ? null : Number(createDraft.weight),
      parent: createDraft.parent,
      milestone: createDraft.milestone,
      template: createDraft.template,
      labels: [...(createDraft.labels ?? [])],
      assignees: [...(createDraft.assignees ?? [])],
      dependsOn: [...(createDraft.dependsOn ?? [])],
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
      const returnToBoard = currentView === 'board';
      await loadGraph();
      currentView = returnToBoard ? 'board' : 'portfolio';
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
    switch (importKind) {
      case 'issues':
        return `${item.projectId || item.projectPath || 'unmapped'}:${item.iid}`;
      case 'epics':
        return `epic:${item.iid}`;
      case 'projects':
        return `project:${item.pathWithNamespace || item.path || item.id}`;
      case 'milestones':
        return `milestone:${item.iid}`;
      default:
        return `${importKind}:${item.id || item.iid || item.title}`;
    }
  }

  function importItemStatus(item) {
    if (item.importStatus) return item.importStatus;
    if (importKind === 'issues' && !item.mapped) return 'blocked';
    return item.imported ? 'up_to_date' : 'new';
  }

  function importStatusLabel(status) {
    return ({
      new: 'new', update_available: 'update available', up_to_date: 'up to date',
      blocked: 'blocked', failed: 'failed'
    })[status] ?? status;
  }

  function importStatusCounts() {
    const counts = {new: 0, update_available: 0, up_to_date: 0, blocked: 0};
    for (const item of importItems) {
      const status = importItemStatus(item);
      counts[status] = (counts[status] ?? 0) + 1;
    }
    return counts;
  }

  function importStateOptions() {
    return [...new Set(importItems.map((item) => String(item.state || '').trim().toLowerCase()).filter(Boolean))].sort();
  }

  function importRequestedLabels() {
    return importLabelFilter.split(',').map((value) => value.trim().toLowerCase()).filter(Boolean);
  }

  function importVisibleItems() {
    const query = importSearch.trim().toLowerCase();
    const labels = importRequestedLabels();
    return importItems.filter((item) => {
      const status = importItemStatus(item);
      if (importStatusFilter === 'actionable' && status !== 'new' && status !== 'update_available') return false;
      if (importStatusFilter !== 'all' && importStatusFilter !== 'actionable' && status !== importStatusFilter) return false;
      if (importStateFilter !== 'all' && String(item.state || '').toLowerCase() !== importStateFilter) return false;
      if (labels.length) {
        const itemLabels = (item.labels ?? []).map((value) => String(value).toLowerCase());
        const matches = labels.map((label) => itemLabels.includes(label));
        if (importLabelMode === 'all' ? !matches.every(Boolean) : !matches.some(Boolean)) return false;
      }
      if (!query) return true;
      return [
        item.title, item.name, item.state, item.projectName, item.projectPath,
        item.path, item.pathWithNamespace, item.iid, item.localId,
        item.startDate, item.dueDate, ...(item.labels ?? [])
      ].filter(Boolean).join(' ').toLowerCase().includes(query);
    }).sort((left, right) => {
      const rank = {update_available: 0, new: 1, blocked: 2, up_to_date: 3};
      const statusOrder = (rank[importItemStatus(left)] ?? 9) - (rank[importItemStatus(right)] ?? 9);
      if (statusOrder) return statusOrder;
      return String(right.updatedAt || right.lastActivityAt || '').localeCompare(String(left.updatedAt || left.lastActivityAt || ''));
    });
  }

  function importLabelGroup(item, namespace) {
    const labels = item.labels ?? [];
    if (namespace === 'qap') {
      const label = labels.find((value) => /^\d{4}-qap\d+(?:::[^:]+)?$/i.test(value));
      return label ? label.split('::')[0] : 'No QAP';
    }
    const prefixes = ['squad::', 'squad:', 'team::', 'team:'];
    const label = labels.find((value) => prefixes.some((prefix) => value.toLowerCase().startsWith(prefix)));
    if (!label) return 'No squad';
    const separator = label.includes('::') ? '::' : ':';
    return label.split(separator).slice(1).join(separator) || label;
  }

  function importGroupName(item) {
    if (importGroupBy === 'project') return item.projectName || item.projectPath || item.pathWithNamespace || 'No project';
    if (importGroupBy === 'state') return String(item.state || 'Unknown').toUpperCase();
    if (importGroupBy === 'squad') return importLabelGroup(item, 'squad');
    if (importGroupBy === 'qap') return importLabelGroup(item, 'qap');
    return '';
  }

  function importVisibleGroups() {
    const visible = importVisibleItems();
    if (!visible.length) return [];
    if (importGroupBy === 'none') return [{name: '', items: visible}];
    const groups = new Map();
    for (const item of visible) {
      const name = importGroupName(item);
      if (!groups.has(name)) groups.set(name, []);
      groups.get(name).push(item);
    }
    return [...groups.entries()].sort(([left], [right]) => left.localeCompare(right)).map(([name, items]) => ({name, items}));
  }

  function importItemEligible(item) {
    return importItemStatus(item) !== 'blocked';
  }

  function importIsSelected(item) {
    return importSelected.includes(importItemKey(item));
  }

  function toggleImportItem(item) {
    if (!importItemEligible(item)) return;
    const key = importItemKey(item);
    importSelected = importSelected.includes(key)
      ? importSelected.filter((candidate) => candidate !== key)
      : [...importSelected, key];
  }

  function importAllVisibleSelected() {
    const eligible = importVisibleItems().filter(importItemEligible);
    return eligible.length > 0 && eligible.every(importIsSelected);
  }

  function toggleVisibleImport() {
    const eligible = importVisibleItems().filter(importItemEligible);
    const allSelected = eligible.length > 0 && eligible.every(importIsSelected);
    const next = new Set(importSelected);
    for (const item of eligible) {
      const key = importItemKey(item);
      if (allSelected) next.delete(key);
      else next.add(key);
    }
    importSelected = [...next];
  }

  function toggleImportExpanded(item) {
    const key = importItemKey(item);
    importExpanded = {...importExpanded, [key]: !importExpanded[key]};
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
    importIncludeImported = false;
    importStatusFilter = 'actionable';
    importStateFilter = 'all';
    importGroupBy = 'none';
    importLabelFilter = '';
    importLabelMode = 'any';
    importExpanded = {};
    importWithChildren = false;
    importIssues = true;
    importRefreshIssues = true;
    importIncludeClosedIssues = false;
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
    importExpanded = {};
    importStatusFilter = 'actionable';
    importStateFilter = 'all';
    importGroupBy = kind === 'issues' ? 'project' : 'none';
    importLabelFilter = '';
    await loadRemoteItems(true);
  }

  async function changeImportRemote(remote) {
    importRemote = remote;
    importSelected = [];
    importExpanded = {};
    await loadRemoteItems(true);
  }

  async function runSelectedImport(items = null) {
    const selectedItems = items ?? importItems.filter((item) => importIsSelected(item) && importItemEligible(item));
    if (!selectedItems.length) return;
    importError = '';
    try {
      const refreshImported = selectedItems.some((item) => item.imported);
      importIncludeImported = refreshImported;
      let body;
      if (importKind === 'issues') {
        body = {
          remote: importRemote,
          update: refreshImported,
          items: selectedItems.map((item) => ({project: item.projectId, iid: item.iid})),
        };
      } else if (importKind === 'epics') {
        body = {
          remote: importRemote,
          update: refreshImported,
          withChildren: importWithChildren,
          items: selectedItems.map((item) => ({iid: item.iid})),
        };
      } else if (importKind === 'projects') {
        body = {
          remote: importRemote,
          update: refreshImported,
          importIssues,
          refreshIssues: importRefreshIssues,
          includeClosedIssues: importIncludeClosedIssues,
          items: selectedItems.map((item) => ({path: item.pathWithNamespace || item.path})),
        };
      } else if (importKind === 'milestones') {
        body = {
          remote: importRemote,
          update: refreshImported,
          importIssues,
          refreshIssues: importRefreshIssues,
          includeClosedIssues: importIncludeClosedIssues,
          items: selectedItems.map((item) => ({iid: String(item.iid)})),
        };
      } else {
        throw new Error(`unsupported import kind ${importKind}`);
      }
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
      importLastKind = importKind;
      importLastItems = [...selectedItems];
      importSelected = [];
      activeOperation = operation;
      panel = 'operation';
      pollOperation(operation.id);
    } catch (error) {
      importError = error.message;
    }
  }

  function importItemMatchesError(item, reference) {
    const value = String(reference || '').toLowerCase();
    if (importLastKind === 'issues') {
      const suffix = `#${item.iid}`.toLowerCase();
      const projects = [item.projectPath, item.projectId].map((candidate) => String(candidate || '').toLowerCase()).filter(Boolean);
      return value.endsWith(suffix) && (!projects.length || projects.some((project) => value.includes(project)));
    }
    if (importLastKind === 'epics') return value === `&${item.iid}`.toLowerCase();
    if (importLastKind === 'milestones') return value === `%${item.iid}`.toLowerCase();
    if (importLastKind === 'projects') {
      return value === String(item.pathWithNamespace || item.path || '').toLowerCase();
    }
    return false;
  }

  async function retryFailedImport() {
    const errors = activeOperation?.result?.errors ?? [];
    const failed = importLastItems.filter((item) => errors.some((error) => importItemMatchesError(item, error.reference)));
    if (!failed.length || importLastKind !== importKind) return;
    await runSelectedImport(failed);
  }

  async function returnToImportInbox() {
    panel = 'import';
    activeOperation = null;
    importSelected = [];
    await loadRemoteItems(true);
  }

  function actionSymbol(action) {
    return ({
      create: '+', update: '↑', pull: '↓', conflict: '!', blocked: '×', close: '−', noop: '=',
      import: '+', missing_remote: '?', remote_membership: '↓'
    })[action] ?? '·';
  }

  function syncAllChanges() {
    if (!syncPlan) return [];
    return [...(syncPlan.milestones ?? []), ...(syncPlan.plan?.changes ?? [])]
      .filter((change) => change.action !== 'noop');
  }

  function syncCollectionChanges() {
    return syncPlan?.collections ?? [];
  }

  function syncConflicts() {
    return syncAllChanges().filter((change) => change.action === 'conflict');
  }

  function unresolvedSyncConflicts() {
    if (syncSource !== 'auto') return [];
    return syncConflicts().filter((change) => !syncOverrides[change.id] && !syncSourceOverrides[change.id]);
  }

  function syncConflictDecision(id) {
    if (syncSource === 'local') return 'local';
    if (syncSource === 'gitlab') return 'remote';
    if (syncSourceOverrides[id] === 'local') return 'local';
    if (syncSourceOverrides[id] === 'gitlab') return 'remote';
    return syncOverrides[id] || '';
  }

  function syncFieldLabel(field = '') {
    return ({
      title: 'Title',
      description: 'Description',
      state: 'State',
      status: 'Status',
      parent: 'Parent',
      milestone: 'Milestone',
      labels: 'Labels',
      assignees: 'Assignees',
      start_date: 'Start date',
      due_date: 'Due date',
      'sync baseline': 'Sync baseline',
    })[field] ?? field.replaceAll('_', ' ').replace(/\b\w/g, (char) => char.toUpperCase());
  }

  function syncStateDiffs(change) {
    if (change.diffs?.length) return change.diffs;
    return (change.fields ?? []).map((field) => ({
      field,
      local: field === 'sync baseline' ? 'Local state has no accepted baseline' : '',
      remote: field === 'sync baseline' ? 'GitLab state has no accepted baseline' : '',
    }));
  }

  function syncCommaValues(value) {
    return String(value ?? '').split(',').map((entry) => entry.trim()).filter(Boolean);
  }

  function setSyncResolution(id, resolution) {
    syncOverrides = {...syncOverrides, [id]: resolution};
    panelError = '';
  }

  function resolveAllSyncConflicts(resolution) {
    const next = {...syncOverrides};
    for (const change of syncConflicts()) next[change.id] = resolution;
    syncOverrides = next;
    panelError = '';
  }

  function clearSyncResolutions() {
    syncOverrides = {};
    syncSourceOverrides = {};
    syncDependencyResolutions = {};
    panelError = '';
  }

  function forceSyncItem(id, source) {
    syncSourceOverrides = {...syncSourceOverrides, [id]: source};
    const nextDependencies = {...syncDependencyResolutions};
    delete nextDependencies[id];
    syncDependencyResolutions = nextDependencies;
    panelError = '';
  }

  function detachBlockedDependency(change) {
    const dependency = change.blockedDependency;
    if (dependency !== 'parent' && dependency !== 'milestone') return;
    const current = syncDependencyResolutions[change.id] ?? {};
    syncDependencyResolutions = {
      ...syncDependencyResolutions,
      [change.id]: {...current, [dependency]: {action: 'detach'}},
    };
    syncSourceOverrides = {...syncSourceOverrides, [change.id]: 'local'};
    panelError = '';
  }

  function replaceBlockedDependency(change) {
    const dependency = change.blockedDependency;
    if (dependency !== 'parent' && dependency !== 'milestone') return;
    const replacement = window.prompt(`Local ${dependency} ID to use instead`, '');
    if (!replacement?.trim()) return;
    const current = syncDependencyResolutions[change.id] ?? {};
    syncDependencyResolutions = {
      ...syncDependencyResolutions,
      [change.id]: {...current, [dependency]: {action: 'replace', replacement: replacement.trim()}},
    };
    syncSourceOverrides = {...syncSourceOverrides, [change.id]: 'local'};
    panelError = '';
  }

  function syncRepairLabel(change) {
    if (syncSourceOverrides[change.id] === 'gitlab') return 'GitLab + dependencies';
    const choice = syncDependencyResolutions[change.id]?.[change.blockedDependency];
    if (choice?.action === 'detach') return `Detach ${change.blockedDependency}`;
    if (choice?.action === 'replace') return `Replace with ${choice.replacement}`;
    return '';
  }

  function toggleSyncConflict(id) {
    syncExpanded = {...syncExpanded, [id]: syncExpanded[id] === false};
  }

  async function showSyncPlan() {
    panel = 'sync';
    selected = null;
    syncPlan = null;
    syncOverrides = {};
    syncSource = 'auto';
    syncSourceOverrides = {};
    syncDependencyResolutions = {};
    syncExpanded = {};
    panelError = '';
    try {
      const response = await apiFetch('/api/v1/sync/plan', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      if (!response.ok) throw new Error(`sync plan HTTP ${response.status}: ${await response.text()}`);
      syncPlan = await response.json();
      const expanded = {};
      for (const change of syncConflicts()) expanded[change.id] = true;
      syncExpanded = expanded;
    } catch (error) {
      panelError = error.message;
    }
  }

  function syncApplyPayload() {
    if (!syncPlan) return null;
    return {
      remote: syncPlan.remote,
      conflictPolicy: 'fail',
      conflictOverrides: {...syncOverrides},
      source: syncSource,
      sourceOverrides: {...syncSourceOverrides},
      dependencyResolutions: {...syncDependencyResolutions},
    };
  }

  async function applySync() {
    if (!syncPlan) return;
    const unresolved = unresolvedSyncConflicts();
    if (unresolved.length) {
      panelError = `${unresolved.length} conflict(s) still require a decision.`;
      return;
    }

    panelError = '';
    try {
      const response = await apiFetch('/api/v1/sync/apply', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'If-Match': `"${syncPlan.revision}"`,
        },
        body: JSON.stringify(syncApplyPayload()),
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        if (response.status === 409) {
          throw new Error(`Portfolio changed since this plan was calculated (current revision ${problem.currentRevision ?? '?'}). Recalculate before applying.`);
        }
        throw new Error(problem.detail || `sync apply HTTP ${response.status}`);
      }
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
        if (currentView === 'milestones' || currentView === 'board') await loadMilestones();
        if (String(activeOperation.kind || '').startsWith('import.') && importRemote) {
          await loadRemoteItems(true);
        }
      }
    } catch (error) {
      panelError = error.message;
    }
  }

  function closeDrawer() {
    selected = null;
    selectedMilestone = null;
    selectedProject = null;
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
    loadLLMStatus();

    const controller = new AbortController();

    async function streamEvents() {
      while (!controller.signal.aborted) {
        try {
          const path = '/api/v1/events';
          const response = await apiFetch(path, { signal: controller.signal });
          if (!response.ok) throw new Error(await apiHTTPError(path, response, 'events'));
          if (!response.body) throw new Error('events stream has no response body');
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
			  } else if (type.startsWith('operation.')) {
				const operation = event?.data?.operation;
				if (operation && activeOperation?.id === operation.id) activeOperation = operation;
				if (operation && operations.length) {
					operations = operations.map((candidate) => candidate.id === operation.id ? operation : candidate);
				}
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
      <button class:active={currentView === 'board'} onclick={() => switchView('board')}>Board</button>
      <button class:active={currentView === 'visualize'} onclick={() => switchView('visualize')}>Visualize</button>
      <button class:active={currentView === 'issues'} onclick={() => switchView('issues')}>Issues</button>
      <button class:active={currentView === 'epics'} onclick={() => switchView('epics')}>Epics</button>
      <button class:active={currentView === 'projects'} onclick={() => switchView('projects')}>Projects</button>
      <button class:active={currentView === 'milestones'} onclick={() => switchView('milestones')}>Milestones</button>
    </div>
    <label class="search">
      <span>⌕</span>
      <input
        bind:value={query}
        placeholder={currentView === 'milestones'
          ? 'Filter milestones by title, state or date…'
          : currentView === 'board'
            ? 'Filter board cards by title, project, epic, label or assignee…'
          : currentView === 'visualize'
            ? 'Filter every visualization by title, project, milestone, label or assignee…'
          : currentView === 'projects'
            ? 'Search projects by name, ID, GitLab path, owner or default label…'
            : currentView === 'issues'
              ? 'Search issues by title, project, label, assignee…'
              : currentView === 'epics'
                ? 'Search epics by title, milestone, label, assignee…'
                : 'Filter title, project, status or label…'}
      />
      {#if query}<button onclick={() => (query = '')}>×</button>{/if}
    </label>
    <button class="toolbar-action primary-toolbar" onclick={showContextCreate}>+ Create</button>
    <button class="toolbar-action" onclick={showImport}>Import GitLab</button>
    <button class="toolbar-action" onclick={showSyncPlan}>Sync plan</button>
    <button class="toolbar-action" onclick={showOperations}>Operations</button>
    <span class="event">{lastEvent}</span>
  </div>

  <main class="workspace">
    {#if currentView === 'portfolio'}
      {@const portfolioProjectOptions = portfolioFacetOptions('project')}
      {@const portfolioMilestoneOptions = portfolioFacetOptions('milestone')}
      {@const portfolioLabelOptions = portfolioFacetOptions('labels')}
      {@const portfolioAssigneeOptions = portfolioFacetOptions('assignee')}
      {@const portfolioStatusOptions = portfolioSmallFacetOptions('status')}
      {@const portfolioStateOptions = portfolioSmallFacetOptions('state')}
      <section class="portfolio-view">
        <div class="portfolio-filter-panel">
          <div class="portfolio-filter-summary">
            <span><b>{nodes.length}</b> of {graph.nodes.length} nodes</span>
            {#if activePortfolioFilterCount()}<small>{activePortfolioFilterCount()} active filter{activePortfolioFilterCount() > 1 ? 's' : ''}</small>{/if}
            <button class="secondary-action" onclick={clearPortfolioFilters} disabled={!activePortfolioFilterCount()}>Clear filters</button>
          </div>
          <div class="work-items-filters portfolio-filters">
            <FacetCombobox label="Project" placeholder="All projects" options={portfolioProjectOptions} value={portfolioFilters.project} onchange={(value) => (portfolioFilters.project = value)} />
            <label class="compact-filter">Status
              <select bind:value={portfolioFilters.status}>
                <option value="">All</option>
                {#each portfolioStatusOptions as option}<option value={option.value}>{option.value} · {option.count}</option>{/each}
              </select>
            </label>
            <label class="compact-filter">State
              <select bind:value={portfolioFilters.state}>
                <option value="">All</option>
                {#each portfolioStateOptions as option}<option value={option.value}>{option.value} · {option.count}</option>{/each}
              </select>
            </label>
            <FacetCombobox label="Milestone" placeholder="All milestones" options={portfolioMilestoneOptions} value={portfolioFilters.milestone} onchange={(value) => (portfolioFilters.milestone = value)} />
            <LabelFacet options={portfolioLabelOptions} values={portfolioFilters.labels} mode={portfolioFilters.labelMode} onchange={(values) => (portfolioFilters.labels = values)} onmodechange={(mode) => (portfolioFilters.labelMode = mode)} />
            <FacetCombobox label="Assignee" placeholder="All assignees" options={portfolioAssigneeOptions} value={portfolioFilters.assignee} onchange={(value) => (portfolioFilters.assignee = value)} />
          </div>
        </div>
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
      </section>
    {:else if currentView === 'visualize'}
      <Visualizations data={visualizations} {query} onopen={openVisualizationItem} />
    {:else if currentView === 'board'}
      {@const selectedBoard = boardSelectedMilestone()}
      {@const boardSummary = boardProgress()}
      {@const columns = boardColumns()}
      <section class="board-view">
        <div class="board-shell">
          {#if !selectedBoard}
            <div class="board-empty">
              <h2>Portfolio Board</h2>
              <p>No milestone available. Create or import a milestone first.</p>
              <button type="button" class="primary-action" onclick={() => showMilestoneForm()}>+ Create milestone</button>
            </div>
          {:else}
            <div class="board-toolbar">
              <FacetCombobox
                label="Milestone"
                placeholder="Select milestone"
                options={boardMilestoneOptions()}
                value={boardMilestone}
                onchange={(value) => (boardMilestone = value)}
              />
              <div class="board-progress-summary">
                <div><b>{boardSummary.total}</b><span>issues</span></div>
                <div><b>{boardSummary.percent}%</b><span>terminal</span></div>
              </div>
              <button type="button" class="secondary-action" onclick={() => loadBoardStatuses(true)}>↻ Statuses</button>
              <button type="button" class="primary-action" onclick={() => showCreate('issue', {milestone: boardMilestone})}>+ Issue</button>
            </div>

            {#if boardStatusError}
              <div class="board-status-warning">{boardStatusError} <span>Fallback/local statuses are still available.</span></div>
            {/if}
            <div class="board-progress"><i style:width={`${boardSummary.percent}%`}></i></div>

            <div class="board-columns">
              {#each columns as column (column.name)}
                <section
                  class="board-column"
                  class:drag-over={boardDragOverStatus === column.name}
                  ondragover={(event) => { event.preventDefault(); boardDragOverStatus = column.name; }}
                  ondragleave={(event) => { if (!event.currentTarget.contains(event.relatedTarget)) boardDragOverStatus = ''; }}
                  ondrop={(event) => dropBoardIssue(event, column.name)}
                >
                  <header>
                    <span><b>{column.name}</b>{#if column.category}<small>{column.category}</small>{/if}</span>
                    <em>{column.items.length}</em>
                  </header>
                  <div class="board-drop-zone">
                    {#each column.items as issue (issue.id)}
                      <article
                        class="board-card"
                        class:closed={issue.state?.toLowerCase() === 'closed'}
                        class:dragging={boardDraggingIssue === issue.id}
                        draggable="true"
                        tabindex="0"
                        ondragstart={(event) => startBoardDrag(event, issue)}
                        ondragend={finishBoardDrag}
                        onclick={() => openBoardIssue(issue)}
                        onkeydown={(event) => {
                          if (event.key === 'Enter' || event.key === ' ') {
                            event.preventDefault();
                            openBoardIssue(issue);
                          }
                        }}
                      >
                        <div class="board-card-title"><b>{issue.title}</b><small>{issue.id}</small></div>
                        <div class="board-card-project">{projectName(issue.project) || issue.project || 'No project'}</div>
                        {#if boardEpicName(issue.parent)}<div class="board-card-epic">◈ {boardEpicName(issue.parent)}</div>{/if}
                        {#if issue.labels?.length}
                          <div class="board-card-labels">
                            {#each issue.labels.slice(0, 2) as label}<span>{label}</span>{/each}
                            {#if issue.labels.length > 2}<em>+{issue.labels.length - 2}</em>{/if}
                          </div>
                        {/if}
                        {#if issue.assignees?.length}<div class="board-card-assignees" title={issue.assignees.map(assigneeTitle).join(', ')}>{assigneeDisplayList(issue.assignees).join(', ')}</div>{/if}
                      </article>
                    {:else}
                      <div class="board-column-empty">No issues</div>
                    {/each}
                  </div>
                </section>
              {/each}
            </div>
          {/if}
        </div>
      </section>
    {:else if currentView === 'issues' || currentView === 'epics'}
      {@const visibleItems = visibleTableItems()}
      {@const projectOptions = currentView === 'issues' ? facetOptions('project') : []}
      {@const milestoneOptions = facetOptions('milestone')}
      {@const labelOptions = facetOptions('labels')}
      {@const assigneeOptions = facetOptions('assignee')}
      {@const statusOptions = currentView === 'issues' ? smallFacetOptions('status') : []}
      {@const stateOptions = smallFacetOptions('state')}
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
              <FacetCombobox
                label="Project"
                placeholder="All projects"
                options={projectOptions}
                value={tableFilters.project}
                onchange={(value) => (tableFilters.project = value)}
              />

              <label class="compact-filter">Status
                <select bind:value={tableFilters.status}>
                  <option value="">All</option>
                  {#each statusOptions as option}
                    <option value={option.value}>{option.value} · {option.count}</option>
                  {/each}
                </select>
              </label>
            {/if}

            <label class="compact-filter">State
              <select bind:value={tableFilters.state}>
                <option value="">All</option>
                {#each stateOptions as option}
                  <option value={option.value}>{option.value} · {option.count}</option>
                {/each}
              </select>
            </label>

            <FacetCombobox
              label="Milestone"
              placeholder="All milestones"
              options={milestoneOptions}
              value={tableFilters.milestone}
              onchange={(value) => (tableFilters.milestone = value)}
            />

            <LabelFacet
              options={labelOptions}
              values={tableFilters.labels}
              mode={tableFilters.labelMode}
              onchange={(values) => (tableFilters.labels = values)}
              onmodechange={(mode) => (tableFilters.labelMode = mode)}
            />

            <FacetCombobox
              label="Assignee"
              placeholder="All assignees"
              options={assigneeOptions}
              value={tableFilters.assignee}
              onchange={(value) => (tableFilters.assignee = value)}
            />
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
                  <th onclick={() => toggleTableSort('weight')}>Weight{sortIndicator('weight')}</th>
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
                    <td>{item.weight ?? '—'}</td>
                    <td><span class="wi-state {item.state?.toLowerCase() ?? ''}">{item.state || '—'}</span></td>
                    <td>{milestoneName(item.milestone) || '—'}</td>
                    <td>
                      <ClickableLabels labels={item.labels ?? []} selected={tableFilters.labels} limit={3} onselect={filterTableByLabel} />
                    </td>
                    <td title={(item.assignees ?? []).map(assigneeTitle).join(', ')}>{assigneeDisplayList(item.assignees).join(', ') || '—'}</td>
                    <td>{item.updatedAt?.slice(0, 10) || '—'}</td>
                  </tr>
                {:else}
                  <tr><td class="work-items-empty" colspan={currentView === 'issues' ? 9 : 7}>No {currentView} match the current filters.</td></tr>
                {/each}
              </tbody>
            </table>
          </div>
        </div>
      </section>
    {:else if currentView === 'projects'}
      {@const projects = visibleProjects()}
      <section class="projects-view">
        <div class="projects-shell">
          <div class="work-items-header">
            <div>
              <span class="kind">project list</span>
              <h2>Projects</h2>
              <p>{projects.length} of {(portfolioData.projects ?? []).length} shown</p>
            </div>
          </div>
          <div class="work-items-table-wrap">
            <table class="work-items-table project-table">
              <thead>
                <tr><th>Project</th><th>GitLab path</th><th>Remote</th><th>Default labels</th><th>Owners</th><th>Issues</th></tr>
              </thead>
              <tbody>
                {#each projects as project (project.id)}
                  <tr tabindex="0"
                    onclick={() => selectProject(project)}
                    onkeydown={(event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault();
                        selectProject(project);
                      }
                    }}
                  >
                    <td class="project-title-cell"><b>{project.name}</b><small>{project.id}</small></td>
                    <td>{project.gitlabPath || '—'}</td>
                    <td>{project.remote || portfolioData.remote || '—'}</td>
                    <td>
                      <div class="wi-labels">
                        {#each (project.defaultLabels ?? []).slice(0, 3) as label}<span>{label}</span>{/each}
                        {#if (project.defaultLabels ?? []).length > 3}<em>+{project.defaultLabels.length - 3}</em>{/if}
                      </div>
                    </td>
                    <td>{(project.owners ?? []).join(', ') || '—'}</td>
                    <td><span class="project-issue-count">{projectIssueCount(project.id)}</span></td>
                  </tr>
                {:else}
                  <tr><td colspan="6" class="work-items-empty">No projects match this view.</td></tr>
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
          {#if selected.weight !== null && selected.weight !== undefined}<div><dt>Weight</dt><dd>{selected.weight}</dd></div>{/if}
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
          <div class="chips">{#each selected.assignees as assignee}<span title={assigneeTitle(assignee)}>{assigneeDisplay(assignee)}</span>{/each}</div>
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
            <label>Weight <small>optional</small><input type="number" min="0" step="1" bind:value={editDraft.weight}></label>
          </div>
          {#if selected.kind === 'issue'}
            <CompletionCombobox label="Status" placeholder="Search or enter status…" options={completions.statuses} allowCustom bind:value={editDraft.status} />
          {/if}

          {#if selected.kind === 'issue'}
            <CompletionCombobox label="Project" placeholder="Search project…" options={completions.projects} bind:value={editDraft.project} required />
          {/if}

          <div class="form-row">
            <CompletionCombobox label="Parent epic" placeholder="Search epic…" emptyLabel="No parent" options={completionWithout(completions.epics, selected.id)} bind:value={editDraft.parent} />
            <CompletionCombobox label="Milestone" placeholder="Search milestone…" emptyLabel="No milestone" options={completions.milestones} bind:value={editDraft.milestone} />
          </div>

          <CompletionCombobox label="Labels" placeholder="Search or add label…" options={completions.labels} multi allowCustom caseSensitive bind:values={editDraft.labels} />
          <CompletionCombobox label="Assignees" placeholder="Name or username…" options={completions.users} multi allowCustom bind:values={editDraft.assignees} />
          <CompletionCombobox label="Depends on" placeholder="Title, ID or slug…" options={completionWithout(completions.workItems, selected.id)} multi bind:values={editDraft.dependsOn} />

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
              <CompletionCombobox label="Project" placeholder="Search project…" options={completions.projects} bind:value={createDraft.project} required />
              <CompletionCombobox label="Status" placeholder="Search or enter status…" options={completions.statuses} allowCustom bind:value={createDraft.status} />
            </div>
          {/if}

          <label>Weight <small>optional</small><input type="number" min="0" step="1" bind:value={createDraft.weight}></label>

          <div class="form-row">
            <CompletionCombobox label="Parent epic" placeholder="Search epic…" emptyLabel="No parent" options={completions.epics} bind:value={createDraft.parent} />
            <CompletionCombobox label="Milestone" placeholder="Search milestone…" emptyLabel="No milestone" options={completions.milestones} bind:value={createDraft.milestone} />
          </div>

          <CompletionCombobox
            label="Template"
            placeholder="Search template…"
            emptyLabel={createKind === 'issue' ? 'Project default' : 'Global default'}
            options={createKind === 'issue' ? completions.issueTemplates : completions.epicTemplates}
            bind:value={createDraft.template}
          />

          {#if llmStatus.available}
            <section class="llm-assistant">
              <header>
                <span><b>Writing assistant</b><small>{llmStatus.provider} · {llmStatus.model}</small></span>
                <select bind:value={llmMode} aria-label="LLM writing mode">
                  <option value="generate">Generate</option>
                  <option value="improve">Improve</option>
                  <option value="complete">Complete</option>
                  <option value="shorten">Shorten</option>
                  <option value="acceptance-criteria">Acceptance criteria</option>
                </select>
              </header>
              <div class="llm-context-controls">
                <label><input type="checkbox" bind:checked={llmUseAgentsContext}> Use AGENTS.md context</label>
                <CompletionCombobox label="Context project" placeholder={createDraft.project || 'Global context only'} emptyLabel={createDraft.project || 'Global context only'} options={completions.projects} bind:value={llmContextProject} />
                <button type="button" onclick={previewLLMContext} disabled={llmContextBusy}>{llmContextBusy ? 'Loading…' : 'Preview context'}</button>
              </div>
              {#if llmContextOpen && llmContextPreview}
                <div class="llm-context-preview">
                  <header><b>Context sent to the model</b><button type="button" onclick={() => (llmContextOpen = false)}>Close</button></header>
                  {#each llmContextPreview.documents ?? [] as document}
                    <details open>
                      <summary>{document.scope} · {document.source} · {document.path} · {document.bytes} B{document.truncated ? ' · truncated' : ''}</summary>
                      <pre>{document.content}</pre>
                    </details>
                  {:else}<p>No AGENTS.md context found.</p>{/each}
                  {#each llmContextPreview.warnings ?? [] as warning}<p class="context-warning">{warning}</p>{/each}
                </div>
              {/if}
              <div class="llm-prompt-row">
                <input bind:value={llmPrompt} placeholder="What should this item achieve?" onkeydown={(event) => { if (event.key === 'Enter') { event.preventDefault(); requestLLMDraft(); } }}>
                <button type="button" class="secondary-action" disabled={llmBusy || (!llmPrompt.trim() && !createDraft.title?.trim() && !createDraft.description?.trim())} onclick={requestLLMDraft}>{llmBusy ? 'Drafting…' : 'Assist'}</button>
              </div>
              {#if llmError}<div class="form-error">{llmError}</div>{/if}
              {#if llmProposal}
                <div class="llm-proposal">
                  <b>{llmProposal.title || 'Untitled proposal'}</b>
                  <div class="markdown-body">{@html renderMarkdown(llmProposal.description)}</div>
                  {#if llmProposal.labels?.length}<small>{llmProposal.labels.join(' · ')}</small>{/if}
                  {#if llmContextMetadata.length}<small>Context: {llmContextMetadata.map((item) => `${item.scope}/${item.source}/${item.path}`).join(' · ')}</small>{/if}
                  {#each llmWarnings as warning}<small class="context-warning">{warning}</small>{/each}
                  <div class="llm-apply-actions">
                    <button type="button" onclick={() => applyLLMProposal(['title'])}>Use title</button>
                    <button type="button" onclick={() => applyLLMProposal(['description'])}>Use description</button>
                    <button type="button" onclick={() => applyLLMProposal(['labels'])}>Use labels</button>
                    <button type="button" class="primary-action" onclick={() => applyLLMProposal()}>Apply all</button>
                  </div>
                </div>
              {/if}
            </section>
          {:else if llmStatus.enabled}
            <div class="llm-unavailable">Writing assistant unavailable: {llmStatus.reason}</div>
          {/if}

          <CompletionCombobox label="Labels" placeholder="Search or add label…" options={completions.labels} multi allowCustom caseSensitive bind:values={createDraft.labels} />
          <CompletionCombobox label="Assignees" placeholder="Name or username…" options={completions.users} multi allowCustom bind:values={createDraft.assignees} />
          <CompletionCombobox label="Depends on" placeholder="Title, ID or slug…" options={completions.workItems} multi bind:values={createDraft.dependsOn} />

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

      {:else if panel === 'project'}
        <div class="kind">project</div>
        {#if panelError}
          <h2>Project</h2>
          <div class="description error">{panelError}</div>
        {:else if !selectedProject}
          <h2>Loading…</h2>
          <div class="description loading">Loading project…</div>
        {:else}
          {@const issueCount = projectIssueCount(selectedProject.id)}
          <h2>{selectedProject.name}</h2>
          <dl>
            <div><dt>ID</dt><dd>{selectedProject.id}</dd></div>
            {#if selectedProject.remote}<div><dt>Remote</dt><dd>{selectedProject.remote}</dd></div>{/if}
            {#if selectedProject.gitlabPath}<div><dt>GitLab path</dt><dd>{selectedProject.gitlabPath}</dd></div>{/if}
            {#if selectedProject.issueTemplate}<div><dt>Issue template</dt><dd>{selectedProject.issueTemplate}</dd></div>{/if}
            {#if selectedProject.workspace}<div><dt>Workspace</dt><dd>{selectedProject.workspace}</dd></div>{/if}
            {#if selectedProject.agentsFile}<div><dt>AGENTS file</dt><dd>{selectedProject.agentsFile}</dd></div>{/if}
            {#if selectedProject.authoringRef}<div><dt>Authoring ref</dt><dd>{selectedProject.authoringRef}</dd></div>{/if}
            <div><dt>Issues</dt><dd>{issueCount}</dd></div>
          </dl>

          {#if selectedProject.defaultLabels?.length}
            <h3>Default labels</h3>
            <div class="chips">{#each selectedProject.defaultLabels as label}<span>{label}</span>{/each}</div>
          {/if}
          {#if selectedProject.defaultAssignees?.length}
            <h3>Default assignees</h3>
            <div class="chips">{#each selectedProject.defaultAssignees as assignee}<span>{assignee}</span>{/each}</div>
          {/if}
          {#if selectedProject.owners?.length}
            <h3>Owners</h3>
            <div class="chips">{#each selectedProject.owners as owner}<span>{owner}</span>{/each}</div>
          {/if}
          {#if selectedProject.description}
            <h3>Description</h3>
            <div class="description markdown-body">{@html renderMarkdown(selectedProject.description)}</div>
          {/if}

          {#if panelError}<div class="crud-error">{panelError}</div>{/if}
          {#if issueCount}
            <div class="crud-guard">Delete is protected while {issueCount} issue{issueCount === 1 ? '' : 's'} reference this project.</div>
          {/if}

          <div class="drawer-actions">
            <button class="secondary-action" onclick={() => showProjectForm(selectedProject)}>Edit</button>
            <button class="danger-action" onclick={() => deleteProject(selectedProject)} disabled={issueCount > 0}>Delete</button>
          </div>
          {#if selectedProject.gitlabUrl}
            <button class="remote" onclick={() => window.open(selectedProject.gitlabUrl, '_blank', 'noopener,noreferrer')}>Open in GitLab ↗</button>
          {/if}
        {/if}

      {:else if panel === 'project-create' || panel === 'project-edit'}
        {@const editingProject = panel === 'project-edit' && selectedProject}
        <div class="kind">{editingProject ? 'project edit' : 'project create'}</div>
        <h2>{editingProject ? `Edit ${selectedProject.name}` : 'Create project'}</h2>
        <form class="item-form" onsubmit={(event) => { event.preventDefault(); saveProject(); }}>
          {#if editingProject}
            <label>ID<input value={selectedProject.id} disabled></label>
          {:else}
            <label>ID <small>optional</small><input bind:value={projectDraft.id} placeholder="platform-api"></label>
          {/if}
          <label>Name<input required bind:value={projectDraft.name} placeholder="Platform API"></label>
          <div class="form-row">
            <label>Remote
              <select bind:value={projectDraft.remote}>
                <option value="">No remote</option>
                {#each remoteOptions as remote}
                  <option value={remote.name}>{remote.name}</option>
                {/each}
              </select>
            </label>
            <CompletionCombobox label="GitLab path" placeholder="group/project" options={completions.projectPaths} allowCustom bind:value={projectDraft.gitlabPath} />
          </div>
          <CompletionCombobox label="Issue template" placeholder="Search template…" emptyLabel="Global/default" options={completions.issueTemplates} bind:value={projectDraft.issueTemplate} />
          <fieldset class="authoring-project-fields">
            <legend>AGENTS.md authoring context</legend>
            <label>Local workspace <small>optional, relative to portfolio root or absolute</small><input bind:value={projectDraft.workspace} placeholder="../sources/platform-api"></label>
            <div class="form-row">
              <label>AGENTS file<input bind:value={projectDraft.agentsFile} placeholder="AGENTS.md"></label>
              <label>Git ref <small>default branch when empty</small><input bind:value={projectDraft.authoringRef} placeholder="main"></label>
            </div>
          </fieldset>
          <CompletionCombobox label="Default labels" placeholder="Search or add label…" options={completions.labels} multi allowCustom caseSensitive bind:values={projectDraft.labels} />
          <CompletionCombobox label="Default assignees" placeholder="Name or username…" options={completions.users} multi allowCustom bind:values={projectDraft.assignees} />
          <CompletionCombobox label="Owners" placeholder="Name or username…" options={completions.users} multi allowCustom bind:values={projectDraft.owners} />

          <div class="markdown-editor">
            <div class="editor-head">
              <b>Description</b>
              <button type="button" onclick={() => (editorPreview = !editorPreview)}>
                {editorPreview ? 'Edit Markdown' : 'Preview'}
              </button>
            </div>
            {#if editorPreview}
              <div class="markdown-preview markdown-body">{@html renderMarkdown(projectDraft.description)}</div>
            {:else}
              <textarea rows="12" bind:value={projectDraft.description}></textarea>
            {/if}
          </div>

          {#if panelError}<div class="form-error">{panelError}</div>{/if}
          <div class="drawer-actions">
            <button type="button" class="secondary-action"
              onclick={() => editingProject ? selectProject(selectedProject) : closeDrawer()}>Cancel</button>
            <button type="submit" class="primary-action">{editingProject ? 'Save' : 'Create project'}</button>
          </div>
        </form>

      {:else if panel === 'import'}
        {@const importCounts = importStatusCounts()}
        <div class="kind">gitlab import</div>
        <h2>Import from GitLab</h2>

        <div class="import-inbox-summary">
          <button class:active={importStatusFilter === 'new'} onclick={() => (importStatusFilter = 'new')}><b>{importCounts.new}</b><span>New</span></button>
          <button class:active={importStatusFilter === 'update_available'} onclick={() => (importStatusFilter = 'update_available')}><b>{importCounts.update_available}</b><span>Updates</span></button>
          <button class:active={importStatusFilter === 'up_to_date'} onclick={() => (importStatusFilter = 'up_to_date')}><b>{importCounts.up_to_date}</b><span>Up to date</span></button>
          <button class:active={importStatusFilter === 'blocked'} onclick={() => (importStatusFilter = 'blocked')}><b>{importCounts.blocked}</b><span>Blocked</span></button>
        </div>

        <div class="import-controls">
          <div class="kind-tabs">
            <button class:active={importKind === 'issues'} onclick={() => changeImportKind('issues')}>Issues</button>
            <button class:active={importKind === 'epics'} onclick={() => changeImportKind('epics')}>Epics</button>
            <button class:active={importKind === 'projects'} onclick={() => changeImportKind('projects')}>Projects</button>
            <button class:active={importKind === 'milestones'} onclick={() => changeImportKind('milestones')}>Milestones</button>
          </div>
          <div class="import-kind-hint">
            {importKind === 'projects'
              ? 'Projects create or refresh local mappings and, by default, import their open issues.'
              : importKind === 'milestones'
                ? 'Milestones import the group milestone and, by default, its open issues with collection baselines.'
                : importKind === 'issues'
                  ? 'Issues require a mapped local project before they can be imported.'
                  : 'Epics are imported from the configured GitLab group.'}
          </div>

          <div class="import-filter-grid">
            <label>Remote
              <select value={importRemote} onchange={(event) => changeImportRemote(event.currentTarget.value)}>
                {#each remoteOptions as remote}
                  <option value={remote.name} selected={remote.name === importRemote}>{remote.name}{remote.active ? ' · active' : ''}</option>
                {/each}
              </select>
            </label>
            <label>Import state
              <select bind:value={importStatusFilter}>
                <option value="actionable">New + updates</option>
                <option value="all">All</option>
                <option value="new">New</option>
                <option value="update_available">Update available</option>
                <option value="up_to_date">Up to date</option>
                <option value="blocked">Blocked</option>
              </select>
            </label>
            <label>GitLab state
              <select bind:value={importStateFilter}>
                <option value="all">All</option>
                {#each importStateOptions() as state}
                  <option value={state}>{state.toUpperCase()}</option>
                {/each}
              </select>
            </label>
            <label>Group by
              <select bind:value={importGroupBy}>
                <option value="none">None</option>
                <option value="project">Project</option>
                <option value="state">GitLab state</option>
                {#if importKind === 'issues'}
                  <option value="squad">Squad label</option>
                  <option value="qap">QAP label</option>
                {/if}
              </select>
            </label>
          </div>
          <label>Search<input bind:value={importSearch} placeholder="title, path, project, IID or label…"></label>
          {#if importKind === 'issues'}
            <div class="import-label-filter">
              <label>Labels
                <input bind:value={importLabelFilter} placeholder="label-a, label-b">
              </label>
              <button type="button" onclick={() => (importLabelMode = importLabelMode === 'any' ? 'all' : 'any')}>
                Match {importLabelMode}
              </button>
            </div>
          {/if}

          {#if importKind === 'epics'}
            <label class="import-refresh-toggle">
              <input type="checkbox" bind:checked={importWithChildren}>
              <span><b>Import children</b><small>Recursively import issues and child epics.</small></span>
            </label>
          {/if}

          {#if importKind === 'projects' || importKind === 'milestones'}
            <div class="import-recursive-options">
              <label>
                <input type="checkbox" bind:checked={importIssues}>
                <span>
                  <b>Import issues</b>
                  <small>Import issues contained by the selected {importKind === 'projects' ? 'projects' : 'milestones'}.</small>
                </span>
              </label>
              <label>
                <input type="checkbox" bind:checked={importRefreshIssues} disabled={!importIssues}>
                <span>
                  <b>Refresh existing issues</b>
                  <small>Refresh already imported collection members.</small>
                </span>
              </label>
              <label>
                <input type="checkbox" bind:checked={importIncludeClosedIssues} disabled={!importIssues}>
                <span>
                  <b>Include closed issues</b>
                  <small>Closed issues are excluded by default from collection tracking.</small>
                </span>
              </label>
            </div>
          {/if}
        </div>

        <div class="import-toolbar">
          <button type="button" class="secondary-action" onclick={toggleVisibleImport}>
            {importAllVisibleSelected() ? 'Clear visible' : 'Select visible'}
          </button>
          <span>{importVisibleItems().length} shown · {importSelected.length} selected</span>
        </div>

        {#if importError}<div class="form-error">{importError}</div>{/if}

        <div class="import-list">
          {#each importVisibleGroups() as group (group.name || 'all')}
            {#if group.name}<div class="import-group-title"><b>{group.name}</b><span>{group.items.length}</span></div>{/if}
            {#each group.items as item (importItemKey(item))}
              {@const disabled = !importItemEligible(item)}
              {@const itemStatus = importItemStatus(item)}
              {@const expanded = !!importExpanded[importItemKey(item)]}
              <div class="import-row-wrap" class:expanded>
                <div class="import-row" class:disabled={disabled}>
                  <input
                    type="checkbox"
                    disabled={disabled}
                    checked={importIsSelected(item)}
                    onchange={() => toggleImportItem(item)}
                    aria-label={`Select ${item.title || item.name}`}
                  >
                  <div class="import-row-main">
                    <button type="button" class="import-row-toggle" onclick={() => toggleImportExpanded(item)}>
                      <b>{item.title || item.name || item.pathWithNamespace || item.path}</b>
                      <small>
                        {importKind === 'issues'
                          ? [item.projectName || item.projectPath || 'Unmapped project', `#${item.iid}`, item.state].filter(Boolean).join(' · ')
                          : importKind === 'epics'
                            ? [`&${item.iid}`, item.state].filter(Boolean).join(' · ')
                            : importKind === 'projects'
                              ? [item.pathWithNamespace || item.path, item.localId ? `local: ${item.localId}` : ''].filter(Boolean).join(' · ')
                              : [`%${item.iid}`, item.state, item.dueDate ? `due ${item.dueDate}` : '', item.localId ? `local: ${item.localId}` : ''].filter(Boolean).join(' · ')}
                      </small>
                    </button>
                    {#if item.labels?.length}
                      <span class="import-row-labels">
                        {#each item.labels.slice(0, 4) as label}
                          <button type="button" onclick={() => (importLabelFilter = label)}>{label}</button>
                        {/each}
                        {#if item.labels.length > 4}<em>+{item.labels.length - 4}</em>{/if}
                      </span>
                    {/if}
                  </div>
                  <span class="import-badge {itemStatus}">{importStatusLabel(itemStatus)}</span>
                  <button type="button" class="import-expand" onclick={() => toggleImportExpanded(item)} aria-label="Toggle import details">{expanded ? '⌃' : '⌄'}</button>
                </div>
                {#if expanded}
                  <div class="import-preview">
                    {#if item.blockedReason}<div class="import-blocked-reason">{item.blockedReason}</div>{/if}
                    {#if itemStatus === 'new'}
                      <div class="import-preview-note">This item will be created in the local portfolio.</div>
                    {:else if itemStatus === 'up_to_date'}
                      <div class="import-preview-note">No GitLab changes have been detected since the last import.</div>
                    {/if}
                    {#if item.diffs?.length}
                      <div class="import-diff-list">
                        {#each item.diffs as diff}
                          <div class="import-diff-row">
                            <b>{diff.field}</b>
                            <span><small>LOCAL</small>{diff.local || '∅'}</span>
                            <span><small>GITLAB</small>{diff.remote || '∅'}</span>
                          </div>
                        {/each}
                      </div>
                    {/if}
                    <div class="import-preview-actions">
                      {#if item.webUrl}<a href={item.webUrl} target="_blank" rel="noreferrer">Open in GitLab</a>{/if}
                      {#if item.localId}<span>Local: {item.localId}</span>{/if}
                    </div>
                  </div>
                {/if}
              </div>
            {/each}
          {:else}
            <div class="description empty">{importLoading ? 'Loading GitLab items…' : 'No items match the current filter.'}</div>
          {/each}
        </div>

        <div class="drawer-actions">
          {#if importHasNextPage}
            <button type="button" class="secondary-action" onclick={() => loadRemoteItems(false)} disabled={importLoading}>Load more</button>
          {/if}
          <button type="button" class="primary-action" onclick={runSelectedImport} disabled={!importSelected.length || importLoading}>
            Import / refresh {importSelected.length || ''}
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
            <div><dt>ID</dt><dd>{selectedMilestone.id}</dd></div>
            <div><dt>Slug</dt><dd>{selectedMilestone.slug}</dd></div>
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

          {#if panelError}<div class="crud-error">{panelError}</div>{/if}
          {#if selectedMilestone.totalItems}
            <div class="crud-guard">Delete is protected while {selectedMilestone.totalItems} work item{selectedMilestone.totalItems === 1 ? '' : 's'} reference this milestone.</div>
          {/if}

          <div class="drawer-actions">
            <button class="secondary-action" onclick={() => showMilestoneForm(selectedMilestone)}>Edit</button>
            <button class="danger-action" onclick={() => deleteMilestone(selectedMilestone)} disabled={selectedMilestone.totalItems > 0}>Delete</button>
          </div>

          {#if selectedMilestone.remote?.url}
            <button class="remote" onclick={() => window.open(selectedMilestone.remote.url, '_blank', 'noopener,noreferrer')}>Open in GitLab ↗</button>
          {/if}
        {/if}

      {:else if panel === 'milestone-create' || panel === 'milestone-edit'}
        {@const editingMilestone = panel === 'milestone-edit' && selectedMilestone}
        <div class="kind">{editingMilestone ? 'milestone edit' : 'milestone create'}</div>
        <h2>{editingMilestone ? `Edit ${selectedMilestone.title}` : 'Create milestone'}</h2>

        <form class="item-form" onsubmit={(event) => { event.preventDefault(); saveMilestone(); }}>
          {#if editingMilestone}
            <label>ID<input value={selectedMilestone.id} disabled></label>
          {/if}
          <label>Title<input required bind:value={milestoneDraft.title} placeholder="Release 2.0"></label>
          <label>Slug <small>{editingMilestone ? 'changing it renames the Markdown file' : 'optional'}</small>
            <input bind:value={milestoneDraft.slug} placeholder="release-2-0">
          </label>

          <div class="form-row">
            <label>State
              <select bind:value={milestoneDraft.state}>
                <option value="active">Active</option>
                <option value="closed">Closed</option>
              </select>
            </label>
            <label>Start date<input type="date" bind:value={milestoneDraft.startDate}></label>
          </div>
          <label>Due date<input type="date" bind:value={milestoneDraft.dueDate}></label>

          <div class="markdown-editor">
            <div class="editor-head">
              <b>Description</b>
              <button type="button" onclick={() => (editorPreview = !editorPreview)}>
                {editorPreview ? 'Edit Markdown' : 'Preview'}
              </button>
            </div>
            {#if editorPreview}
              <div class="markdown-preview markdown-body">{@html renderMarkdown(milestoneDraft.description)}</div>
            {:else}
              <textarea rows="14" bind:value={milestoneDraft.description}></textarea>
            {/if}
          </div>

          {#if panelError}<div class="form-error">{panelError}</div>{/if}
          <div class="drawer-actions">
            <button type="button" class="secondary-action"
              onclick={() => editingMilestone ? selectMilestone(selectedMilestone) : closeDrawer()}>Cancel</button>
            <button type="submit" class="primary-action">{editingMilestone ? 'Save' : 'Create milestone'}</button>
          </div>
        </form>

      {:else if panel === 'sync'}
        <div class="kind">sync</div>
        <h2>GitLab reconciliation</h2>

        {#if panelError}
          <div class="sync-apply-error">{panelError}</div>
        {/if}

        {#if !syncPlan}
          {#if !panelError}<div class="description loading">Calculating three-way diff…</div>{/if}
        {:else}
          {@const changes = syncAllChanges()}
          {@const collectionChanges = syncCollectionChanges()}
          {@const totalChanges = changes.length + collectionChanges.length}
          {@const conflicts = syncConflicts()}
          {@const unresolved = unresolvedSyncConflicts()}
          {@const resolvedCount = conflicts.length - unresolved.length}
          {@const regularChanges = changes.filter((change) => change.action !== 'conflict')}

          <div class="sync-plan-meta">
            <span>{syncPlan.remote || 'GitLab'}</span>
            <span>revision {syncPlan.revision}</span>
            <label class="sync-source-choice">Source
              <select bind:value={syncSource}>
                <option value="auto">Automatic</option>
                <option value="local">Force local → GitLab</option>
                <option value="gitlab">Force GitLab → local</option>
              </select>
            </label>
            <button type="button" onclick={showSyncPlan}>Recalculate</button>
          </div>

          <div class="sync-summary-grid">
            <div><b>{totalChanges}</b><span>changes</span></div>
            <div class:attention={conflicts.length > 0}><b>{conflicts.length}</b><span>conflicts</span></div>
            <div class:attention={unresolved.length > 0} class:ok={unresolved.length === 0}>
              <b>{unresolved.length}</b><span>unresolved</span>
            </div>
          </div>

          {#if conflicts.length}
            <div class="sync-conflict-toolbar">
              <div>
                <b>{conflicts.length} conflict{conflicts.length === 1 ? '' : 's'}</b>
                <small>{resolvedCount} resolved · {unresolved.length} remaining</small>
              </div>
              <div class="sync-bulk-actions">
                <button type="button" onclick={() => resolveAllSyncConflicts('local')}>Keep all local</button>
                <button type="button" onclick={() => resolveAllSyncConflicts('remote')}>Take all GitLab</button>
                <button type="button" onclick={clearSyncResolutions} disabled={!resolvedCount}>Clear</button>
              </div>
            </div>

            <div class="sync-conflicts">
              {#each conflicts as change (change.id)}
                {@const decision = syncConflictDecision(change.id)}
                {@const expanded = syncExpanded[change.id] !== false}
                <section class="sync-conflict-card" class:unresolved={!decision} class:resolved={!!decision} class:local={decision === 'local'} class:remote={decision === 'remote'}>
                  <button type="button" class="sync-conflict-head" onclick={() => toggleSyncConflict(change.id)}>
                    <span class="sync-symbol">!</span>
                    <span class="sync-conflict-title">
                      <b>{change.title}</b>
                      <small>{change.kind} · {change.id} · {syncStateDiffs(change).length} field(s)</small>
                    </span>
                    <span class="sync-resolution-badge" class:unresolved={!decision} class:local={decision === 'local'} class:remote={decision === 'remote'}>
                      {decision === 'local' ? 'Keep local' : decision === 'remote' ? 'Take GitLab' : 'Decision required'}
                    </span>
                    <span class="sync-expand">{expanded ? '⌃' : '⌄'}</span>
                  </button>

                  {#if expanded}
                    <div class="sync-conflict-body">
                      <div class="sync-resolution-actions">
                        <button
                          type="button"
                          class="sync-resolution local"
                          class:selected={decision === 'local'}
                          onclick={() => setSyncResolution(change.id, 'local')}
                        >
                          <span>←</span>
                          <b>Keep local</b>
                          <small>Push local Markdown to GitLab</small>
                        </button>
                        <button
                          type="button"
                          class="sync-resolution remote"
                          class:selected={decision === 'remote'}
                          onclick={() => setSyncResolution(change.id, 'remote')}
                        >
                          <span>→</span>
                          <b>Take GitLab</b>
                          <small>Replace local Markdown with GitLab</small>
                        </button>
                      </div>

                      <div class="sync-diff-list">
                        {#each syncStateDiffs(change) as diff}
                          <div class="sync-diff-field">
                            <div class="sync-diff-field-name">{syncFieldLabel(diff.field)}</div>
                            <div class="sync-diff-grid">
                              <div class="sync-diff-side local">
                                <span class="sync-diff-side-label">LOCAL</span>
                                {#if !String(diff.local ?? '').trim()}
                                  <span class="sync-empty-value">∅</span>
                                {:else if diff.field === 'description'}
                                  <div class="sync-diff-markdown markdown-body">{@html renderMarkdown(diff.local)}</div>
                                {:else if diff.field === 'labels' || diff.field === 'assignees'}
                                  <div class="sync-value-chips">
                                    {#each syncCommaValues(diff.local) as value}<span>{value}</span>{/each}
                                  </div>
                                {:else}
                                  <div class="sync-value-text">{diff.local}</div>
                                {/if}
                              </div>
                              <div class="sync-diff-side remote">
                                <span class="sync-diff-side-label">GITLAB</span>
                                {#if !String(diff.remote ?? '').trim()}
                                  <span class="sync-empty-value">∅</span>
                                {:else if diff.field === 'description'}
                                  <div class="sync-diff-markdown markdown-body">{@html renderMarkdown(diff.remote)}</div>
                                {:else if diff.field === 'labels' || diff.field === 'assignees'}
                                  <div class="sync-value-chips">
                                    {#each syncCommaValues(diff.remote) as value}<span>{value}</span>{/each}
                                  </div>
                                {:else}
                                  <div class="sync-value-text">{diff.remote}</div>
                                {/if}
                              </div>
                            </div>
                          </div>
                        {/each}
                      </div>
                    </div>
                  {/if}
                </section>
              {/each}
            </div>
          {/if}

          {#if collectionChanges.length}
            <div class="sync-section-title">Tracked collections <span>{collectionChanges.length}</span></div>
            <div class="sync-collection-list">
              {#each collectionChanges as change (change.id)}
                <div class="sync-collection-change {change.action}">
                  <span class="sync-symbol">{actionSymbol(change.action)}</span>
                  <div class="sync-change-main">
                    <b>{change.member?.title || `${change.member?.projectPath || ''}#${change.member?.iid || ''}`}</b>
                    <small>
                      {change.action === 'import'
                        ? 'IMPORT'
                        : change.action === 'missing_remote'
                          ? 'MISSING REMOTE'
                          : 'REMOTE MEMBERSHIP'}
                      · {change.collectionKind} {change.collectionTitle || change.collectionId}
                    </small>
                    <div class="sync-collection-meta">
                      {[change.member?.projectPath, change.member?.iid ? `#${change.member.iid}` : '', change.member?.state, change.member?.localId ? `local ${change.member.localId}` : ''].filter(Boolean).join(' · ')}
                    </div>
                    {#if change.reason}<div class="sync-collection-reason"><b>{change.action === 'blocked' ? 'Why:' : 'Details:'}</b> {change.reason}</div>{/if}
                    {#if change.blockedHint}<div class="sync-blocked-hint"><b>How to fix:</b> {change.blockedHint}</div>{/if}
                  </div>
                </div>
              {/each}
            </div>
          {/if}

          {#if regularChanges.length}
            <div class="sync-section-title">Other changes <span>{regularChanges.length}</span></div>
            <div class="sync-list">
              {#each regularChanges as change (change.id)}
                <div class="sync-change {change.action}">
                  <span class="sync-symbol">{actionSymbol(change.action)}</span>
                  <div class="sync-change-main">
                    <b>{change.title}</b>
                    <small>{change.kind} · {change.action}{change.fields?.length ? ` · ${change.fields.join(', ')}` : ''}</small>
                    {#if change.blockedReason}<div class="sync-blocked-reason"><b>Why:</b> {change.blockedReason}</div>{/if}
                    {#if change.blockedHint}<div class="sync-blocked-hint"><b>How to fix:</b> {change.blockedHint}</div>{/if}

                    {#if change.action === 'blocked' && change.blockedDependency}
                      <div class="sync-repair-actions">
                        <button type="button" class:selected={syncSourceOverrides[change.id] === 'gitlab'} onclick={() => forceSyncItem(change.id, 'gitlab')}>
                          Take GitLab + import dependency
                        </button>
                        <button type="button" class:selected={syncDependencyResolutions[change.id]?.[change.blockedDependency]?.action === 'detach'} onclick={() => detachBlockedDependency(change)}>
                          Detach {change.blockedDependency}
                        </button>
                        <button type="button" class:selected={syncDependencyResolutions[change.id]?.[change.blockedDependency]?.action === 'replace'} onclick={() => replaceBlockedDependency(change)}>
                          Replace…
                        </button>
                        {#if syncRepairLabel(change)}<small>Selected: {syncRepairLabel(change)}</small>{/if}
                      </div>
                    {/if}

                    {#if change.diffs?.length}
                      <details class="sync-nonconflict-details">
                        <summary>View {change.diffs.length} field difference{change.diffs.length === 1 ? '' : 's'}</summary>
                        <div class="sync-diff-list">
                          {#each change.diffs as diff}
                            <div class="sync-diff-field">
                              <div class="sync-diff-field-name">{syncFieldLabel(diff.field)}</div>
                              <div class="sync-diff-grid">
                                <div class="sync-diff-side local">
                                  <span class="sync-diff-side-label">LOCAL</span>
                                  <div class="sync-value-text">{diff.local || '∅'}</div>
                                </div>
                                <div class="sync-diff-side remote">
                                  <span class="sync-diff-side-label">GITLAB</span>
                                  <div class="sync-value-text">{diff.remote || '∅'}</div>
                                </div>
                              </div>
                            </div>
                          {/each}
                        </div>
                      </details>
                    {/if}
                  </div>
                </div>
              {/each}
            </div>
          {/if}

          {#if !totalChanges}
            <div class="description empty">Local Markdown and GitLab are already synchronized.</div>
          {:else}
            <div class="sync-apply-bar">
              <div>
                {#if unresolved.length}
                  <b>Decisions required</b>
                  <small>Every conflict must be resolved before apply.</small>
                {:else}
                  <b>Ready to synchronize</b>
                  <small>{resolvedCount ? `${resolvedCount} conflict decision${resolvedCount === 1 ? '' : 's'} will be applied.` : 'No conflicts require a decision.'}</small>
                {/if}
              </div>
              <button type="button" class="primary-action" onclick={applySync} disabled={unresolved.length > 0}>
                {unresolved.length
                  ? `Resolve ${unresolved.length} conflict${unresolved.length === 1 ? '' : 's'} to apply`
                  : `Apply ${totalChanges} change${totalChanges === 1 ? '' : 's'}`}
              </button>
            </div>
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
			<div><dt>Phase</dt><dd>{activeOperation.phase || activeOperation.status}{activeOperation.phaseCount ? ` · ${activeOperation.phaseIndex}/${activeOperation.phaseCount}` : ''}</dd></div>
			<div><dt>Progress</dt><dd>{activeOperation.phaseTotal ? `${activeOperation.current}/${activeOperation.phaseTotal}` : `${activeOperation.progress}/${activeOperation.total || '—'}`}</dd></div>
          </dl>
          {#if activeOperation.total}
			<div class="operation-progress overall"><i style={`width:${Math.min(100, Math.round((activeOperation.progress / activeOperation.total) * 100))}%`}></i></div>
		  {/if}
		  {#if activeOperation.phaseTotal}
			<div class:indeterminate={activeOperation.indeterminate} class="operation-progress phase"><i style={`width:${activeOperation.indeterminate ? 35 : Math.min(100, Math.round((activeOperation.current / activeOperation.phaseTotal) * 100))}%`}></i></div>
          {/if}
          {#if activeOperation.message}<div class="description">{activeOperation.message}</div>{/if}
		  {#if activeOperation.itemTitle}<div class="operation-current-item"><b>{activeOperation.itemTitle}</b>{activeOperation.itemId ? ` · ${activeOperation.itemId}` : ''}</div>{/if}
          {#if activeOperation.error}<div class="description error">{activeOperation.error}</div>{/if}
          {#if activeOperation.result}
            {#if String(activeOperation.kind || '').startsWith('import.')}
              <div class="import-result-summary">
                <div><b>{activeOperation.result.imported ?? 0}</b><span>Imported</span></div>
                <div><b>{activeOperation.result.updated ?? 0}</b><span>Updated</span></div>
                <div><b>{activeOperation.result.skipped ?? 0}</b><span>Skipped</span></div>
                <div class:error={(activeOperation.result.failed ?? 0) > 0}><b>{activeOperation.result.failed ?? 0}</b><span>Failed</span></div>
              </div>
              {#if activeOperation.result.errors?.length}
                <div class="import-result-list errors">
                  <div class="import-result-title">Failures</div>
                  {#each activeOperation.result.errors as error}
                    <div class="import-result-row"><b>{error.reference}</b><span>{error.error}</span></div>
                  {/each}
                </div>
              {/if}
              {#if activeOperation.result.items?.length}
                <details class="import-result-list">
                  <summary>{activeOperation.result.items.length} processed result(s)</summary>
                  {#each activeOperation.result.items as result}
                    <div class="import-result-row"><b>{result.title || result.localId}</b><span>{result.action} · {result.kind}{result.localId ? ` · ${result.localId}` : ''}</span></div>
                  {/each}
                </details>
              {/if}
              <div class="drawer-actions">
                <button type="button" class="secondary-action" onclick={returnToImportInbox}>Back to import inbox</button>
                {#if activeOperation.result.errors?.length && importLastKind === importKind}
                  <button type="button" class="primary-action" onclick={retryFailedImport}>Retry failures</button>
                {/if}
              </div>
            {:else}
              {#if activeOperation.result.blockedItems?.length}
                <div class="sync-section-title">Blocked items <span>{activeOperation.result.blockedItems.length}</span></div>
                <div class="sync-list">
                  {#each activeOperation.result.blockedItems as item}
                    <div class="sync-change blocked">
                      <span class="sync-symbol">!</span>
                      <div class="sync-change-main">
                        <b>{item.title || item.id}</b>
                        <small>{item.kind} · {item.id}</small>
                        <div class="sync-blocked-reason"><b>Why:</b> {item.reason}</div>
                        {#if item.hint}<div class="sync-blocked-hint"><b>How to fix:</b> {item.hint}</div>{/if}
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
              {#if activeOperation.result.failedItems?.length}
                <div class="sync-section-title">Failed items <span>{activeOperation.result.failedItems.length}</span></div>
                <div class="sync-list">
                  {#each activeOperation.result.failedItems as item}
                    <div class="sync-change blocked">
                      <span class="sync-symbol">✕</span>
                      <div class="sync-change-main">
                        <b>{item.title || item.id}</b>
                        <small>{item.action} · {item.kind} · {item.id}{item.retryable ? ' · temporary, sync again' : ''}</small>
                        <div class="sync-blocked-reason"><b>Error:</b> {item.error}</div>
                        {#if item.hint}<div class="sync-blocked-hint"><b>How to fix:</b> {item.hint}</div>{/if}
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
              <pre class="operation-result">{JSON.stringify(activeOperation.result, null, 2)}</pre>
            {/if}
          {/if}
        {/if}
      {/if}
    </aside>
  </main>
</div>

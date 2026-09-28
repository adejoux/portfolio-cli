<script>
  import FacetCombobox from './FacetCombobox.svelte';
  import LabelFacet from './LabelFacet.svelte';
  import ClickableLabels from './ClickableLabels.svelte';

  let { data = {}, query = '', onopen = () => {} } = $props();

  let mode = $state('squads');
  let projectFilter = $state('');
  let milestoneFilter = $state('');
  let statusFilter = $state('');
  let stateFilter = $state('');
  let assigneeFilter = $state('');
  let labelFilters = $state([]);
  let labelMode = $state('any');
  let squadLabels = $state(loadSquadLabels());
  let squadConfigOpen = $state(false);
  let displayDensity = $state(loadDisplayPreference('density', ['compact', 'comfortable', 'large'], 'comfortable'));
  let cardWidth = $state(loadDisplayPreference('cardWidth', ['narrow', 'standard', 'wide'], 'standard'));
  let matrixRows = $state('project');
  let matrixColumns = $state('status');

  const matrixDimensions = [
    ['project', 'Project'],
    ['milestone', 'Milestone'],
    ['status', 'Status'],
    ['state', 'State'],
    ['assignee', 'Assignee'],
    ['label', 'Label'],
    ['kind', 'Kind'],
  ];

  const knownCommitments = new Set(['committed', 'candidate', 'stretch']);

  function loadSquadLabels() {
    try {
      const value = JSON.parse(localStorage.getItem('portfolio.visualize.squadLabels') || '[]');
      return Array.isArray(value) ? value.filter((label) => typeof label === 'string') : [];
    } catch {
      return [];
    }
  }

  function loadDisplayPreference(name, allowed, fallback) {
    const value = localStorage.getItem(`portfolio.visualize.${name}`) || '';
    return allowed.includes(value) ? value : fallback;
  }

  $effect(() => {
    localStorage.setItem('portfolio.visualize.squadLabels', JSON.stringify(squadLabels));
    localStorage.setItem('portfolio.visualize.density', displayDensity);
    localStorage.setItem('portfolio.visualize.cardWidth', cardWidth);
  });

  function parseQAPLabel(label) {
    const match = String(label || '').match(/^(\d{4}-qap(\d+))::([^:]+)$/i);
    if (!match) return null;
    return {
      period: match[1].toLowerCase(),
      year: Number(match[1].slice(0, 4)),
      sequence: Number(match[2]),
      commitment: match[3].toLowerCase(),
      label,
    };
  }

  function qapEntries(item) {
    return (item.labels ?? []).map(parseQAPLabel).filter(Boolean);
  }

  function squadDisplayName(label) {
    if (label === '__unassigned__') return 'Unassigned';
    if (label === '__multiple__') return 'Multiple squads';
    const parts = label.split('::');
    return parts.length > 1 ? parts.slice(1).join('::') : label;
  }

  function itemSquadKey(item) {
    const matches = squadLabels.filter((label) => (item.labels ?? []).includes(label));
    if (!matches.length) return '__unassigned__';
    if (matches.length > 1) return '__multiple__';
    return matches[0];
  }

  function applyLabelFilter(label) {
    labelFilters = [label];
    labelMode = 'any';
  }

  function squadLabelOptions() {
    return (data.dimensions?.label ?? [])
      .filter((option) => !parseQAPLabel(option.value))
      .map((option) => ({
        value: option.value,
        label: option.label,
        count: option.total,
        selected: squadLabels.includes(option.value),
      }))
      .sort((a, b) => {
        if (a.selected !== b.selected) return a.selected ? -1 : 1;
        if (a.count !== b.count) return b.count - a.count;
        return a.label.localeCompare(b.label, undefined, {sensitivity: 'base'});
      });
  }

  function searchValues(item) {
    return [
      item.title, item.kind, item.projectName, item.milestoneName, item.state, item.status,
      ...(item.labels ?? []),
      ...(item.assignees ?? []).flatMap((assignee) => [assignee.name, assignee.username]),
    ].filter(Boolean);
  }

  function matchesFilters(item, excludeFacet = '') {
    const needle = query.trim().toLowerCase();
    if (needle && !searchValues(item).join(' ').toLowerCase().includes(needle)) return false;
    if (excludeFacet !== 'project' && projectFilter && !dimensionValues(item, 'project').includes(projectFilter)) return false;
    if (excludeFacet !== 'milestone' && milestoneFilter && !dimensionValues(item, 'milestone').includes(milestoneFilter)) return false;
    if (excludeFacet !== 'status' && statusFilter && !dimensionValues(item, 'status').includes(statusFilter)) return false;
    if (excludeFacet !== 'state' && stateFilter && !dimensionValues(item, 'state').includes(stateFilter)) return false;
    if (excludeFacet !== 'assignee' && assigneeFilter && !dimensionValues(item, 'assignee').includes(assigneeFilter)) return false;
    if (excludeFacet !== 'label' && labelFilters.length) {
      const labels = dimensionValues(item, 'label');
      const matches = labelMode === 'all'
        ? labelFilters.every((label) => labels.includes(label))
        : labelFilters.some((label) => labels.includes(label));
      if (!matches) return false;
    }
    return true;
  }

  function visibleItems() {
    return (data.items ?? []).filter((item) => matchesFilters(item));
  }

  function activeFilterCount() {
    return [projectFilter, milestoneFilter, statusFilter, stateFilter, assigneeFilter, ...labelFilters].filter(Boolean).length;
  }

  function clearFilters() {
    projectFilter = '';
    milestoneFilter = '';
    statusFilter = '';
    stateFilter = '';
    assigneeFilter = '';
    labelFilters = [];
    labelMode = 'any';
  }

  function itemProgress(items) {
    if (!items.length) return 0;
    return Math.round(items.filter((item) => item.closed).length * 100 / items.length);
  }

  function itemWeight(items) {
    return items.reduce((sum, item) => sum + (item.weight ?? 0), 0);
  }

  function isBlocked(item) {
    return [item.status, item.state].some((value) => String(value || '').toLowerCase() === 'blocked');
  }

  function buildSquadGroup(key, items) {
    const epicByID = new Map((data.items ?? []).filter((item) => item.kind === 'epic').map((item) => [item.id, item]));
    const branches = new Map();
    const loose = [];
    for (const item of items) {
      if (item.kind === 'epic') {
        if (!branches.has(item.id)) branches.set(item.id, {epic: item, issues: [], contextOnly: false});
        continue;
      }
      const epic = epicByID.get(item.parentId);
      if (!epic) {
        loose.push(item);
        continue;
      }
      if (!branches.has(epic.id)) branches.set(epic.id, {epic, issues: [], contextOnly: !items.includes(epic)});
      branches.get(epic.id).issues.push(item);
    }
    return {
      key,
      label: squadDisplayName(key),
      sourceLabel: key.startsWith('__') ? '' : key,
      items,
      epics: [...branches.values()].sort((a, b) => a.epic.title.localeCompare(b.epic.title)),
      loose: loose.sort((a, b) => a.title.localeCompare(b.title)),
      progress: itemProgress(items),
      weight: itemWeight(items),
      blocked: items.filter(isBlocked).length,
    };
  }

  function squadGroups() {
    const grouped = new Map(squadLabels.map((label) => [label, []]));
    grouped.set('__unassigned__', []);
    grouped.set('__multiple__', []);
    for (const item of visibleItems()) {
      const key = itemSquadKey(item);
      if (!grouped.has(key)) grouped.set(key, []);
      grouped.get(key).push(item);
    }
    return [...grouped.entries()]
      .map(([key, items]) => buildSquadGroup(key, items))
      .filter((group) => group.items.length || (!group.key.startsWith('__') && squadLabels.includes(group.key)))
      .sort((a, b) => {
        const aSpecial = a.key.startsWith('__');
        const bSpecial = b.key.startsWith('__');
        if (aSpecial !== bSpecial) return aSpecial ? 1 : -1;
        return a.label.localeCompare(b.label, undefined, {sensitivity: 'base'});
      });
  }

  function qapPeriods() {
    const periods = new Map();
    for (const item of visibleItems()) {
      for (const entry of qapEntries(item)) periods.set(entry.period, entry);
    }
    return [...periods.values()].sort((a, b) => a.year - b.year || a.sequence - b.sequence);
  }

  function qapItems(group, period) {
    return group.items.filter((item) => qapEntries(item).some((entry) => entry.period === period));
  }

  function qapCell(group, period) {
    const items = qapItems(group, period);
    const labels = [...new Set(items.flatMap((item) => qapEntries(item)
      .filter((entry) => entry.period === period)
      .map((entry) => entry.label)))];
    return {
      items,
      labels,
      total: items.length,
      progress: itemProgress(items),
      weight: itemWeight(items),
      blocked: items.filter(isBlocked).length,
    };
  }

  function qapAnomalies() {
    const anomalies = {missing: [], multiplePeriods: [], conflictingCommitments: [], unknownCommitments: []};
    for (const item of visibleItems()) {
      const entries = qapEntries(item);
      if (!entries.length) anomalies.missing.push(item);
      if (new Set(entries.map((entry) => entry.period)).size > 1) anomalies.multiplePeriods.push(item);
      const commitmentsByPeriod = new Map();
      for (const entry of entries) {
        if (!commitmentsByPeriod.has(entry.period)) commitmentsByPeriod.set(entry.period, new Set());
        commitmentsByPeriod.get(entry.period).add(entry.commitment);
        if (!knownCommitments.has(entry.commitment)) anomalies.unknownCommitments.push(item);
      }
      if ([...commitmentsByPeriod.values()].some((values) => values.size > 1)) anomalies.conflictingCommitments.push(item);
    }
    anomalies.unknownCommitments = [...new Map(anomalies.unknownCommitments.map((item) => [item.id, item])).values()];
    return anomalies;
  }

  function treeGroups() {
    const items = visibleItems();
    const issues = items.filter((item) => item.kind === 'issue');
    const epics = data.items ?? [];
    const epicByID = new Map(epics.filter((item) => item.kind === 'epic').map((item) => [item.id, item]));
    const groups = [];
    for (const project of data.projects ?? []) {
      if (projectFilter && project.id !== projectFilter) continue;
      const projectIssues = issues.filter((item) => item.projectId === project.id);
      if (!projectIssues.length && (query || activeFilterCount())) continue;
      const grouped = new Map();
      const loose = [];
      for (const issue of projectIssues) {
        const epic = epicByID.get(issue.parentId);
        if (!epic) {
          loose.push(issue);
          continue;
        }
        if (!grouped.has(epic.id)) grouped.set(epic.id, { epic, issues: [] });
        grouped.get(epic.id).issues.push(issue);
      }
      groups.push({
        ...project,
        epics: [...grouped.values()].sort((a, b) => a.epic.title.localeCompare(b.epic.title)),
        loose,
        visibleTotal: projectIssues.length,
        visibleProgress: itemProgress(projectIssues),
      });
    }
    const attachedEpicIDs = new Set(groups.flatMap((group) => group.epics.map((entry) => entry.epic.id)));
    const orphanEpics = items.filter((item) => item.kind === 'epic' && !attachedEpicIDs.has(item.id));
    if (orphanEpics.length && !projectFilter) {
      groups.unshift({ id: '__global__', label: 'Global epics', epics: orphanEpics.map((epic) => ({epic, issues: []})), loose: [], visibleTotal: orphanEpics.length, visibleProgress: itemProgress(orphanEpics) });
    }
    return groups;
  }

  function dateNumber(value) {
    if (!value) return null;
    const parsed = Date.parse(`${value}T00:00:00Z`);
    return Number.isFinite(parsed) ? Math.floor(parsed / 86400000) : null;
  }

  function roadmap() {
    const items = visibleItems();
    const milestones = (data.milestones ?? []).map((milestone) => ({
      ...milestone,
      items: items.filter((item) => item.milestoneId === milestone.id),
      start: dateNumber(milestone.startDate || milestone.dueDate),
      due: dateNumber(milestone.dueDate || milestone.startDate),
    })).filter((milestone) => milestone.items.length || (!query && !activeFilterCount()));
    const dated = milestones.filter((milestone) => milestone.start !== null || milestone.due !== null);
    const now = Math.floor(Date.now() / 86400000);
    const values = dated.flatMap((milestone) => [milestone.start, milestone.due]).filter((value) => value !== null);
    const min = values.length ? Math.min(...values, now) : now - 30;
    const max = values.length ? Math.max(...values, now) : now + 90;
    const span = Math.max(1, max - min);
    for (const milestone of milestones) {
      const start = milestone.start ?? min;
      const due = milestone.due ?? start;
      milestone.left = Math.max(0, Math.min(100, (start - min) * 100 / span));
      milestone.width = Math.max(2, Math.min(100 - milestone.left, (Math.max(start, due) - start + 1) * 100 / span));
    }
    return {
      milestones,
      unscheduled: items.filter((item) => !item.milestoneId),
      today: Math.max(0, Math.min(100, (now - min) * 100 / span)),
      startLabel: new Date(min * 86400000).toISOString().slice(0, 10),
      endLabel: new Date(max * 86400000).toISOString().slice(0, 10),
    };
  }

  function dimensionValues(item, dimension) {
    switch (dimension) {
      case 'project': return [item.projectId || '__none__'];
      case 'milestone': return [item.milestoneId || '__none__'];
      case 'status': return [item.status || '__none__'];
      case 'state': return [item.state || '__none__'];
      case 'kind': return [item.kind || '__none__'];
      case 'assignee': return item.assignees?.length ? item.assignees.map((value) => value.username) : ['__none__'];
      case 'label': return item.labels?.length ? item.labels : ['__none__'];
      default: return ['__none__'];
    }
  }

  function dimensionLabel(name, value) {
    const option = (data.dimensions?.[name] ?? []).find((candidate) => candidate.value === value);
    if (option?.label) return option.label;
    if (value !== '__none__') return value;
    if (name === 'project') return 'No project';
    if (name === 'milestone') return 'No milestone';
    if (name === 'status') return 'No status';
    if (name === 'state') return 'No state';
    if (name === 'assignee') return 'Unassigned';
    if (name === 'label') return 'No label';
    return 'None';
  }

  function facetOptions(name) {
    let base = (data.items ?? []).filter((item) => matchesFilters(item, name));
    if (name === 'label' && labelMode === 'all' && labelFilters.length) {
      base = base.filter((item) => {
        const labels = dimensionValues(item, 'label');
        return labelFilters.every((label) => labels.includes(label));
      });
    }
    const counts = new Map();
    for (const item of base) {
      for (const value of new Set(dimensionValues(item, name))) {
        counts.set(value, (counts.get(value) ?? 0) + 1);
      }
    }
    const selectedValues = name === 'label' ? labelFilters : [
      name === 'project' ? projectFilter :
      name === 'milestone' ? milestoneFilter :
      name === 'status' ? statusFilter :
      name === 'state' ? stateFilter : assigneeFilter,
    ].filter(Boolean);
    for (const selected of selectedValues) {
      if (!counts.has(selected)) counts.set(selected, 0);
    }
    return [...counts.entries()]
      .map(([value, count]) => ({
        value,
        label: dimensionLabel(name, value),
        count,
        selected: selectedValues.includes(value),
      }))
      .sort((a, b) => {
        if (a.selected !== b.selected) return a.selected ? -1 : 1;
        if (a.count !== b.count) return b.count - a.count;
        return a.label.localeCompare(b.label, undefined, {sensitivity: 'base'});
      });
  }

  function dimensionBins(name) {
    const counts = new Map();
    for (const item of visibleItems()) {
      for (const value of new Set(dimensionValues(item, name))) {
        counts.set(value, (counts.get(value) ?? 0) + 1);
      }
    }
    return [...counts.entries()]
      .map(([value, total]) => ({value, label: dimensionLabel(name, value), total}))
      .sort((a, b) => b.total - a.total || a.label.localeCompare(b.label));
  }

  function matrixCell(row, column) {
    const items = visibleItems().filter((item) =>
      dimensionValues(item, matrixRows).includes(row.value) && dimensionValues(item, matrixColumns).includes(column.value)
    );
    return {
      items,
      total: items.length,
      closed: items.filter((item) => item.closed).length,
      weight: items.reduce((sum, item) => sum + (item.weight ?? 0), 0),
      progress: itemProgress(items),
    };
  }

</script>

<section
  class="visualizations"
  class:viz-compact={displayDensity === 'compact'}
  class:viz-comfortable={displayDensity === 'comfortable'}
  class:viz-large={displayDensity === 'large'}
  class:cards-narrow={cardWidth === 'narrow'}
  class:cards-standard={cardWidth === 'standard'}
  class:cards-wide={cardWidth === 'wide'}
>
  <div class="visualization-toolbar">
    <div>
      <span class="eyebrow">Portfolio explorer</span>
      <h2>Visualize</h2>
      <p>{visibleItems().length} of {data.items?.length ?? 0} work items · revision {data.revision ?? '—'}</p>
    </div>
    <div class="visualization-actions">
      <div class="display-controls">
        <label>Density
          <select bind:value={displayDensity}>
            <option value="compact">Compact</option>
            <option value="comfortable">Comfortable</option>
            <option value="large">Large</option>
          </select>
        </label>
        <label>Cards
          <select bind:value={cardWidth}>
            <option value="narrow">Narrow</option>
            <option value="standard">Standard</option>
            <option value="wide">Wide</option>
          </select>
        </label>
      </div>
      <div class="visualization-modes">
        <button class:active={mode === 'squads'} onclick={() => (mode = 'squads')}>Squads</button>
        <button class:active={mode === 'qap'} onclick={() => (mode = 'qap')}>QAP</button>
        <button class:active={mode === 'tree'} onclick={() => (mode = 'tree')}>Tree</button>
        <button class:active={mode === 'roadmap'} onclick={() => (mode = 'roadmap')}>Roadmap</button>
        <button class:active={mode === 'matrix'} onclick={() => (mode = 'matrix')}>Matrix</button>
      </div>
    </div>
  </div>

  <div class="visualization-filters">
    <FacetCombobox
      label="Project"
      placeholder="All projects"
      options={facetOptions('project')}
      value={projectFilter}
      onchange={(value) => (projectFilter = value)}
    />
    <label class="compact-filter">Status
      <select bind:value={statusFilter}>
        <option value="">All</option>
        {#each facetOptions('status') as option}<option value={option.value}>{option.label} · {option.count}</option>{/each}
      </select>
    </label>
    <label class="compact-filter">State
      <select bind:value={stateFilter}>
        <option value="">All</option>
        {#each facetOptions('state') as option}<option value={option.value}>{option.label} · {option.count}</option>{/each}
      </select>
    </label>
    <FacetCombobox
      label="Milestone"
      placeholder="All milestones"
      options={facetOptions('milestone')}
      value={milestoneFilter}
      onchange={(value) => (milestoneFilter = value)}
    />
    <LabelFacet
      options={facetOptions('label')}
      values={labelFilters}
      mode={labelMode}
      onchange={(values) => (labelFilters = values)}
      onmodechange={(value) => (labelMode = value)}
    />
    <FacetCombobox
      label="Assignee"
      placeholder="All assignees"
      options={facetOptions('assignee')}
      value={assigneeFilter}
      onchange={(value) => (assigneeFilter = value)}
    />
    <button class="clear-filters" onclick={clearFilters} disabled={!activeFilterCount()}>Clear filters</button>
  </div>

  {#if mode === 'squads' || mode === 'qap'}
    <section class="squad-configuration" class:open={squadConfigOpen || !squadLabels.length}>
      <header>
        <div>
          <span class="eyebrow">Label-based allocation</span>
          <b>Squad labels</b>
          <small>{squadLabels.length ? `${squadLabels.length} labels define squads` : 'Choose the labels that identify your squads'}</small>
        </div>
        <button onclick={() => (squadConfigOpen = !squadConfigOpen)}>{squadConfigOpen ? 'Done' : 'Configure'}</button>
      </header>
      {#if squadConfigOpen || !squadLabels.length}
        <div class="squad-config-body">
          <FacetCombobox
            label="Squad labels"
            hint="saved in this browser"
            placeholder="Select squad labels"
            options={squadLabelOptions()}
            values={squadLabels}
            multi={true}
            onchange={(values) => (squadLabels = values)}
          />
          <p>QAP labels such as <code>2026-qap4::committed</code> are detected automatically and excluded from this list.</p>
        </div>
      {:else}
        <ClickableLabels labels={squadLabels} selected={labelFilters} limit={0} onselect={applyLabelFilter} />
      {/if}
    </section>
  {/if}

  {#if mode === 'squads'}
    <div class="squad-board">
      {#each squadGroups() as group (group.key)}
        <section class="squad-column" class:special={group.key.startsWith('__')}>
          <header class="squad-header">
            <div>
              <span class="squad-icon">{group.key === '__multiple__' ? '⇄' : group.key === '__unassigned__' ? '○' : '◆'}</span>
              <span><b>{group.label}</b><small>{group.items.length} items · weight {group.weight}</small></span>
            </div>
            <div class="squad-kpis"><em>{group.progress}% done</em>{#if group.blocked}<strong>{group.blocked} blocked</strong>{/if}</div>
            <span class="squad-progress"><i style={`width:${group.progress}%`}></i></span>
          </header>

          <div class="squad-content">
            {#each group.epics as branch (branch.epic.id)}
              <article class="squad-epic" class:context-only={branch.contextOnly}>
                <div class="squad-item-heading">
                  <button class="item-open" onclick={() => onopen(branch.epic)}>
                    <span>◈</span><b>{branch.epic.title}</b>
                  </button>
                  <small>{branch.contextOnly ? 'Epic context' : `${branch.issues.length} issues · ${itemProgress(branch.issues)}%`}</small>
                </div>
                <ClickableLabels labels={branch.epic.labels ?? []} selected={labelFilters} limit={5} onselect={applyLabelFilter} />
                {#if branch.issues.length}
                  <div class="squad-issues">
                    {#each branch.issues as issue (issue.id)}
                      <article class:closed={issue.closed}>
                        <button class="item-open" onclick={() => onopen(issue)}><span>●</span><b>{issue.title}</b><small>{issue.status || issue.state}</small></button>
                        <ClickableLabels labels={issue.labels ?? []} selected={labelFilters} limit={4} onselect={applyLabelFilter} />
                      </article>
                    {/each}
                  </div>
                {/if}
              </article>
            {/each}

            {#if group.loose.length}
              <div class="squad-loose-title">Issues without a known epic</div>
              <div class="squad-issues loose">
                {#each group.loose as issue (issue.id)}
                  <article class:closed={issue.closed}>
                    <button class="item-open" onclick={() => onopen(issue)}><span>●</span><b>{issue.title}</b><small>{issue.status || issue.state}</small></button>
                    <ClickableLabels labels={issue.labels ?? []} selected={labelFilters} limit={4} onselect={applyLabelFilter} />
                  </article>
                {/each}
              </div>
            {/if}

            {#if !group.items.length}<div class="squad-empty">No item currently assigned.</div>{/if}
          </div>
        </section>
      {:else}
        <div class="visualization-empty">Configure at least one squad label to build the allocation board.</div>
      {/each}
    </div>
  {:else if mode === 'qap'}
    {@const anomalies = qapAnomalies()}
    <div class="qap-health">
      <div><span>No QAP</span><b>{anomalies.missing.length}</b></div>
      <div><span>Multiple periods</span><b>{anomalies.multiplePeriods.length}</b></div>
      <div><span>Conflicting commitments</span><b>{anomalies.conflictingCommitments.length}</b></div>
      <div><span>Unknown commitments</span><b>{anomalies.unknownCommitments.length}</b></div>
    </div>
    <div class="matrix-wrap qap-matrix-wrap">
      <table class="matrix-table qap-matrix">
        <thead>
          <tr><th>Squad</th>{#each qapPeriods() as period}<th>{period.period.toUpperCase()}</th>{/each}</tr>
        </thead>
        <tbody>
          {#each squadGroups() as group (group.key)}
            <tr>
              <th>{group.label}<small>{group.items.length} items</small></th>
              {#each qapPeriods() as period}
                {@const cell = qapCell(group, period.period)}
                <td class:empty={!cell.total}>
                  {#if cell.total}
                    <div class="qap-cell">
                      <button class="qap-total" onclick={() => cell.total === 1 && onopen(cell.items[0])} title={cell.items.map((item) => item.title).join('\n')}>
                        <b>{cell.total}</b><span>{cell.progress}% done</span><small>weight {cell.weight}{cell.blocked ? ` · ${cell.blocked} blocked` : ''}</small>
                      </button>
                      <ClickableLabels labels={cell.labels} selected={labelFilters} limit={0} onselect={applyLabelFilter} />
                    </div>
                  {:else}—{/if}
                </td>
              {/each}
            </tr>
          {:else}
            <tr><td class="visualization-empty" colspan={Math.max(1, qapPeriods().length + 1)}>Configure squad labels to build the QAP matrix.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else if mode === 'tree'}
    <div class="tree-view">
      {#each treeGroups() as group (group.id)}
        <details class="tree-project" open>
          <summary>
            <span class="tree-symbol">▣</span>
            <span><b>{group.label}</b><small>{group.visibleTotal} visible items</small></span>
            <span class="tree-progress"><i style={`width:${group.visibleProgress}%`}></i></span>
            <em>{group.visibleProgress}%</em>
          </summary>
          <div class="tree-children">
            {#each group.epics as branch (branch.epic.id)}
              <details class="tree-epic" open>
                <summary onclick={(event) => { if (event.detail === 2) onopen(branch.epic); }}>
                  <span class="tree-symbol epic">◈</span>
                  <span><b>{branch.epic.title}</b><small>{branch.issues.length} issues · {branch.epic.state}</small></span>
                  <em>{itemProgress(branch.issues)}%</em>
                </summary>
                <div class="tree-issues">
                  {#each branch.issues as issue (issue.id)}
                    <button onclick={() => onopen(issue)} class:closed={issue.closed}>
                      <span>●</span><b>{issue.title}</b><small>{issue.status || issue.state}</small>
                    </button>
                  {/each}
                </div>
              </details>
            {/each}
            {#if group.loose.length}
              <div class="tree-loose-title">Without epic</div>
              <div class="tree-issues loose">
                {#each group.loose as issue (issue.id)}
                  <button onclick={() => onopen(issue)} class:closed={issue.closed}>
                    <span>●</span><b>{issue.title}</b><small>{issue.status || issue.state}</small>
                  </button>
                {/each}
              </div>
            {/if}
          </div>
        </details>
      {:else}
        <div class="visualization-empty">No hierarchy matches the current filters.</div>
      {/each}
    </div>
  {:else if mode === 'roadmap'}
    {@const timeline = roadmap()}
    <div class="roadmap-view">
      <div class="roadmap-axis"><span>{timeline.startLabel}</span><i style={`left:${timeline.today}%`}>Today</i><span>{timeline.endLabel}</span></div>
      {#each timeline.milestones as milestone (milestone.id)}
        <section class="roadmap-lane">
          <header>
            <span><b>{milestone.label}</b><small>{[milestone.startDate, milestone.dueDate].filter(Boolean).join(' → ') || 'No dates'}</small></span>
            <em>{milestone.progress}%</em>
          </header>
          <div class="roadmap-track">
            <div class="roadmap-today" style={`left:${timeline.today}%`}></div>
            <div class="roadmap-bar" class:closed={milestone.state === 'closed'} style={`left:${milestone.left}%;width:${milestone.width}%`}>
              <i style={`width:${milestone.progress}%`}></i>
            </div>
          </div>
          <div class="roadmap-items">
            {#each milestone.items as item (item.id)}
              <button onclick={() => onopen(item)} class:closed={item.closed}>{item.kind === 'epic' ? '◈' : '●'} {item.title}</button>
            {/each}
          </div>
        </section>
      {/each}
      {#if timeline.unscheduled.length}
        <section class="roadmap-unscheduled">
          <header><b>Without milestone</b><em>{timeline.unscheduled.length}</em></header>
          <div>{#each timeline.unscheduled as item (item.id)}<button onclick={() => onopen(item)}>{item.kind === 'epic' ? '◈' : '●'} {item.title}</button>{/each}</div>
        </section>
      {/if}
    </div>
  {:else}
    <div class="matrix-controls">
      <label>Rows<select bind:value={matrixRows}>{#each matrixDimensions as option}<option value={option[0]}>{option[1]}</option>{/each}</select></label>
      <span>×</span>
      <label>Columns<select bind:value={matrixColumns}>{#each matrixDimensions as option}<option value={option[0]}>{option[1]}</option>{/each}</select></label>
    </div>
    <div class="matrix-wrap">
      <table class="matrix-table">
        <thead><tr><th>{matrixDimensions.find((option) => option[0] === matrixRows)?.[1]}</th>{#each dimensionBins(matrixColumns) as column}<th>{column.label}<small>{column.total}</small></th>{/each}</tr></thead>
        <tbody>
          {#each dimensionBins(matrixRows) as row}
            <tr>
              <th>{row.label}<small>{row.total}</small></th>
              {#each dimensionBins(matrixColumns) as column}
                {@const cell = matrixCell(row, column)}
                <td class:empty={!cell.total}>
                  {#if cell.total}
                    <button title={cell.items.map((item) => item.title).join('\n')} onclick={() => cell.total === 1 && onopen(cell.items[0])}>
                      <b>{cell.total}</b><span>{cell.progress}% done</span>{#if cell.weight}<small>weight {cell.weight}</small>{/if}
                    </button>
                  {:else}—{/if}
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

<style>
  .visualizations{flex:1;min-width:0;overflow:auto;padding:18px 20px 30px;background:#0d1015;color:#e7ebf2}
  .visualization-toolbar{display:flex;align-items:center;justify-content:space-between;gap:18px;margin-bottom:13px}
  .eyebrow{color:#8d7ce1;font-size:8px;text-transform:uppercase;letter-spacing:.1em}.visualization-toolbar h2{margin:3px 0;font-size:20px}.visualization-toolbar p{margin:0;color:#6f7a8a;font-size:9px}
  .visualization-modes{display:flex;padding:4px;border:1px solid #303844;border-radius:9px;background:#12171e}.visualization-modes button{height:29px;padding:0 12px;border:0;border-radius:6px;background:transparent;color:#7e8999;cursor:pointer}.visualization-modes button.active{background:#2a3040;color:#eef1f7}
  .visualization-filters{display:grid;grid-template-columns:repeat(6,minmax(145px,1fr)) auto;align-items:end;gap:9px;margin-bottom:14px;padding:10px;border:1px solid #252d37;border-radius:10px;background:#11161c}.visualization-filters .compact-filter,.matrix-controls label{display:grid;gap:4px;color:#737e8e;font-size:8px;text-transform:uppercase}.visualization-filters select,.matrix-controls select{min-width:0;width:100%;height:36px;border:1px solid #303844;border-radius:7px;background:#0f141a;color:#d6dce5;padding:0 8px}.visualization-filters .clear-filters{height:36px;padding:0 10px;border:1px solid #3a414d;border-radius:7px;background:#181e26;color:#9ea8b7;cursor:pointer;white-space:nowrap}.visualization-filters .clear-filters:disabled{opacity:.4;cursor:default}
  .squad-configuration{margin-bottom:14px;padding:10px 12px;border:1px solid #2b333e;border-radius:10px;background:#121820}.squad-configuration.open{border-color:#453b70}.squad-configuration>header{display:flex;align-items:center;justify-content:space-between;gap:12px}.squad-configuration>header>div{display:grid;gap:2px}.squad-configuration>header b{font-size:10px}.squad-configuration>header small{color:#6f7a8a;font-size:8px}.squad-configuration>header button{height:28px;padding:0 9px;border:1px solid #3a4350;border-radius:6px;background:#181e26;color:#aab4c2;font-size:8px;cursor:pointer}.squad-config-body{display:grid;grid-template-columns:minmax(260px,520px) 1fr;align-items:end;gap:15px;margin-top:10px;padding-top:10px;border-top:1px solid #29313b}.squad-config-body p{margin:0 0 4px;color:#707b8b;font-size:8px}.squad-config-body code{color:#8ed8ce}
  .squad-board{display:grid;grid-template-columns:repeat(auto-fit,minmax(330px,1fr));align-items:start;gap:12px}.squad-column{min-width:0;border:1px solid #2b333e;border-radius:11px;background:#11171e;overflow:hidden}.squad-column.special{border-style:dashed}.squad-header{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:8px;padding:11px 12px;border-bottom:1px solid #29313b;background:#151b23}.squad-header>div:first-child{display:flex;gap:8px;min-width:0}.squad-header>div:first-child>span:last-child{display:grid;gap:2px;min-width:0}.squad-header b{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:11px}.squad-header small{color:#6e7989;font-size:8px}.squad-icon{color:#8c78df}.squad-kpis{display:grid;gap:2px;text-align:right}.squad-kpis em{color:#a99ae7;font-size:8px;font-style:normal}.squad-kpis strong{color:#df897f;font-size:7px;font-weight:600}.squad-progress{grid-column:1/-1;height:4px;border-radius:99px;background:#252d37;overflow:hidden}.squad-progress i{display:block;height:100%;background:linear-gradient(90deg,#5c4cae,#57aaa2)}.squad-content{display:grid;gap:8px;padding:9px}.squad-epic{display:grid;gap:7px;padding:9px;border:1px solid #302b42;border-radius:8px;background:#171725}.squad-epic.context-only{border-style:dashed;opacity:.86}.squad-item-heading{display:flex;align-items:center;justify-content:space-between;gap:8px}.squad-item-heading>small{flex:none;color:#697485;font-size:7.5px}.item-open{display:flex;align-items:center;gap:6px;min-width:0;padding:0;border:0;background:transparent;color:#d5dbe4;text-align:left;cursor:pointer}.item-open span{flex:none;color:#9d88e9}.item-open b{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:9.5px}.item-open:hover b{color:#fff}.squad-issues{display:grid;gap:5px;padding-top:3px}.squad-issues article{display:grid;gap:5px;padding:7px;border:1px solid #29313b;border-radius:7px;background:#131a21}.squad-issues article.closed{opacity:.58}.squad-issues .item-open{width:100%;display:grid;grid-template-columns:15px minmax(0,1fr) auto}.squad-issues .item-open small{color:#6f7a89;font-size:7.5px}.squad-loose-title{margin-top:4px;color:#707b8b;font-size:7.5px;text-transform:uppercase;letter-spacing:.05em}.squad-empty{padding:20px;text-align:center;color:#606b7b;font-size:8px}
  .qap-health{display:grid;grid-template-columns:repeat(4,minmax(120px,1fr));gap:8px;margin-bottom:10px}.qap-health>div{display:flex;align-items:center;justify-content:space-between;padding:9px 10px;border:1px solid #29313b;border-radius:8px;background:#121820}.qap-health span{color:#778293;font-size:8px}.qap-health b{color:#c8d0dc;font-size:13px}.qap-matrix-wrap{margin-top:0}.qap-matrix .qap-cell{display:grid;gap:6px}.qap-total{display:grid;gap:2px;width:100%;padding:7px;border:0;border-radius:7px;background:#211d35;color:#d8d0f5;cursor:pointer}.qap-total:hover{background:#2b2545}.qap-total b{font-size:14px}.qap-total span,.qap-total small{color:#9388bb;font-size:7.5px}
  .tree-view{display:grid;gap:10px}.tree-project{border:1px solid #2b333e;border-radius:11px;background:#121820;overflow:hidden}.tree-project>summary,.tree-epic>summary{display:grid;grid-template-columns:22px minmax(0,1fr) minmax(80px,180px) 42px;gap:9px;align-items:center;padding:11px 12px;cursor:pointer;list-style:none}.tree-project>summary::-webkit-details-marker,.tree-epic>summary::-webkit-details-marker{display:none}.tree-project>summary span:nth-child(2),.tree-epic>summary span:nth-child(2){display:grid;gap:2px}.tree-project b,.tree-epic b{font-size:10px}.tree-project small,.tree-epic small{color:#6d7888;font-size:8px}.tree-symbol{color:#56b8ad}.tree-symbol.epic{color:#9b83ef}.tree-progress{height:5px;border-radius:99px;background:#272f39;overflow:hidden}.tree-progress i{display:block;height:100%;background:#735ed1}.tree-project em,.tree-epic em{color:#7f8998;font-size:8px;font-style:normal;text-align:right}.tree-children{padding:0 10px 10px 28px}.tree-epic{margin:5px 0;border-left:1px solid #3b354e}.tree-epic>summary{grid-template-columns:20px minmax(0,1fr) 42px;padding:8px}.tree-issues{display:grid;gap:4px;margin-left:28px}.tree-issues button{display:grid;grid-template-columns:18px minmax(0,1fr) auto;gap:7px;align-items:center;width:100%;padding:7px 9px;border:1px solid #29313b;border-radius:7px;background:#141a21;color:#cfd6df;text-align:left;cursor:pointer}.tree-issues button:hover{border-color:#5e52a0}.tree-issues button span{color:#61a9e6}.tree-issues button b{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:9px}.tree-issues button small{font-size:7.5px}.tree-issues button.closed{opacity:.58}.tree-loose-title{margin:10px 0 5px 28px;color:#6f7989;font-size:8px;text-transform:uppercase}.visualization-empty{padding:60px;text-align:center;color:#687383}
  .roadmap-view{display:grid;gap:9px}.roadmap-axis{position:relative;display:flex;justify-content:space-between;padding:0 0 7px;color:#677282;font-size:8px}.roadmap-axis i{position:absolute;transform:translateX(-50%);color:#9b87e8;font-style:normal}.roadmap-lane{display:grid;grid-template-columns:210px minmax(260px,1fr);gap:7px 13px;padding:11px;border:1px solid #2a323d;border-radius:10px;background:#121820}.roadmap-lane>header{display:flex;justify-content:space-between;gap:8px}.roadmap-lane header span{display:grid;gap:3px}.roadmap-lane header b{font-size:10px}.roadmap-lane header small{color:#6c7787;font-size:7.5px}.roadmap-lane header em,.roadmap-unscheduled em{color:#9b88e8;font-size:9px;font-style:normal}.roadmap-track{position:relative;height:28px;border-radius:7px;background:repeating-linear-gradient(90deg,#171d25 0,#171d25 calc(10% - 1px),#252d37 10%);overflow:hidden}.roadmap-today{position:absolute;z-index:2;top:0;bottom:0;width:1px;background:#947de9}.roadmap-bar{position:absolute;top:7px;height:14px;overflow:hidden;border:1px solid #725ed0;border-radius:99px;background:#2a2350}.roadmap-bar i{display:block;height:100%;background:#6d58c7}.roadmap-bar.closed{opacity:.55}.roadmap-items{grid-column:2;display:flex;gap:5px;flex-wrap:wrap}.roadmap-items button,.roadmap-unscheduled button{max-width:260px;padding:4px 7px;border:1px solid #2e3742;border-radius:99px;background:#171e26;color:#aeb8c6;font-size:8px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;cursor:pointer}.roadmap-items button.closed{opacity:.55}.roadmap-unscheduled{padding:11px;border:1px dashed #343d48;border-radius:10px}.roadmap-unscheduled header{display:flex;justify-content:space-between;margin-bottom:8px}.roadmap-unscheduled>div{display:flex;gap:5px;flex-wrap:wrap}
  .matrix-controls{display:flex;align-items:end;gap:10px;margin-bottom:10px}.matrix-controls span{padding-bottom:7px;color:#687383}.matrix-wrap{overflow:auto;border:1px solid #29313c;border-radius:10px}.matrix-table{width:100%;border-collapse:collapse;min-width:700px}.matrix-table th,.matrix-table td{min-width:108px;padding:7px;border-right:1px solid #29313c;border-bottom:1px solid #29313c}.matrix-table th{background:#171d24;color:#9da7b6;text-align:left;font-size:8px}.matrix-table th small{display:block;margin-top:2px;color:#5f6a79}.matrix-table td{text-align:center;background:#11171d;color:#4f5967}.matrix-table td button{display:grid;gap:2px;width:100%;padding:7px;border:0;border-radius:7px;background:#211d35;color:#d8d0f5;cursor:pointer}.matrix-table td button:hover{background:#2b2545}.matrix-table td b{font-size:14px}.matrix-table td span,.matrix-table td small{font-size:7.5px;color:#8f84b6}.matrix-table td.empty{background:#0f1419}

  /* Readability presets -------------------------------------------------- */
  .visualizations{--viz-body:13px;--viz-meta:11px;--viz-small:10px;--viz-title:15px;--viz-row:42px;--label-font-size:10.5px;--label-padding:3px 7px;--label-max-width:210px;--filter-label-font:10px;--filter-input-font:12px;--filter-hint-font:10px;--squad-width:440px;--content-max:1800px}
  .visualizations.viz-compact{--viz-body:11px;--viz-meta:9px;--viz-small:8px;--viz-title:13px;--viz-row:34px;--label-font-size:9px;--label-padding:2px 6px;--filter-label-font:8px;--filter-input-font:10px;--filter-hint-font:8px}
  .visualizations.viz-large{--viz-body:15px;--viz-meta:13px;--viz-small:12px;--viz-title:17px;--viz-row:50px;--label-font-size:12px;--label-padding:4px 8px;--label-max-width:260px;--filter-label-font:11px;--filter-input-font:13px;--filter-hint-font:11px}
  .visualizations.cards-narrow{--squad-width:360px;--content-max:1450px}.visualizations.cards-wide{--squad-width:520px;--content-max:2100px}
  .visualization-actions{display:flex;align-items:end;gap:12px;flex-wrap:wrap;justify-content:flex-end}.display-controls{display:flex;gap:6px}.display-controls label{display:grid;gap:3px;color:#717c8d;font-size:var(--viz-small);text-transform:uppercase}.display-controls select{height:31px;min-width:105px;padding:0 7px;border:1px solid #303844;border-radius:6px;background:#11171e;color:#d7dde6;font-size:var(--viz-meta)}
  .eyebrow{font-size:var(--viz-small)}.visualization-toolbar h2{font-size:24px}.visualization-toolbar p{font-size:var(--viz-meta)}.visualization-modes button{font-size:var(--viz-meta)}
  .visualization-filters .compact-filter,.matrix-controls label{font-size:var(--filter-label-font)}.visualization-filters select,.matrix-controls select{font-size:var(--viz-meta)}
  .squad-configuration>header b{font-size:var(--viz-body)}.squad-configuration>header small,.squad-config-body p{font-size:var(--viz-small)}.squad-configuration>header button{font-size:var(--viz-small)}
  .squad-board{grid-template-columns:none;grid-auto-flow:column;grid-auto-columns:var(--squad-width);overflow-x:auto;overscroll-behavior-inline:contain;padding-bottom:9px;scrollbar-gutter:stable}.squad-header b{font-size:var(--viz-title)}.squad-header small,.squad-kpis em{font-size:var(--viz-meta)}.squad-kpis strong{font-size:var(--viz-small)}
  .squad-item-heading>small{font-size:var(--viz-small)}.item-open b{font-size:var(--viz-body);line-height:1.35}.squad-issues article{min-height:var(--viz-row);padding:9px}.squad-issues .item-open small{font-size:var(--viz-small)}.squad-loose-title,.squad-empty{font-size:var(--viz-small)}
  .tree-view,.roadmap-view{max-width:var(--content-max)}.tree-project b,.tree-epic b{font-size:var(--viz-body)}.tree-project small,.tree-epic small{font-size:var(--viz-small)}.tree-project em,.tree-epic em{font-size:var(--viz-small)}.tree-issues button{min-height:var(--viz-row)}.tree-issues button b{font-size:var(--viz-body)}.tree-issues button small{font-size:var(--viz-small)}.tree-loose-title{font-size:var(--viz-small)}
  .roadmap-lane{grid-template-columns:260px minmax(320px,1fr)}.roadmap-lane header b{font-size:var(--viz-body)}.roadmap-lane header small{font-size:var(--viz-small)}.roadmap-lane header em,.roadmap-unscheduled em{font-size:var(--viz-meta)}.roadmap-items button,.roadmap-unscheduled button{font-size:var(--viz-small);padding:6px 9px}
  .matrix-table th{font-size:var(--viz-small)}.matrix-table th,.matrix-table td{min-width:135px;padding:9px}.matrix-table td b,.qap-total b{font-size:calc(var(--viz-title) + 2px)}.matrix-table td span,.matrix-table td small,.qap-total span,.qap-total small{font-size:var(--viz-small)}.qap-health span{font-size:var(--viz-meta)}.qap-health b{font-size:calc(var(--viz-title) + 1px)}
  @media(max-width:1200px){.visualization-filters{grid-template-columns:repeat(3,minmax(150px,1fr))}}
  @media(max-width:800px){.visualizations{padding:11px}.visualization-toolbar{align-items:flex-start;flex-direction:column}.visualization-actions{width:100%;justify-content:flex-start}.visualization-modes{max-width:100%;overflow:auto}.roadmap-lane{grid-template-columns:1fr}.roadmap-items{grid-column:1}.tree-project>summary{grid-template-columns:20px minmax(0,1fr) 35px}.tree-progress{display:none}.visualization-filters{grid-template-columns:1fr 1fr}.visualization-filters .clear-filters{grid-column:1/-1}.squad-config-body{grid-template-columns:1fr}.squad-board{grid-auto-flow:row;grid-auto-columns:auto;grid-template-columns:1fr;overflow-x:visible}.qap-health{grid-template-columns:1fr 1fr}}
</style>

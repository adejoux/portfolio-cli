<script>
  import FacetCombobox from './FacetCombobox.svelte';
  import LabelFacet from './LabelFacet.svelte';

  let { data = {}, query = '', onopen = () => {} } = $props();

  let mode = $state('tree');
  let projectFilter = $state('');
  let milestoneFilter = $state('');
  let statusFilter = $state('');
  let stateFilter = $state('');
  let assigneeFilter = $state('');
  let labelFilters = $state([]);
  let labelMode = $state('any');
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

<section class="visualizations">
  <div class="visualization-toolbar">
    <div>
      <span class="eyebrow">Portfolio explorer</span>
      <h2>Visualize</h2>
      <p>{visibleItems().length} of {data.items?.length ?? 0} work items · revision {data.revision ?? '—'}</p>
    </div>
    <div class="visualization-modes">
      <button class:active={mode === 'tree'} onclick={() => (mode = 'tree')}>Tree</button>
      <button class:active={mode === 'roadmap'} onclick={() => (mode = 'roadmap')}>Roadmap</button>
      <button class:active={mode === 'matrix'} onclick={() => (mode = 'matrix')}>Matrix</button>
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

  {#if mode === 'tree'}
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
  .tree-view{display:grid;gap:10px}.tree-project{border:1px solid #2b333e;border-radius:11px;background:#121820;overflow:hidden}.tree-project>summary,.tree-epic>summary{display:grid;grid-template-columns:22px minmax(0,1fr) minmax(80px,180px) 42px;gap:9px;align-items:center;padding:11px 12px;cursor:pointer;list-style:none}.tree-project>summary::-webkit-details-marker,.tree-epic>summary::-webkit-details-marker{display:none}.tree-project>summary span:nth-child(2),.tree-epic>summary span:nth-child(2){display:grid;gap:2px}.tree-project b,.tree-epic b{font-size:10px}.tree-project small,.tree-epic small{color:#6d7888;font-size:8px}.tree-symbol{color:#56b8ad}.tree-symbol.epic{color:#9b83ef}.tree-progress{height:5px;border-radius:99px;background:#272f39;overflow:hidden}.tree-progress i{display:block;height:100%;background:#735ed1}.tree-project em,.tree-epic em{color:#7f8998;font-size:8px;font-style:normal;text-align:right}.tree-children{padding:0 10px 10px 28px}.tree-epic{margin:5px 0;border-left:1px solid #3b354e}.tree-epic>summary{grid-template-columns:20px minmax(0,1fr) 42px;padding:8px}.tree-issues{display:grid;gap:4px;margin-left:28px}.tree-issues button{display:grid;grid-template-columns:18px minmax(0,1fr) auto;gap:7px;align-items:center;width:100%;padding:7px 9px;border:1px solid #29313b;border-radius:7px;background:#141a21;color:#cfd6df;text-align:left;cursor:pointer}.tree-issues button:hover{border-color:#5e52a0}.tree-issues button span{color:#61a9e6}.tree-issues button b{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:9px}.tree-issues button small{font-size:7.5px}.tree-issues button.closed{opacity:.58}.tree-loose-title{margin:10px 0 5px 28px;color:#6f7989;font-size:8px;text-transform:uppercase}.visualization-empty{padding:60px;text-align:center;color:#687383}
  .roadmap-view{display:grid;gap:9px}.roadmap-axis{position:relative;display:flex;justify-content:space-between;padding:0 0 7px;color:#677282;font-size:8px}.roadmap-axis i{position:absolute;transform:translateX(-50%);color:#9b87e8;font-style:normal}.roadmap-lane{display:grid;grid-template-columns:210px minmax(260px,1fr);gap:7px 13px;padding:11px;border:1px solid #2a323d;border-radius:10px;background:#121820}.roadmap-lane>header{display:flex;justify-content:space-between;gap:8px}.roadmap-lane header span{display:grid;gap:3px}.roadmap-lane header b{font-size:10px}.roadmap-lane header small{color:#6c7787;font-size:7.5px}.roadmap-lane header em,.roadmap-unscheduled em{color:#9b88e8;font-size:9px;font-style:normal}.roadmap-track{position:relative;height:28px;border-radius:7px;background:repeating-linear-gradient(90deg,#171d25 0,#171d25 calc(10% - 1px),#252d37 10%);overflow:hidden}.roadmap-today{position:absolute;z-index:2;top:0;bottom:0;width:1px;background:#947de9}.roadmap-bar{position:absolute;top:7px;height:14px;overflow:hidden;border:1px solid #725ed0;border-radius:99px;background:#2a2350}.roadmap-bar i{display:block;height:100%;background:#6d58c7}.roadmap-bar.closed{opacity:.55}.roadmap-items{grid-column:2;display:flex;gap:5px;flex-wrap:wrap}.roadmap-items button,.roadmap-unscheduled button{max-width:260px;padding:4px 7px;border:1px solid #2e3742;border-radius:99px;background:#171e26;color:#aeb8c6;font-size:8px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;cursor:pointer}.roadmap-items button.closed{opacity:.55}.roadmap-unscheduled{padding:11px;border:1px dashed #343d48;border-radius:10px}.roadmap-unscheduled header{display:flex;justify-content:space-between;margin-bottom:8px}.roadmap-unscheduled>div{display:flex;gap:5px;flex-wrap:wrap}
  .matrix-controls{display:flex;align-items:end;gap:10px;margin-bottom:10px}.matrix-controls span{padding-bottom:7px;color:#687383}.matrix-wrap{overflow:auto;border:1px solid #29313c;border-radius:10px}.matrix-table{width:100%;border-collapse:collapse;min-width:700px}.matrix-table th,.matrix-table td{min-width:108px;padding:7px;border-right:1px solid #29313c;border-bottom:1px solid #29313c}.matrix-table th{background:#171d24;color:#9da7b6;text-align:left;font-size:8px}.matrix-table th small{display:block;margin-top:2px;color:#5f6a79}.matrix-table td{text-align:center;background:#11171d;color:#4f5967}.matrix-table td button{display:grid;gap:2px;width:100%;padding:7px;border:0;border-radius:7px;background:#211d35;color:#d8d0f5;cursor:pointer}.matrix-table td button:hover{background:#2b2545}.matrix-table td b{font-size:14px}.matrix-table td span,.matrix-table td small{font-size:7.5px;color:#8f84b6}.matrix-table td.empty{background:#0f1419}
  @media(max-width:1200px){.visualization-filters{grid-template-columns:repeat(3,minmax(150px,1fr))}}
  @media(max-width:800px){.visualizations{padding:11px}.visualization-toolbar{align-items:flex-start;flex-direction:column}.roadmap-lane{grid-template-columns:1fr}.roadmap-items{grid-column:1}.tree-project>summary{grid-template-columns:20px minmax(0,1fr) 35px}.tree-progress{display:none}.visualization-filters{grid-template-columns:1fr 1fr}.visualization-filters .clear-filters{grid-column:1/-1}}
</style>

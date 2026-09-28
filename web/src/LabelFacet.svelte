<script>
  import FacetCombobox from './FacetCombobox.svelte';

  let {
    options = [],
    values = [],
    mode = 'any',
    onchange = () => {},
    onmodechange = () => {},
  } = $props();
</script>

<div class="label-facet">
  <FacetCombobox
    label="Labels"
    hint={mode === 'all' ? 'match all' : 'match any'}
    placeholder="All labels"
    {options}
    {values}
    multi={true}
    {onchange}
  />

  <div class="label-mode" role="group" aria-label="Label matching mode">
    <button
      type="button"
      class:active={mode === 'any'}
      aria-pressed={mode === 'any'}
      title="Match at least one selected label"
      onclick={() => onmodechange('any')}
    >ANY</button>
    <button
      type="button"
      class:active={mode === 'all'}
      aria-pressed={mode === 'all'}
      title="Match every selected label"
      onclick={() => onmodechange('all')}
    >ALL</button>
  </div>
</div>

<style>
  .label-facet{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:7px;align-items:end;min-width:0}
  .label-mode{display:flex;height:36px;padding:3px;border:1px solid #313947;border-radius:8px;background:#10151b}
  .label-mode button{min-width:38px;padding:0 7px;border:0;border-radius:5px;background:transparent;color:#687486;font-size:var(--filter-label-font,8px);font-weight:700;letter-spacing:.05em;cursor:pointer}
  .label-mode button:hover{color:#bbc4d1}
  .label-mode button.active{background:#342c59;color:#dcd5ff;box-shadow:inset 0 0 0 1px #6d5ac0}
  @media(max-width:800px){.label-facet{grid-column:1/-1}}
</style>

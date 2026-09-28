<script>
  let {
    labels = [],
    selected = [],
    limit = 4,
    onselect = () => {},
  } = $props();

  const visible = $derived(limit > 0 ? labels.slice(0, limit) : labels);
  const remaining = $derived(Math.max(0, labels.length - visible.length));

  function selectLabel(label, event) {
    event.stopPropagation();
    onselect(label);
  }
</script>

<div class="clickable-labels">
  {#each visible as label (label)}
    <button
      type="button"
      class:qap-label={/^\d{4}-qap\d+::/i.test(label)}
      class:selected={selected.includes(label)}
      title={`Filter by ${label}`}
      onclick={(event) => selectLabel(label, event)}
    >{label}</button>
  {/each}
  {#if remaining}<em>+{remaining}</em>{/if}
</div>

<style>
  .clickable-labels{display:flex;align-items:center;gap:4px;min-width:0;overflow:hidden;flex-wrap:wrap}
  .clickable-labels button{max-width:var(--label-max-width,150px);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;padding:var(--label-padding,2px 6px);border:1px solid transparent;border-radius:999px;background:#272e3a;color:#a7b1bf;font:inherit;font-size:var(--label-font-size,8px);cursor:pointer}
  .clickable-labels button:hover{border-color:#6b5abe;color:#ddd7fb}
  .clickable-labels button.selected{border-color:#7b68d1;background:#30284e;color:#e1daff}
  .clickable-labels button.qap-label{background:#173b3b;color:#8ed8ce}
  .clickable-labels button.qap-label.selected{border-color:#4caaa0;background:#20504e;color:#c2f3ec}
  .clickable-labels em{color:#687383;font-size:var(--label-font-size,8px);font-style:normal}
</style>

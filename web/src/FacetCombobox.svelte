<script>
  let {
    label,
    placeholder = 'All',
    options = [],
    value = '',
    values = [],
    multi = false,
    hint = '',
    onchange = () => {},
  } = $props();

  let open = $state(false);
  let query = $state('');
  let activeIndex = $state(0);
  let root;

  const matching = $derived.by(() => {
    const needle = query.trim().toLowerCase();
    return needle
      ? options.filter((option) =>
          [option.label, option.meta, option.value]
            .filter(Boolean)
            .join(' ')
            .toLowerCase()
            .includes(needle)
        )
      : options;
  });

  const filtered = $derived(matching.slice(0, 20));

  const selectedOption = $derived(options.find((option) => option.value === value) ?? null);
  const selectedOptions = $derived(
    values.map((selected) => options.find((option) => option.value === selected))
      .filter(Boolean)
  );

  function isSelected(option) {
    return multi ? values.includes(option.value) : value === option.value;
  }

  function choose(option) {
    if (!option) return;
    if (multi) {
      const next = values.includes(option.value)
        ? values.filter((candidate) => candidate !== option.value)
        : [...values, option.value];
      onchange(next);
      query = '';
      activeIndex = 0;
      open = true;
    } else {
      onchange(option.value);
      query = '';
      activeIndex = 0;
      open = false;
    }
  }

  function clearSingle(event) {
    event.stopPropagation();
    onchange('');
    query = '';
    open = false;
  }

  function removeValue(selected, event) {
    event.stopPropagation();
    onchange(values.filter((candidate) => candidate !== selected));
  }

  function openAndFocus() {
    open = true;
    activeIndex = 0;
    queueMicrotask(() => root?.querySelector('[data-combobox-search]')?.focus());
  }

  function keydown(event) {
    if (event.key === 'Escape') {
      event.preventDefault();
      open = false;
      return;
    }
    if (!filtered.length) return;
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const delta = event.key === 'ArrowDown' ? 1 : -1;
      activeIndex = (activeIndex + delta + filtered.length) % filtered.length;
      return;
    }
    if (event.key === 'Enter') {
      event.preventDefault();
      choose(filtered[activeIndex]);
    }
  }

  function windowClick(event) {
    if (!open || root?.contains(event.target)) return;
    open = false;
  }

  $effect(() => {
    query;
    activeIndex = 0;
  });
</script>

<svelte:window onclick={windowClick} />

<div class="facet-field" class:facet-field-labels={multi} bind:this={root}>
  <span class="facet-label">
    {label}
    {#if hint}<small>{hint}</small>{/if}
  </span>

  <div class="facet-combobox" class:multi class:open>
    {#if multi}
      <div class="facet-multi-control" onclick={openAndFocus}>
        <div class="facet-chips">
          {#each selectedOptions as selected (selected.value)}
            <button
              type="button"
              class="facet-chip"
              onclick={(event) => removeValue(selected.value, event)}
              title={`Remove ${selected.label}`}
            >
              {selected.label} <span>×</span>
            </button>
          {/each}
        </div>
        <input
          data-combobox-search
          bind:value={query}
          onfocus={() => (open = true)}
          onkeydown={keydown}
          placeholder={values.length ? `Add ${label.toLowerCase()}…` : `Search ${label.toLowerCase()}…`}
          autocomplete="off"
        />
      </div>
    {:else}
      <button
        type="button"
        class="facet-trigger"
        class:has-value={!!value}
        onclick={() => open ? (open = false) : openAndFocus()}
        aria-expanded={open}
      >
        <span>{selectedOption?.label || placeholder}</span>
        {#if value}
          <i onclick={clearSingle} title="Clear">×</i>
        {:else}
          <i class="facet-chevron">⌄</i>
        {/if}
      </button>
    {/if}

    {#if open}
      <div class="facet-popover">
        {#if !multi}
          <div class="facet-search-wrap">
            <span>⌕</span>
            <input
              data-combobox-search
              bind:value={query}
              onkeydown={keydown}
              placeholder={`Search ${label.toLowerCase()}…`}
              autocomplete="off"
            />
          </div>
        {/if}

        <div class="facet-options" role="listbox">
          {#each filtered as option, index (option.value)}
            <button
              type="button"
              class="facet-option"
              class:selected={isSelected(option)}
              class:active={index === activeIndex}
              role="option"
              aria-selected={isSelected(option)}
              onclick={() => choose(option)}
              onmouseenter={() => (activeIndex = index)}
            >
              <span class="facet-option-check">{isSelected(option) ? '✓' : ''}</span>
              <span class="facet-option-main">
                <b>{option.label}</b>
                {#if option.meta}<small>{option.meta}</small>{/if}
              </span>
              <span class="facet-count">{option.count}</span>
            </button>
          {:else}
            <div class="facet-empty">No matching values</div>
          {/each}
        </div>

        <div class="facet-footer">
          {#if matching.length > 20}
            20 of {matching.length} results · continue typing to narrow
          {:else}
            {matching.length} result{matching.length === 1 ? '' : 's'}
          {/if}
        </div>
      </div>
    {/if}
  </div>
</div>

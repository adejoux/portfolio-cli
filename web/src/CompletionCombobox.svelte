<script>
  let {
    label = '',
    placeholder = 'Search…',
    options = [],
    value = $bindable(''),
    values = $bindable([]),
    multi = false,
    allowCustom = false,
    disabled = false,
    required = false,
    emptyLabel = '',
    // Values whose case matters (GitLab labels): "Backend" and "backend" are
    // different, and a typed value keeps its case.
    caseSensitive = false,
  } = $props();

  let query = $state('');
  let open = $state(false);
  let active = $state(0);

  let normalizedOptions = $derived((options ?? []).map((option) => ({
    label: String(option?.label ?? option?.value ?? '').trim(),
    value: String(option?.value ?? '').trim(),
    description: String(option?.description ?? '').trim(),
    searchText: String(option?.searchText ?? '').trim(),
  })).filter((option) => option.value));

  let selectedValues = $derived(multi ? (Array.isArray(values) ? values : []) : (value ? [value] : []));

  let filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    const fold = (entry) => (caseSensitive ? String(entry) : String(entry).toLowerCase());
    const selected = new Set(selectedValues.map(fold));
    const out = normalizedOptions.filter((option) => {
      if (multi && selected.has(fold(option.value))) return false;
      if (!q) return true;
      return [option.label, option.value, option.description, option.searchText]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
        .includes(q);
    });
    return out.slice(0, 30);
  });

  let selectedOptions = $derived(selectedValues.map((selectedValue) => {
    const found = normalizedOptions.find((option) => option.value === selectedValue);
    return found ?? { label: selectedValue, value: selectedValue, description: '', searchText: selectedValue };
  }));

  function choose(option) {
    if (!option || option.value === undefined || option.value === null) return;
    if (multi) {
      if (!values.includes(option.value)) values = [...values, option.value];
    } else {
      value = option.value;
    }
    query = '';
    active = 0;
    open = multi;
  }

  function chooseCustom() {
    const candidate = query.trim();
    if (!allowCustom || !candidate) return;
    choose({label: candidate, value: candidate});
  }

  function remove(selectedValue) {
    if (multi) values = values.filter((entry) => entry !== selectedValue);
    else if (value === selectedValue) value = '';
  }

  function onInput(event) {
    query = event.currentTarget.value;
    open = true;
    active = 0;
  }

  function onFocus() {
    open = true;
  }

  function onBlur() {
    open = false;
    if (!allowCustom) query = '';
  }

  function onKeydown(event) {
    if (event.key === 'Escape') {
      open = false;
      return;
    }
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      open = true;
      active = Math.min(active + 1, Math.max(0, filtered.length - 1));
      return;
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault();
      active = Math.max(0, active - 1);
      return;
    }
    if (event.key === 'Enter') {
      if (!open) return;
      event.preventDefault();
      if (caseSensitive && allowCustom && differsOnlyByCase()) chooseCustom();
      else if (filtered[active]) choose(filtered[active]);
      else chooseCustom();
      return;
    }
    if (event.key === 'Backspace' && multi && !query && values.length) {
      values = values.slice(0, -1);
    }
  }

  function hasExactQuery() {
    if (caseSensitive) {
      const q = query.trim();
      return normalizedOptions.some((option) => option.value === q);
    }
    const q = query.trim().toLowerCase();
    return normalizedOptions.some((option) => option.value.toLowerCase() === q || option.label.toLowerCase() === q);
  }

  // differsOnlyByCase reports a typed value that matches an option only when
  // case is ignored: Enter then adds the value as typed instead of the option.
  function differsOnlyByCase() {
    const q = query.trim();
    return q !== '' && !hasExactQuery() && normalizedOptions.some((option) => option.value.toLowerCase() === q.toLowerCase());
  }
</script>

<div class="completion-field">
  {#if label}<span class="completion-label">{label}</span>{/if}
  <div class="completion-control" class:disabled>
    {#if multi}
      <div class="completion-chips">
        {#each selectedOptions as option (option.value)}
          <span class="completion-chip" title={option.description ? `${option.label} · ${option.description}` : option.label}>
            <span>{option.label}</span>
            {#if option.description}<small>{option.description}</small>{/if}
            <button type="button" aria-label={`Remove ${option.label}`} onclick={() => remove(option.value)} disabled={disabled}>×</button>
          </span>
        {/each}
      </div>
    {:else if value && !open}
      {@const selectedOption = selectedOptions[0]}
      <button type="button" class="completion-single-value" onclick={() => { query = ''; open = true; }} disabled={disabled}>
        <span>{selectedOption?.label ?? value}</span>
        {#if selectedOption?.description}<small>{selectedOption.description}</small>{/if}
      </button>
    {/if}

    {#if multi || !value || open}
      <input
        value={query}
        {placeholder}
        {disabled}
        {required}
        autocomplete="off"
        aria-label={label || placeholder}
        aria-autocomplete="list"
        aria-expanded={open}
        oninput={onInput}
        onfocus={onFocus}
        onblur={onBlur}
        onkeydown={onKeydown}
      >
    {/if}

    {#if open && !disabled}
      <div class="completion-menu" role="listbox">
        {#if !multi && emptyLabel}
          <button type="button" class="completion-option empty" onmousedown={(event) => event.preventDefault()} onclick={() => choose({label: emptyLabel, value: ''})}>
            <span>{emptyLabel}</span>
          </button>
        {/if}
        {#each filtered as option, index (option.value)}
          <button
            type="button"
            class="completion-option"
            class:active={index === active}
            role="option"
            aria-selected={index === active}
            onmousedown={(event) => event.preventDefault()}
            onclick={() => choose(option)}
          >
            <span>{option.label}</span>
            {#if option.description}<small>{option.description}</small>{/if}
          </button>
        {/each}
        {#if allowCustom && query.trim() && !hasExactQuery()}
          <button
            type="button"
            class="completion-option custom"
            onmousedown={(event) => event.preventDefault()}
            onclick={chooseCustom}
          >
            <span>Add “{query.trim()}”</span>
            <small>custom value</small>
          </button>
        {:else if filtered.length === 0 && !(allowCustom && query.trim())}
          <div class="completion-empty">No match</div>
        {/if}
      </div>
    {/if}
  </div>
</div>

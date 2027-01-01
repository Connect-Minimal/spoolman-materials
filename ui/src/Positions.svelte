<script>
  import { onMount } from 'svelte';
  import { currentSession } from './session.js';
  import Loaded from './loaded.js';
  import { color, current, groups, isEmpty, label, compactWeight } from './materials.js';
  import Picker from './picker.js';
  import BetweenPrints from './between-prints.js';

  let { deviceId, toolId, compact = false, showName = false, fallback } = $props();
  const { host, data, mount, mayEdit } = currentSession();
  const { t } = host;
  const printer = $derived(data.printers[deviceId]);
  const live = $derived(current(printer));
  const tools = $derived(printer?.tools.filter(tool => !toolId || toolId === tool.tool) || []);
  const sections = $derived(groups(tools));
  let editor = $state.raw();
  $effect(() => {
    if (!editor) return;
    const tool = tools.find(p => p.tool === editor.target.tool);
    if (editor.deviceId !== deviceId || !tool || isEmpty(tool)) editor = undefined;
  });
  function open(tool) {
    editor = {
      deviceId, target: tool, title: t(tool.confirm ? 'replace' : 'choose'),
      printing: live?.printing && !tool.confirm, section: live?.section, canSplit: compact
    };
  }
  onMount(mount);
</script>

{#if printer && (tools.length || (!compact && !fallback))}
  <div class={{ positions: true, compact }}>
    {#if compact}
      {#if showName}<h3>{printer.name}</h3>{/if}
      {#each sections as group (group.head)}
        <div class={{ tools: true, many: tools.length > 3 }}>
          {#each group.positions as tool (tool.tool)}
            {const caption = $derived(label(t, tool.tool, group.head ? group.positions : printer.tools))}
            {const active = $derived(tool.active && (!!group.head || live?.printing))}
            {const empty = $derived(isEmpty(tool))}
            {const s = $derived(empty ? undefined : data.spools[tool.spool])}
            {const name = $derived(empty ? t('emptyTool') : tool.confirm ? t('confirmSpool') : s?.name || (tool.spool ? '#' + tool.spool : t('assign')))}
            {const weight = $derived(compactWeight(s, data.unit))}
            {const title = $derived([label(t, tool.tool, printer.tools), active && t('active'), s?.vendor, name, s?.material, s && '#' + s.id, weight].filter(Boolean).join(' · '))}
            <div class="position">
              {#snippet summary()}
                <span class={{ chip: true, blank: !s, active: active && !empty }} style:background={color(s?.color)}></span>
                <span class="description">
                  <span class="meta"><span class="full">{caption}</span><span class="short">{Number(tool.tool.split('.').at(-1)) + 1}</span></span>
                  <span class="name">{s ? s.material || '—' : name}</span>
                </span>
              {/snippet}
              {#if empty}
                <span class="tool vacancy" {title}>{@render summary()}</span>
              {:else}
                <button type="button" class="tool" {title} aria-label={title} aria-haspopup="dialog"
                  disabled={!mayEdit(deviceId) || !host.fleet.device(deviceId)?.connected} onclick={() => open(tool)}>
                  {@render summary()}
                  {#if weight}<span class="weight">{weight}</span>{/if}
                  <svg class="chevron" viewBox="0 0 24 24" width="18" height="18" fill="none" aria-hidden="true">
                    <path d="m6 9 6 6 6-6" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
                  </svg>
                </button>
              {/if}
            </div>
          {/each}
        </div>
      {/each}
    {:else}
      <section class="panel" aria-label={t('loaded')}>
        {#if data.error || data.offline}<p role="status">{t(data.error || 'offline')}</p>{/if}
        {#if tools.length}
          <Loaded {deviceId} {sections} printing={!!live?.printing} {open} />
        {:else}
          <p role="status">{t('noTools')}</p>
        {/if}
        {#if !data.live}<p>{t('previewHelp')}</p>{/if}
      </section>
      {#key deviceId}
        <section class="panel" aria-label={t('betweenUsage')}>
          <h3>{t('betweenUsage')}</h3>
          <BetweenPrints {printer} />
        </section>
      {/key}
    {/if}
  </div>
{:else if fallback}
  {@render fallback()}
{:else if !compact}
  <p role="status">{t(data.error || (data.stale ? 'loading' : 'noTools'))}</p>
{/if}
{#if editor}<Picker {editor} close={() => editor = undefined} />{/if}

<style>
  .positions { min-width:0; display:grid; gap:1rem; grid-template-columns:minmax(0,1fr); color:var(--foreground); font-size:.875rem; line-height:1.35; }
  .panel { min-width:0; display:grid; gap:1rem; grid-template-columns:minmax(0,1fr); padding:clamp(.75rem,2vw,1.5rem); background:var(--card); border-radius:1rem; }
  .position { min-width:0; }
  .tool { display:flex; align-items:center; gap:.6rem; }
  h3 { font-size:1rem; font-weight:600; margin:0; }
  p,.meta,.weight,.vacancy { color:var(--muted-foreground); }
  p { margin:0; }
  button:enabled { cursor:pointer; }
  .tool { width:100%; text-align:start; color:inherit; font:inherit; }
  button:focus-visible { outline:2px solid var(--primary); outline-offset:1px; }
  .chip { box-shadow:inset 0 0 0 1px #8886; flex:none; }
  .chip.active { outline:2px solid var(--primary); outline-offset:2px; }
  .chip.blank { border:1px dashed var(--muted-foreground); box-shadow:none; }
  .description { min-width:0; flex:1; }
  .compact .name { white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  .weight { white-space:nowrap; font-variant-numeric:tabular-nums; }
  .compact .tools { display:flex; gap:.375rem; flex-wrap:wrap; }
  .compact .position { max-width:100%; }
  .compact .tool {
    position:relative; z-index:2; min-height:calc(8 * var(--spacing)); padding:0 calc(1.5 * var(--spacing));
    gap:calc(2 * var(--spacing)); background:var(--secondary); border:1px solid transparent;
    border-radius:var(--radius-sm,3px); font-size:.75rem; line-height:1rem; font-weight:400;
  }
  .compact .tool:enabled:hover { background:var(--secondary); }
  .compact .chevron { flex:none; color:var(--muted-foreground); }
  .compact .chip { width:.9rem; height:.9rem; margin-inline:calc((18px - .9rem) / 2); border-radius:.22rem; }
  .compact .description { display:flex; align-items:center; gap:calc(2 * var(--spacing)); }
  .compact .meta { white-space:nowrap; font-size:inherit; }
  .compact .name { max-width:16rem; font-weight:500; }
  :global([data-slot=device-card]) .compact .many .name { display:none; }
  .short { display:none; }
  :global([data-slot=device-card]) .compact { container: spool-card / inline-size; height:100%; }
  /* PCL clips the card contribution to one line, including the active ring. */
  :global([data-slot=device-card]) .tools { flex-wrap:nowrap; gap:.2rem; }
  :global([data-slot=device-card]) .position { flex:0 1 auto; }
  :global([data-slot=device-card]) .tool { padding:0 .25rem; min-height:0; height:100%; font-size:.78rem; gap:.35rem; border:0; border-radius:.25rem; }
  :global([data-slot=device-card]) .chip { width:auto; height:calc(100% - 6px); aspect-ratio:1; }
  :global([data-slot=device-card]) .chip.active { outline-offset:1px; }
  :global([data-slot=device-card]) button:focus-visible { outline-offset:-2px; }
  :global([data-slot=device-card]) .many .tool { padding-inline:.2rem; gap:.25rem; }
  :global([data-slot=device-card]) .many :is(.weight,svg,.full) { display:none; }
  :global([data-slot=device-card]) .many .short { display:inline; }
  :global([data-slot=device-card]) .many .position { flex-shrink:1; }
  @container spool-card (max-width:20rem) {
    .many .tool .meta,.tools .weight { display:none; }
  }
  :global([data-slot=device-header]) .compact { container: spool-header / inline-size; margin-block-start:calc(-3 * var(--spacing)); }
  @container spool-header (min-width:40rem) {
    .tools { margin-inline-start:calc(36 * var(--spacing)); }
  }
</style>

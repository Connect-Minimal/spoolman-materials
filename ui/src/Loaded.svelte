<script>
  import { sendCommand } from '@prusa/connect-ui/data';
  import Balance from './balance.js';
  import { currentSession } from './session.js';
  import { canUnload, color, diameter, feederEmpty, feederName, filament, isEmpty, label, spoolLink, spoolName, unloadTarget, unloadVerb } from './materials.js';

  let { deviceId, sections, printing, open } = $props();
  const { host, data, mayEdit, change } = currentSession();
  const { t } = host;
  const device = $derived(host.fleet.device(deviceId));
  const tools = $derived(data.printers[deviceId].tools);
  const target = $derived(unloadTarget(tools));
  const connected = $derived(device?.connected && mayEdit(deviceId));
  const offered = $derived(device?.connected && device.capabilities?.includes(unloadVerb));
  const ready = $derived(connected && canUnload(device, printing));
  let confirming = $state('');
  let working = $state(false);
  let problem = $state('');
  let unloadError = $state('');

  async function keep(tool) {
    if (confirming) return;
    confirming = tool.revision;
    problem = '';
    try {
      await change(deviceId, { tool: tool.tool, revision: tool.revision, spool: tool.previous });
    } catch {
      problem = tool.revision;
    } finally { confirming = ''; }
  }

  async function unload(position) {
    if (!ready || working || !position || position !== target) return;
    const id = deviceId;
    const head = position.tool.split('.')[0];
    const args = device.capabilities.includes(unloadVerb + '#tool') ? { tool: head } : undefined;
    working = true;
    unloadError = '';
    try {
      // Only the printer can confirm what happened. An accepted command
      // doesn't unassign the spool or move usage to another position.
      const result = await sendCommand(host.client, id, unloadVerb, args);
      if (id === deviceId && !result.ok) unloadError = 'refused';
    } catch {
      if (id === deviceId) unloadError = 'unloadUnknown';
    } finally { working = false; }
  }
</script>

{#snippet unloadButton(position)}
  <button type="button" class="unload" disabled={!position || !ready || working}
    title={!position || !ready ? t('unloadHeld') : undefined}
    onclick={() => unload(position)}>{t(working ? 'unloading' : 'unload')}</button>
{/snippet}

{#each sections as group (group.head)}
  {const feeder = $derived(!!group.head)}
  {const active = $derived(group.positions.find(p => p === target))}
  <div class="loaded">
    {#if feeder}
      <div class="feeder">
        <h4>{feederName(t, group, sections.length > 1)}</h4>
        {#if offered && !feederEmpty(group.positions)}{@render unloadButton(active)}{/if}
      </div>
    {/if}
    <div class="list">
      {#each group.positions as tool (tool.tool)}
        {const caption = $derived(label(t, tool.tool, feeder ? group.positions : tools))}
        {const empty = $derived(isEmpty(tool))}
        {const s = $derived(!empty && data.spools[tool.spool])}
        {const previous = $derived(tool.confirm && data.spools[tool.previous])}
        {const nfc = $derived(tool.tag && tool.source && tool.source !== 'manual' ? t('source.' + tool.source) : '')}
        {const link = $derived(s && spoolLink(data.spoolmanUrl, s.id))}
        {#if tool.confirm && !empty}
          <div class="confirmation">
            <strong>{caption} · {t('confirmSpool')}</strong>
            <p>{t('held')}</p>
            <div class="actions">
              {#if previous && !previous.archived}
                <button type="button" disabled={!!confirming || !connected || data.offline}
                  onclick={() => keep(tool)}>
                  <span class="sample" style:background={color(previous.color)}></span>
                  <span>{t('keep')}<small>{spoolName(previous)} #{previous.id}</small></span>
                </button>
              {/if}
              <button type="button" disabled={!!confirming || !connected || data.offline}
                onclick={() => open(tool)}>{t('replace')}</button>
            </div>
            {#if problem === tool.revision}<p role="alert">{t('failed')}</p>{/if}
          </div>
        {:else}
          <div class="row" role="group" aria-label={caption}>
            <div class="head">
              <span class="caption">
                {caption}
                {#if !empty && nfc}
                  <span class="nfc" role="img" title={nfc} aria-label={nfc}>
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round">
                      <path d="M4 9a5 5 0 0 1 0 6M8 7a8.5 8.5 0 0 1 0 10M12 5a12 12 0 0 1 0 14M16 3a15.5 15.5 0 0 1 0 18" />
                    </svg>
                  </span>
                {/if}
              </span>
              {#if !feeder && tool.nozzle > 0}<small>{diameter(tool.nozzle)}</small>{/if}
            </div>
            {#if empty}
              <span class="vacancy">{t('emptyTool')}</span>
            {:else}
              <div class="spool">
                <span class={{ chip:true, blank:!s, active:tool.active && (feeder || printing) }}
                  style:background={color(s?.color)} title={tool.active ? t('active') : undefined}></span>
                <div class="description">
                  <div class="identity">
                    {#if link}
                      <a href={link} rel="noopener noreferrer" target="_blank" title={t('openSpool', { id: s.id })}>
                        <span>{spoolName(s)}</span>
                        <span class="number">#{s.id}
                          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"
                            stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                            <path d="M15 3h6v6m0-6L10 14m-1-9H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4" />
                          </svg>
                        </span>
                      </a>
                    {:else}
                      <span>{s ? spoolName(s) + ' #' + s.id : tool.spool ? '#' + tool.spool : t('unassigned')}</span>
                    {/if}
                  </div>
                  {#if s}<small>{filament(s)}</small>{:else if tool.reported}<small>{tool.reported}</small>{/if}
                  {#if tool.loading}<small role="status">{t('pending', { id: tool.loading })}</small>{/if}
                </div>
              </div>
              <div class="quantity">{#if s}<Balance spool={s} />{/if}</div>
              <div class="actions">
                <button type="button" class="tool" aria-haspopup="dialog" disabled={!connected || working}
                  onclick={() => open(tool)}>{t(tool.spool ? 'changeSpool' : 'assignShort')}</button>
                {#if !feeder && offered && active === tool}{@render unloadButton(tool)}{/if}
              </div>
            {/if}
          </div>
        {/if}
      {/each}
    </div>
  </div>
{/each}
{#if unloadError}<p role="alert">{t(unloadError)}</p>{/if}

<style>
  .loaded { min-width:0; container:loaded / inline-size; }
  .list { display:grid; grid-template-columns:auto minmax(0,1fr) auto auto; column-gap:1.4rem; border:1px solid var(--border); border-radius:.75rem; }
  .row,.confirmation { grid-column:1/-1; padding:.65rem .9rem; min-width:0; }
  .row { display:grid; grid-template-columns:subgrid; align-items:center; }
  .row + *,.confirmation + * { border-top:1px solid var(--border); }
  .spool,.identity,.actions,.feeder,a,.number,button { display:flex; align-items:center; }
  .feeder { justify-content:space-between; gap:.5rem; margin-bottom:.55rem; }
  h4 { font-weight:500; margin:0; }
  .head { white-space:nowrap; font-weight:500; }
  .vacancy { grid-column:2/-1; color:var(--muted-foreground); }
  .spool { min-width:0; gap:.75rem; }
  .description,.identity,a { min-width:0; overflow-wrap:anywhere; }
  .identity,a { gap:.35rem; font-weight:600; }
  a { color:inherit; text-decoration:none; }
  a:hover,a:hover .number { color:var(--primary-text,var(--foreground)); }
  a:hover > span:first-child { text-decoration:underline; text-underline-offset:3px; }
  .number { gap:.24rem; flex:none; font-variant-numeric:tabular-nums; }
  .caption { display:flex; align-items:center; gap:.25rem; }
  .nfc { display:inline-flex; flex:none; }
  .nfc,small,.number,p { font-size:.78rem; font-weight:400; color:var(--muted-foreground); }
  small { display:block; }
  .chip,.sample { width:2rem; height:2rem; border-radius:.35rem; box-shadow:inset 0 0 0 1px #8886; flex:none; }
  .chip.active { outline:2px solid var(--primary); outline-offset:2px; }
  .chip.blank { border:1px dashed var(--muted-foreground); box-shadow:none; }
  .quantity { justify-self:end; --quantity-font:600 .9rem/1.25 ui-monospace,monospace; }
  .actions { gap:.45rem; }
  button { gap:.5rem; text-align:start; color:inherit; font:inherit; font-size:.82rem; font-weight:500; padding:.46rem .8rem; border-radius:var(--radius-sm,.35rem); border:1px solid transparent; background:var(--secondary); }
  button:enabled { cursor:pointer; }
  button:enabled:hover { background:var(--accent); }
  button:disabled { opacity:.55; }
  button:focus-visible,a:focus-visible { outline:2px solid var(--primary); outline-offset:2px; }
  .confirmation p { margin:.25rem 0 .7rem; }
  .confirmation .actions { flex-wrap:wrap; }
  .sample { height:1.45rem; width:1.45rem; }
  p[role=alert] { color:var(--destructive-text); }
  @container loaded (max-width:39rem) {
    .list { grid-template-columns:minmax(0,1fr); }
    .row { grid-template-columns:var(--swatch,1.6rem) auto minmax(0,1fr) auto; gap:.2rem .55rem; padding:.75rem; }
    .row:has(.chip:not(.blank)) { --swatch:clamp(1.6rem, 100cqi - 16.5rem, 2.5rem); }
    .head { grid-column:1/3; white-space:normal; }
    .row .actions { grid-column:3/-1; justify-self:end; }
    .head,.row .actions { grid-row:1; margin-bottom:.5rem; }
    .row:has(.vacancy) { grid-template-columns:auto minmax(0,1fr); column-gap:1.4rem; }
    .row:has(.vacancy) .head { grid-column:1; margin-bottom:0; }
    .spool,.description { display:contents; }
    .identity { display:block; grid-column:2/-1; grid-row:2; }
    .description small { grid-column:2/4; align-self:start; overflow-wrap:anywhere; }
    .quantity { grid-column:4; grid-row:3; }
    a { display:inline; }
    .number { display:inline-flex; white-space:nowrap; }
    .chip { grid-column:1; grid-row:2/4; width:100%; height:auto; aspect-ratio:1; }
    button { padding:.45rem .55rem; }
  }
</style>

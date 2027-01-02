<script>
  import { currentSession } from './session.js';
  import { amount, color, isEmpty, label, rows, spoolName } from './materials.js';
  import Picker from './picker.js';

  let { printer, run } = $props();
  const { host: { t }, data, mayEdit, change } = currentSession();
  let editor = $state.raw();
  let error = $state(false);
  const tools = $derived(rows(run));
  const sections = $derived(Array.from({ length: run.section }, (_, i) => i + 1));
  const multi = $derived(run.printing && run.section > 1);
  const active = $derived(printer.current === run.id);
  const date = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
  const total = cells => amount(cells, data.spools, data.unit);
  async function resolve(cell, applied) {
    try { await change(printer.id, { attempt: cell.attempt, applied }, true); }
    catch { error = true; }
  }
</script>

<section>
  {#if !run.printing}
    <time datetime={new Date(run.started).toISOString()}>{date.format(run.started)}</time>
  {/if}
  <div class="scroll">
    <table class={{ job: run.printing, multi }}>
      {#if run.printing || tools.length > 1}
        <thead><tr>
          <th scope="col"><span>{t(tools.every(([id]) => id.includes('.')) ? 'slotHeading' : 'toolHeading')}</span></th>
          {#each sections as n}
            <th scope="col"><span>{run.printing ? t('section', { n }) : t('spool')}</span></th>
          {/each}
          {#if run.section > 1}<th scope="col" class="num"><span>{t('total')}</span></th>{/if}
        </tr></thead>
      {/if}
      <tbody>
        {#each tools as [tool, cells] (tool)}
          <tr>
            <th scope="row">{label(t, tool, printer.tools)}</th>
            {#each sections as n}
              {const c = $derived(cells.find(item => item.section === n))}
              <td>
                {#if c}
                  {const spool = $derived(data.spools[c.spool])}
                  {const title = $derived(run.printing ? t('section', { n }) : t('between'))}
                  {const live = $derived(active && run.printing && n === run.section)}
                  {const empty = $derived(live && printer.tools.some(p => p.tool === tool && isEmpty(p)))}
                  {const review = $derived(data.live && c.pending && !c.sending)}
                  {const syncing = $derived(data.live && c.sending && c.slowWrite)}
                  <button type="button" class="cell" disabled={!mayEdit(printer.id) || empty} aria-haspopup="dialog"
                    title={empty ? t('emptyTool') : syncing ? t('sync') : undefined}
                    onclick={() => editor = { deviceId: printer.id, target: c, editingCell: true, live, title }}>
                    <span class="chip" style:background={color(spool?.color)}></span>
                    <span class="name">
                      <span class="product">{spool ? spoolName(spool) : c.spool ? '#' + c.spool : t('assign')}</span>
                      {#if c.spool && spool}
                        <small>{spool.material} · #{c.spool}{#if multi}<span class="section">{' · ' + title}</span>{/if}</small>
                      {:else if multi}
                        <small class="section">{title}</small>
                      {/if}
                    </span>
                    <span class="num">{total([c])}</span>
                    <span class={{ chevron:true, syncing }} aria-hidden="true">⌄
                      {#if syncing}
                        <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2">
                          <circle cx="8" cy="8" r="6" opacity=".3" />
                          <circle class="spinner" cx="8" cy="8" r="6" pathLength="100" stroke-dasharray="25 25" stroke-linecap="round" />
                        </svg>
                      {/if}
                    </span>
                  </button>
                  {#if review}
                    <div class="review">
                      <p>{t(c.pending > 0 ? 'reviewDebit' : 'reviewCredit', { id: c.pendingSpool, length: Math.abs(c.pending) / 1000 })}</p>
                      <button type="button" onclick={() => resolve(c, true)}>{t('applied')}</button>
                      <button type="button" onclick={() => resolve(c, false)}>{t('retry')}</button>
                    </div>
                  {/if}
                {:else}
                  <small class="none">{t('unused')}</small>
                {/if}
              </td>
            {/each}
            {#if run.section > 1}<td class="num">{total(cells)}</td>{/if}
          </tr>
        {/each}
      </tbody>
      {#if tools.length > 1}
      <tfoot><tr>
        <th scope="row">{t('total')}</th>
        {#each sections as n}
          <td class="num">
            {#if multi}<small class="section">{t('section', { n })}</small>{/if}
            {total(run.cells.filter(c => c.section === n))}
          </td>
        {/each}
        {#if run.section > 1}<td class="num">{total(run.cells)}</td>{/if}
      </tr></tfoot>
      {/if}
    </table>
  </div>
  {#if error}<p role="alert">{t('failed')}</p>{/if}
</section>
{#if editor}<Picker {editor} close={() => editor = undefined} />{/if}

<style>
  section { min-width:0; color:var(--foreground); font-size:.875rem; line-height:1.35; container:usage / inline-size; }
  time { display:block; font-size:.8rem; color:var(--muted-foreground); margin-bottom:.45rem; }
  .scroll { position:relative; overflow-x:auto; border:1px solid var(--border); border-radius:.75rem; }
  table { font-size:.85rem; border-collapse:separate; border-spacing:0; text-align:start; width:100%; }
  th,td { padding:.6rem .75rem; text-align:start; vertical-align:middle; border-bottom:1px solid var(--border); }
  thead th,tfoot td,tfoot th { background:var(--surface); font-weight:600; }
  tfoot td,tfoot th,tbody:last-child tr:last-child > * { border:none; }
  /* Preserve the job's column labels for screen readers and the widths for totals. */
  .job thead th { height:0; padding-block:0; border:0; }
  .job thead span { position:absolute; clip-path:inset(50%); width:1px; height:1px; overflow:hidden; white-space:nowrap; }
  th:first-child { position:sticky; inset-inline-start:0; z-index:1; width:5rem; white-space:nowrap; }
  tbody th { background:var(--card); font-weight:400; }
  td:has(.cell) { padding:.2rem .3rem; min-width:14rem; }
  .cell { border:none; display:flex; gap:.5rem; align-items:center; width:100%; text-align:start; font:inherit; background:none; color:inherit; padding:.3rem .45rem; border-radius:.4rem; }
  button:enabled { cursor:pointer; }
  .cell:enabled:hover,.cell:focus-visible { background:var(--muted); }
  .name { display:grid; flex:1; min-width:5.5rem; overflow-wrap:anywhere; }
  .product { font-weight:500; }
  .chip { width:1.15rem; height:1.15rem; flex:none; box-shadow:inset 0 0 0 1px #8886; border-radius:.22rem; }
  .num { text-align:end; white-space:nowrap; font-variant-numeric:tabular-nums; }
  th.num { width:6rem; }
  small,.chevron { font-size:.77rem; color:var(--muted-foreground); }
  .review { padding:.5rem; font-size:.8rem; }
  .review button { padding:.35rem .55rem; border:1px solid var(--border); border-radius:.4rem; }
  /* Keep the chevron's footprint and move two opposite arcs around a fixed ring. */
  .syncing { position:relative; display:grid; place-items:center; color:transparent; }
  .syncing svg { position:absolute; color:var(--muted-foreground); }
  @keyframes spin { to { stroke-dashoffset:-100; } }
  @media (prefers-reduced-motion:no-preference) {
    .spinner { animation:spin .9s linear infinite; }
  }
  .section { display:none; }

  @container usage (max-width:39rem) {
    .job td:has(.cell),.job .name { min-width:0; }
    .multi,.multi tbody,.multi tfoot { display:block; }
    .multi thead,.multi td:has(.none) { position:absolute; width:1px; height:1px; overflow:hidden; clip-path:inset(50%); }
    .multi tr { display:flex; flex-wrap:wrap; justify-content:space-between; }
    .multi th,.multi td { position:static; width:auto; border:0; padding:0; }
    .multi tbody tr { padding:.625rem .75rem .375rem; }
    .multi tbody tr + tr,.multi tfoot { border-top:1px solid var(--border); }
    .multi tbody th,.multi tbody td.num { order:-1; font-weight:600; padding-bottom:.1875rem; }
    .multi td:has(.cell) { width:100%; }
    .multi .cell { padding:.375rem 0; }
    .multi .section { display:inline; }
    .multi tfoot { background:var(--surface); padding:.6rem .75rem; }
    .multi tfoot tr { gap:.125rem .75rem; }
    .multi tfoot td:not(:last-child) { font-weight:400; text-align:start; }
    .multi tfoot td:nth-last-child(2) { text-align:end; }
    .multi tfoot .section { display:block; font-weight:400; margin-bottom:.125rem; }
    /* Start the grand total on its own line after all section totals. */
    .multi tfoot tr::after { content:''; flex-basis:100%; height:.3125rem; }
    .multi tfoot th,.multi tfoot td:last-child { order:1; }
  }
</style>

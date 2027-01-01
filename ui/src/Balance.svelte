<script>
  import { fraction, remaining } from './materials.js';
  import { currentSession } from './session.js';
  let { spool } = $props();
  const { host: { t }, data } = currentSession();
  const fill = $derived(fraction(spool));
  const value = $derived(remaining(spool, data.unit));
  const title = $derived(fill == null ? value : t('balance', {
    value, total: remaining({ ...spool, remaining: spool.initial }, data.unit),
  }));
</script>

{#if value}
  <span class="balance" {title}>
    <span>{value}</span>
    {#if fill != null}
      <span class="track" aria-hidden="true"><span style:width={fill * 100 + '%'}></span></span>
    {/if}
  </span>
{/if}

<style>
  .balance { display:grid; gap:.28rem; text-align:end; white-space:nowrap; flex:none; min-width:4rem; font:var(--quantity-font,500 .85rem/1.25 ui-monospace,monospace); font-variant-numeric:tabular-nums; }
  .track { display:block; height:.25rem; background:var(--border); border-radius:1rem; overflow:hidden; }
  .track span { display:block; height:100%; border-radius:inherit; background:#ed682f; }
  @container loaded (max-width:39rem) {
    .balance { display:flex; flex-direction:row-reverse; align-items:center; gap:.5rem; }
    .balance > span:first-child { min-width:7ch; }
    .track { width:clamp(1.5rem, 100cqi - 17rem, 4rem); }
  }
</style>

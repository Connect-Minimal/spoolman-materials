<script>
  import { onMount } from 'svelte';
  import Balance from './balance.js';
  import { choices, color, filament, spoolName } from './materials.js';
  import { currentSession } from './session.js';

  let { selected = 0, choose, disabled = false, allowClear = true } = $props();
  const { host: { t }, data } = currentSession();
  let search = $state('');
  let field;
  const results = $derived(choices(data.spools, search));
  onMount(() => field.focus());
</script>

<div class="chooser">
  <input type="search" bind:this={field} bind:value={search} placeholder={t('search')} aria-label={t('search')}
    onkeydown={(e) => {
      if (e.key === 'Enter' && !e.isComposing && results.length && !disabled && !data.offline) {
        e.preventDefault();
        choose(results[0].id);
      }
    }} />
  <div class="results">
    {#if data.offline}<p role="status">{t('offline')}</p>{/if}
    {#each results as spool (spool.id)}
      <button type="button" disabled={disabled || data.offline} class={{ chosen: spool.id === selected }} aria-pressed={spool.id === selected}
        onclick={() => choose(spool.id)}>
        <small class="number">#{spool.id}</small>
        <span class="swatch" style:background={color(spool.color)}></span>
        <span class="info">
          <strong>{spoolName(spool)}</strong>
          <small>{[filament(spool), spool.location].filter(Boolean).join(' · ')}</small>
        </span>
        <Balance {spool} />
      </button>
    {:else}
      {#if !data.offline}<p>{t('empty')}</p>{/if}
    {/each}
  </div>
  {#if allowClear && selected}
    <button class="clear" type="button" {disabled} onclick={() => choose(0)}>{t('clear')}</button>
  {/if}
</div>

<style>
  .chooser { display:grid; gap:.65rem; font-size:.875rem; min-width:0; }
  input { color:inherit; width:100%; font:inherit; padding:.625rem .75rem; background:var(--card); border:1px solid var(--border); border-radius:.55rem; }
  input:focus-visible,button:focus-visible { outline:2px solid var(--primary); outline-offset:-2px; }
  .results { overflow-y:auto; max-height:min(22rem,43dvh); overscroll-behavior:contain; }
  button { border:none; background:none; font:inherit; color:inherit; cursor:pointer; width:100%; display:flex; align-items:center; gap:.7rem; text-align:start; padding:.625rem; border-radius:.45rem; font-variant-numeric:tabular-nums; }
  button:hover,button.chosen { background:var(--muted); }
  button:disabled { opacity:.6; cursor:default; }
  .info { flex:1; display:grid; min-width:0; overflow-wrap:anywhere; }
  .number { flex:none; min-width:2rem; font-variant-numeric:tabular-nums; }
  strong { font-weight:600; }
  .chosen { box-shadow:inset 3px 0 #ed682f; }
  .swatch { flex:none; width:1.55rem; height:1.55rem; border-radius:.3rem; box-shadow:inset 0 0 0 1px #8886; }
  small,p,.clear { color:var(--muted-foreground); }
  small { font-size:.78rem; }
  p { padding:1rem .5rem; }
  .clear { justify-content:center; }
  @media(max-width:32rem) {
    button { padding:.6rem .25rem; gap:.45rem; }
    .number { min-width:1.5rem; }
    .swatch { width:1.25rem; height:1.25rem; }
  }
</style>

<script>
  import { onMount } from 'svelte';
  import { currentSession } from './session.js';
  import { call, reader } from './live.js';
  import { amount } from './materials.js';
  import Usage from './usage.js';
  let { jobId, compact = false } = $props();
  const { host, data, mount } = currentSession();
  const { t } = host;
  let stored = $state.raw();
  let failed = $state(false);
  const recent = $derived(jobId && Object.values(data.printers).find(p => p.runs.some(r => r.job === jobId)));
  const printer = $derived(recent || (stored?.jobId === jobId && stored?.value));
  const run = $derived(printer?.runs?.find(r => r.job === jobId));
  onMount(mount);
  $effect(() => {
    failed = false;
    if (!jobId || recent || data.stale) return;
    const id = jobId;
    const abort = new AbortController();
    const signal = AbortSignal.any([host.signal, abort.signal]);
    const refresh = reader(signal, async () => {
      try {
        return await call(host, 'readConsumption', 'GET', '/jobs/{job}', { path: { job: id } }, signal);
      } catch (error) {
        if (!signal.aborted) { stored = undefined; failed = true; }
        throw error;
      }
    }, value => { stored = { jobId: id, value }; failed = false; });
    $effect(() => {
      // The open job follows inventory settlement and edits from other
      // browsers. Avoid refetching every old list row on each meter tick.
      if (compact) data.revision;
      else data.printers;
      void refresh();
    });
    return () => abort.abort();
  });
</script>

{#if compact}
  <span>{run?.cells.length ? amount(run.cells, data.spools, data.unit) : '—'}</span>
{:else if run?.cells.length}
  <Usage {printer} {run} />
{:else}
  <p>{t(data.error || (failed ? 'unavailable' : 'noUsage'))}</p>
{/if}
<style>
  span { font-variant-numeric:tabular-nums; white-space:nowrap; }
  p { color:var(--muted-foreground); font-size:.875rem; }
</style>

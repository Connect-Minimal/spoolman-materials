<script>
  import { currentSession } from './session.js';
  import { call } from './live.js';
  import Usage from './usage.js';

  let { printer } = $props();
  const { host } = currentSession();
  const { t } = host;
  let cursors = $state([]);
  let page = $state.raw();
  let error = $state(false);

  // Only a complete snapshot can be filtered locally. A page of recent
  // prints can otherwise hide every purge the printer has recorded.
  const complete = $derived(!printer.more && !cursors.length);
  const activity = $derived(complete ? printer : page);
  const runs = $derived(activity?.runs.filter(run => !run.printing && run.cells.length) ?? []);
  $effect(() => {
    if (complete) return;
    const controller = new AbortController();
    const signal = AbortSignal.any([host.signal, controller.signal]);
    const query = { filter: 'idle', before: cursors.at(-1) || '' };
    call(host, 'readActivity', 'GET', '/printers/{id}/activity', { path: { id: printer.id }, query }, signal)
      .then(value => { if (!signal.aborted) { page = value; error = false; } })
      .catch(() => { if (!signal.aborted) error = true; });
    return () => controller.abort();
  });
  function navigate(older) {
    if (older) cursors.push(runs.at(-1).id);
    else cursors.pop();
    error = false;
    page = undefined;
  }
</script>

{#if error && !complete}<p role="alert">{t('unavailable')}</p>{/if}
{#each runs as run (run.id)}
  <Usage {printer} {run} />
{:else}
  {#if !error || complete}<p>{t(activity ? 'noUsage' : 'loadingUsage')}</p>{/if}
{/each}
{#if cursors.length || (activity?.more && runs.length)}
  <div class="pages">
    {#if cursors.length}<button type="button" onclick={() => navigate(false)}>{t('newer')}</button>{/if}
    {#if activity?.more && runs.length}<button type="button" onclick={() => navigate(true)}>{t('more')}</button>{/if}
  </div>
{/if}

<style>
  p { margin:0; color:var(--muted-foreground); }
  .pages { display:flex; gap:.75rem; justify-content:center; }
  button { border:1px solid var(--border); border-radius:.65rem; color:inherit; font:inherit; padding:.45rem .7rem; background:var(--card); cursor:pointer; }
  button:hover { background:var(--muted); }
  button:focus-visible { outline:2px solid var(--primary); outline-offset:1px; }
</style>

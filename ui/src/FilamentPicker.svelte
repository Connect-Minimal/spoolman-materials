<script>
  import { onMount } from 'svelte';
  import { currentSession } from './session.js';
  import { isEmpty, loadPick } from './materials.js';
  import Chooser from './chooser.js';

  let { deviceId, toolId, action = 'load', onpick, onbusy, onclose, fallback } = $props();
  const { host: { t }, mount, mayEdit, data, change } = currentSession();
  const tool = $derived(data.printers[deviceId]?.tools.find(p => p.tool === toolId));
  const printer = $derived(currentSession().host.fleet.device(deviceId));
  const canLoad = $derived(printer?.connected && !printer.dialog &&
    ['IDLE','READY','FINISHED','STOPPED'].includes(printer.state?.['/state']));
  let busy = $state(false);
  let message = $state('');
  onMount(mount);
  async function choose(id) {
    if (busy) return;
    const target = { tool: toolId, revision: tool.revision, spool: id, loading: true };
    const device = deviceId;
    busy = true;
    onbusy?.(true);
    try {
      const result = await onpick(loadPick(data.spools[id]));
      if (result?.kind !== 'accepted') {
        message = result?.unknown ? 'uncertain' : 'refused';
        return;
      }
      await change(device, target);
      onclose();
    } catch { message = 'uncertain'; }
    finally { busy = false; onbusy?.(false); }
  }
</script>
{#if tool && (busy || canLoad && !tool.loading && mayEdit(deviceId) && !data.offline)}
  <div class="menu">
    <strong>{t(action === 'load' ? 'load' : 'change')}</strong>
    {#if message}<p role="alert">{t(message)}</p>{/if}
    <Chooser selected={isEmpty(tool) ? 0 : tool.spool} {choose} disabled={busy} allowClear={false} />
  </div>
{:else}
  {@render fallback?.()}
{/if}
<style>
  .menu { padding:1rem; display:grid; gap:.75rem; min-width:min(21rem,82vw); }
</style>

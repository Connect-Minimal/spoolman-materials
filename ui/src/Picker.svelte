<script>
  import { onMount } from 'svelte';
  import Chooser from './chooser.js';
  import { currentSession } from './session.js';
  import { label, spoolName } from './materials.js';

  let { editor, close } = $props();
  const { host: { t }, change, data } = currentSession();
  let dialog;
  let next = $state(false);
  let busy = $state(false);
  let error = $state('');
  const previous = $derived(editor.target.confirm && data.spools[editor.target.previous]);
  const title = $props.id();
  onMount(() => {
    dialog.showModal();
    dialog.querySelector('input[type=search]')?.focus();
    return () => dialog.close();
  });

  async function choose(id) {
    if (busy) return;
    busy = true;
    try {
      const { target, deviceId, editingCell } = editor;
      await change(deviceId, { tool: target.tool, revision: target.revision, spool: id,
        cell: editingCell ? target.id : '', next });
      close();
    } catch (e) {
      error = e?.status === 403 ? 'denied' : 'failed';
    } finally { busy = false; }
  }
</script>

<dialog bind:this={dialog} aria-labelledby={title} onclose={close}>
  <header>
    <h3 id={title}>{label(t, editor.target.tool, data.printers[editor.deviceId]?.tools)} · {editor.title}</h3>
    <button type="button" aria-label={t('close')} onclick={close}>×</button>
  </header>
  {#if editor.target.confirm}
    <p>{t('held')}</p>
    {#if previous && !previous.archived}
      <button class="keep" type="button" disabled={busy} onclick={() => choose(previous.id)}>{t('keep')} · {spoolName(previous)} #{previous.id}</button>
    {/if}
  {:else if editor.printing && !editor.editingCell}
    {#if editor.canSplit}
      <label><input type="checkbox" bind:checked={next} />{t('next')}</label>
    {/if}
    <p>{next ? t('fromNow') : t('retroactive', { n: editor.section })}</p>
  {:else if editor.editingCell}
    <p>{t(editor.live ? 'editCurrent' : 'editHistory')}</p>
  {/if}
  {#if error}<p role="alert">{t(error)}</p>{/if}
  <Chooser selected={editor.target.spool} {choose} disabled={busy} />
</dialog>

<style>
  dialog { position:fixed; inset:0; margin:auto; width:min(31rem,94vw); max-height:92dvh; overflow:auto; padding:1.1rem; border:1px solid var(--border); background:var(--popover,var(--card)); color:var(--foreground); border-radius:1rem; box-shadow:0 16px 56px #0003; font-size:.875rem; }
  dialog::backdrop { background:#080b1259; }
  header,label { display:flex; gap:.6rem; align-items:center; margin-bottom:.65rem; }
  header { justify-content:space-between; }
  h3 { font-size:1rem; font-weight:600; margin:0; }
  button { border:none; background:none; color:inherit; cursor:pointer; font-size:1.3rem; line-height:1; padding:.3rem; }
  .keep { font-size:.9rem; background:var(--muted); padding:.6rem; margin-bottom:.7rem; border-radius:.5rem; width:100%; }
  input { accent-color:var(--primary); }
  p { color:var(--muted-foreground); margin:0 0 .8rem; }
  p[role=alert] { color:var(--destructive-text); }
</style>

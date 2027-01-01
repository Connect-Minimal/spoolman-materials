import { call, reader, watch, deviceEvents } from './live.js';

let session;
export const currentSession = () => session;

export function setup(host) {
  const data = $state({ printers: {}, spools: {}, stale: true, error: '', offline: false, live: false, revision: 0, unit: 'g', spoolmanUrl: '' });
  let views = 0, owner, refresh, generation = 0;
  const mayEdit = id => !!host.fleet.device(id)?.actions?.includes('operate') && !data.stale;
  function mount() {
    if (++views === 1) {
      owner = new AbortController();
      const signal = AbortSignal.any([owner.signal, host.signal]);
      refresh = reader(signal, async () => {
        const start = generation;
        try {
          const result = await call(host, 'readMaterials', 'GET', '/materials', {}, signal);
          return { start, result };
        } catch (e) {
          if (!signal.aborted) {
            data.error = e?.body?.code === 'setup' ? 'setup' : 'unavailable';
            data.stale = true;
          }
          throw e;
        }
      }, ({ start, result }) => {
        if (start !== generation) return;
        Object.assign(data, result, { spools: result.spools || {}, stale: false, error: '' });
      });
      const timer = setInterval(refresh, 15000);
      signal.addEventListener('abort', () => clearInterval(timer), { once: true });
      watch({ client: host.client, signal }, [host.namespace + '.materials.changed', ...deviceEvents], refresh);
    }
    return () => { if (!--views) owner.abort(); };
  }
  async function change(id, body, review = false) {
    await call(host, review ? 'reviewTransfer' : 'selectSpool', review ? 'POST' : 'PUT',
      '/printers/{id}/' + (review ? 'review' : 'selection'), { path: { id }, body });
    generation++;
    data.revision++;
    await refresh();
  }
  session = { host, data, mount, mayEdit, change };
}

// PCL's import map supplies Svelte and the native controls at runtime.
import { cp, mkdir, readFile, writeFile } from 'node:fs/promises';
import { compile, compileModule } from 'svelte/compiler';

const src = new URL('./src/', import.meta.url);
const out = new URL('../dist/ui/', import.meta.url);
const manifest = new URL('../module.yaml', import.meta.url);
const version = (await readFile(manifest, 'utf8')).match(/^version: (\S+)$/m)?.[1];
if (!version) throw new Error('Missing module version');

// PCL versions the entry URL. Relative imports need the same version so an
// open printer page picks up the new picker and its request format together.
async function emit(name, code) {
  const js = code.replace(/(\bfrom\s+['"]\.\/[\w-]+\.js)(['"])/g, `$1?v=${encodeURIComponent(version)}$2`);
  await writeFile(new URL(name, out), js);
}

await mkdir(out, { recursive: true });
await cp(manifest, new URL('../module.yaml', out));
await cp(new URL('locales', src), new URL('locales', out), { recursive: true });
for (const name of ['index.js', 'live.js', 'materials.js']) {
  await emit(name, await readFile(new URL(name, src), 'utf8'));
}
for (const [source, target] of [
  ['Balance.svelte', 'balance.js'],
  ['BetweenPrints.svelte', 'between-prints.js'],
  ['Loaded.svelte', 'loaded.js'],
  ['Positions.svelte', 'positions.js'],
  ['FilamentPicker.svelte', 'filament-picker.js'],
  ['Chooser.svelte', 'chooser.js'],
  ['Picker.svelte', 'picker.js'],
  ['Usage.svelte', 'usage.js'],
  ['Job.svelte', 'job.js'],
  ['Print.svelte', 'print.js'],
  ['session.svelte.js', 'session.js'],
]) {
  const code = await readFile(new URL(source, src), 'utf8');
  const options = { filename: source, generate: 'client' };
  const result = source.endsWith('.svelte')
    ? compile(code, { ...options, css: 'injected', runes: true })
    : compileModule(code, options);
  if (result.warnings.length) throw new Error(result.warnings.map((w) => w.message).join('\n'));
  // PCL beta.4's Svelte 5.57.2 runtime initializes DOM operations on mount.
  // Omit only the newer compiler's redundant side-effect import.
  const js = result.js.code
    .replace(/^import 'svelte\/internal\/init-operations';\n/, '')
    // Svelte 5.63.1 uses set_property, which PCL beta.4 doesn't export.
    // Restore the previous compiler's native button.disabled assignment.
    .replace(/^(\s*)\$\.set_property\((button(?:_\d+)?), 'disabled', (.+)\);$/gm, '$1$2.disabled = $3;');
  if (js.includes('$.set_property')) {
    throw new Error(`Unsupported PCL runtime helper in ${source}: set_property`);
  }
  // PCL beta.4 exposes a limited Svelte import map. A new compiler can
  // silently add runtime imports that would break every slot at load time.
  for (const [, name] of js.matchAll(/import [^;]*?['"](svelte[^'"]*)['"]/g)) {
    if (!['svelte', 'svelte/internal/client', 'svelte/internal/disclose-version'].includes(name)) {
      throw new Error('Unsupported PCL runtime import: ' + name);
    }
  }
  await emit(target, js);
}

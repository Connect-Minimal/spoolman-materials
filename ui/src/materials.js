export function color(value) {
  const text = value?.replace(/^#/, '');
  return /^[0-9a-f]{6}([0-9a-f]{2})?$/i.test(text) ? '#' + text.slice(0, 6) : undefined;
}

export function loadPick(spool) {
  const type = /^[\w-]{1,7}$/.test(spool.material) ? spool.material : '';
  const hex = color(spool.color);
  return hex ? { type, color: hex } : { type };
}

export function choices(spools, query) {
  const parts = query.toLowerCase().trim().split(/\s+/);
  // Enter selects the first result. A spool number must never pick a
  // different spool just because its name sorts first.
  if (parts.length === 1 && /^\d+$/.test(parts[0])) parts[0] = '#' + parts[0];
  return Object.values(spools).filter((s) => {
    if (s.archived) return false;
    const description = [s.vendor, s.material, s.name, '#' + s.id, s.location].join(' ').toLowerCase();
    return parts.every(part => /^#\d+$/.test(part) ? s.id === Number(part.slice(1)) : description.includes(part));
  }).sort((a, b) => a.material.localeCompare(b.material) || a.name.localeCompare(b.name) || a.id - b.id);
}

export function label(t, id, tools = []) {
  const [head, slot] = id.split('.');
  const name = () => t('tool', { n: Number(head) + 1 });
  if (slot !== undefined) {
    const position = t('slot', { n: Number(slot) + 1 });
    return tools.some(p => !p.tool.startsWith(head + '.')) ? name() + ' · ' + position : position;
  }
  return tools.length === 1 && tools[0].tool === id ? t('extruder') : name();
}

export function groups(tools) {
  const byHead = Map.groupBy(tools, p => p.tool.includes('.') ? p.tool.split('.')[0] : '');
  return [...byHead].map(([head, positions]) => ({ head, positions }));
}

export function feederName(t, group, multiple) {
  const tool = group.positions[0];
  return [tool.feeder || t('mmu'), multiple && label(t, group.head), diameter(tool.nozzle)].filter(Boolean).join(' · ');
}

const fmt = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });
export const diameter = value => value > 0 ? fmt.format(value) + ' mm' : '';

export const unloadVerb = 'core.command.unload_filament';

// PCL reports an empty material abbreviation for an empty position. An
// omitted reading gives us no evidence against the existing assignment.
export const isEmpty = tool => tool.reported === '';

export function feederEmpty(positions) {
  return positions.every(isEmpty) || positions.some(p => p.active && isEmpty(p));
}

// The unqualified command operates on the active physical head. An MMU
// shares that head across its slots, including printers with only one slot.
export function unloadTarget(tools) {
  const active = tools.filter(tool => tool.active);
  const target = tools.length === 1 && !tools[0].tool.includes('.') ? tools[0]
    : active.length === 1 ? active[0] : undefined;
  if (!target || target.confirm || target.loading || isEmpty(target) || !(target.reported || target.spool)) return;
  return target;
}

export function canUnload(device, printing) {
  return !!device?.connected && !printing && !device.dialog && device.state?.['/dialog/id'] == null &&
    ['IDLE', 'READY', 'FINISHED', 'STOPPED'].includes(device.state?.['/state']) &&
    !!device.actions?.includes('operate') && !!device.capabilities?.includes(unloadVerb) &&
    (device.verbs == null || device.verbs.includes(unloadVerb)) &&
    (device.accepts == null || device.accepts.includes(unloadVerb));
}

export function spoolLink(base, id) {
  if (!Number.isSafeInteger(id) || id < 1 || !URL.canParse(base)) return '';
  const url = new URL(base);
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password) return '';
  url.pathname = url.pathname.replace(/\/+$/, '') + '/spool/show/' + id;
  return url.href;
}
export function amount(cells, spools, unit) {
  let mm = 0, grams = 0;
  for (const cell of cells) {
    const spool = spools[cell.spool];
    mm += cell.um / 1000;
    if (spool?.diameter > 0 && spool.density > 0) {
      grams += cell.um * Math.PI * (spool.diameter / 2) ** 2 * spool.density / 1e6;
    } else unit = 'mm';
  }
  const value = unit === 'g' ? grams : mm;
  return (value > 0 && value < 0.01 ? '<0.01' : fmt.format(value)) + ' ' + unit;
}

export function rows(run) {
  const grouped = Map.groupBy(run.cells, c => c.tool);
  return [...grouped].sort(([a], [b]) => a.localeCompare(b, undefined, { numeric: true }));
}

export function current(printer) {
  return printer?.runs.find(r => r.id === printer.current);
}

const weights = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 });

export function compactWeight(spool, unit = 'g') {
  if (unit === 'mm' && spool?.density > 0 && spool.diameter > 0) return remaining(spool, unit);
  return spool?.remaining == null ? '' : fmt.format(Math.round(spool.remaining)) + ' g';
}

export function fraction(spool) {
  if (spool?.remaining == null || !(spool.initial > 0)) return null;
  return Math.max(0, Math.min(1, spool.remaining / spool.initial));
}

export function spoolName(s) {
  const name = s.name?.trim() || s.material;
  const vendor = s.vendor?.trim();
  if (!vendor || name?.toLowerCase().startsWith(vendor.toLowerCase() + ' ')) return name;
  return [vendor, name].filter(Boolean).join(' ');
}

export function filament(s) {
  return [s.material, diameter(s.diameter)].filter(Boolean).join(' · ');
}

export function remaining(spool, unit) {
  if (spool?.remaining == null) return '';
  if (unit === 'mm' && spool.diameter > 0 && spool.density > 0) {
    return fmt.format(Math.round(spool.remaining * 1000 / (Math.PI * (spool.diameter / 2) ** 2 * spool.density))) + ' mm';
  }
  return weights.format(spool.remaining) + ' g';
}

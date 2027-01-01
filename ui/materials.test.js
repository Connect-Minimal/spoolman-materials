import { test } from 'node:test';
import assert from 'node:assert/strict';
import { canUnload, diameter, feederEmpty, isEmpty, spoolLink, unloadTarget, unloadVerb } from './src/materials.js';
import { compactWeight, feederName, groups, filament, fraction, spoolName, amount, choices, color, current, label, loadPick, remaining, rows } from './src/materials.js';

const black = { id: 2, name: 'Galaxy Black', material: 'PETG', vendor: 'Prusament', location: 'Box 1', color: '111122', diameter: 1.75, density: 1.24, remaining: 525 };
const stock = { 2: black, 4: { ...black, id: 4, material: 'PLA' }, 7: { ...black, id: 7, archived: true } };
test('search combines product, location, type and physical ID', () => {
  assert.deepEqual(choices(stock, 'galaxy PETG box'), [black]);
  assert.deepEqual(choices(stock, 'Prusa #4'), [stock[4]]);
  assert.equal(choices(stock, '').length, 2);
});
test('a spool number selects the exact spool ahead of similarly numbered spools', () => {
  const spools = [
    { ...black, id:24, name:'Galaxy Green' },
    { ...black, id:25, name:'Pineapple Yellow' },
    { ...black, id:2, name:'Simply Green' }
  ];
  for (const query of ['#2', 'green #2', '2']) {
    assert.deepEqual(choices(spools, query).map(s => s.id), [2]);
  }
  assert.deepEqual(choices(spools, '#1'), []);
  assert.equal(choices(spools, 'box 1').length, 3);
});
test('the load command receives only valid type and color', () => {
  assert.deepEqual(loadPick(black), { type: 'PETG', color: '#111122' });
  assert.deepEqual(loadPick({ material: 'unknown material', color: 'red' }), { type: '' });
  assert.equal(color('#fafafa00'), '#fafafa');
  assert.equal(color('url(https://example.org)'), undefined);
});
test('only assigned spools get a direct Spoolman link, preserving the web root', () => {
  assert.equal(spoolLink('http://spoolman:7912', 17), 'http://spoolman:7912/spool/show/17');
  assert.equal(spoolLink('https://example.org/inventory/', 2), 'https://example.org/inventory/spool/show/2');
  for (const id of [0, -1, undefined, '1', '1/other']) assert.equal(spoolLink('https://example.org', id), '');
  for (const base of ['', 'bad', 'javascript:alert(1)', 'https://user@example.org']) assert.equal(spoolLink(base, 1), '');
});
test('the global unit applies to compact balances, full balances and usage', () => {
  const mm = new Intl.NumberFormat().format(Math.round(525000 / (Math.PI * 0.875 ** 2 * 1.24))) + ' mm';
  assert.equal(compactWeight(black), '525 g');
  assert.equal(compactWeight(black, 'mm'), mm);
  assert.equal(remaining(black, 'mm'), mm);
  assert.equal(amount([{spool:2, um:2000}], stock, 'mm'), '2 mm');
  assert.equal(remaining({...black, density:0}, 'mm'), '525 g');
  assert.equal(diameter(undefined), '');
});
test('an empty reading takes precedence over a remembered spool, while missing telemetry does not', () => {
  const assigned = {tool:'0', spool:2, tag:'tag', source:'uid'};
  const empty = {...assigned, reported:''};
  assert.equal(isEmpty(empty), true);
  assert.equal(isEmpty({...empty, confirm:true}), true);
  assert.equal(unloadTarget([empty]), undefined);
  assert.equal(isEmpty(assigned), false);
  assert.equal(unloadTarget([assigned]), assigned);
  assert.equal(isEmpty({reported:null}), false);
  assert.equal(isEmpty({reported:'PLA',spool:0}), false);
});
test('hide the shared unload control for an empty feeder or an explicitly empty active slot', () => {
  const loaded = {tool:'0.0',reported:'PLA'};
  const empty = {tool:'0.1',spool:2,reported:''};
  assert.equal(feederEmpty([empty]), true);
  assert.equal(feederEmpty([loaded,{...empty,active:true}]), true);
  assert.equal(feederEmpty([{...loaded,active:true},empty]), false);
  assert.equal(feederEmpty([loaded,empty]), false);
  assert.equal(feederEmpty([{tool:'0.2'},empty]), false);
});
test('unload targets a lone head or one active position, never a guessed tool', () => {
  const head = { tool:'0', spool:2 };
  const active = { tool:'7', active:true, reported:'PLA' };
  const slot = { tool:'0.3', active:true, spool:2 };
  assert.equal(unloadTarget([head]), head);
  assert.equal(unloadTarget([head, active]), active);
  assert.equal(unloadTarget([{tool:'0.0',spool:3},slot]), slot);
  assert.equal(unloadTarget([head,{tool:'1',spool:1}]), undefined);
  assert.equal(unloadTarget([active,slot]), undefined);
  assert.equal(unloadTarget([{ ...slot, active:false }]), undefined);
  for (const update of [{reported:''},{loading:1},{confirm:true}]) assert.equal(unloadTarget([{...head,...update}]), undefined);
});
test('unload requires an operable idle device that permits the command', () => {
  const printer = {connected:true, state:{'/state':'IDLE'}, actions:['operate'], capabilities:[unloadVerb]};
  assert.equal(canUnload(printer, false), true);
  assert.equal(canUnload(printer, true), false);
  for (const update of [{connected:false},{actions:[]},{capabilities:[]},{verbs:[]},{accepts:[]},{dialog:{}}]) {
    assert.equal(canUnload({...printer,...update}, false), false);
  }
  for (const state of ['PRINTING','PAUSED','BUSY','ATTENTION','UNKNOWN']) {
    assert.equal(canUnload({...printer,state:{'/state':state}}, false), false);
  }
});
test('use millimetres for totals if a cell has no density', () => {
  const measured = [{ spool: 2, um: 1000000 }];
  assert.equal(amount(measured, stock, 'g'), new Intl.NumberFormat().format(2.98) + ' g');
  assert.equal(amount([...measured, { spool: 0, um: 1000 }], stock, 'g'), new Intl.NumberFormat().format(1001) + ' mm');
  assert.equal(remaining(black, 'g'), '525 g');
  assert.equal(remaining({}, 'g'), '');
});
test('tools and MMU slots sort naturally without merging repeated sections', () => {
  const run = { id: 'job', cells: [{ tool: '0.10' }, { tool: '0.2' }, { tool: '0.2' }] };
  assert.equal(current({ current: 'job', runs: [run] }), run);
  assert.equal(rows(run)[0][0], '0.2');
  assert.equal(rows(run)[0][1].length, 2);
  assert.equal(label((key, { n }) => key + ' ' + n, '0.2'), 'slot 3');
});

test('display a single product name, secondary filament details and physical balance', () => {
  const s = { ...black, initial: 1073, remaining: 512.785 };
  assert.equal(spoolName(s), 'Prusament Galaxy Black');
  assert.equal(spoolName({ ...s, name: 'Prusament Galaxy Black' }), spoolName(s));
  assert.equal(filament(s), 'PETG · ' + new Intl.NumberFormat().format(1.75) + ' mm');
  assert.equal(remaining(s, 'g'), new Intl.NumberFormat().format(512.8) + ' g');
  assert.equal(compactWeight(s), '513 g');
  assert.equal(compactWeight({ remaining: null }), '');
  assert.equal(fraction(s), 512.785 / 1073);
  assert.equal(fraction(black), null);
  assert.equal(fraction({ ...s, initial: 0 }), null);
  assert.equal(fraction({ ...s, remaining: null }), null);
  assert.equal(fraction({ ...s, remaining: 1200 }), 1);
  assert.equal(fraction({ ...s, remaining: 0 }), 0);
});

test('tool labels follow the whole printer even if only one row is shown', () => {
  const t = (key, { n } = {}) => n == null ? key : key + ' ' + n;
  assert.equal(label(t, '0', [{tool:'0'}]), 'extruder');
  assert.equal(label(t, '0', [{tool:'0'},{tool:'2'}]), 'tool 1');
  const slots = [{tool:'0.0', feeder:'MMU3', nozzle:0.4},{tool:'0.2'}];
  assert.equal(label(t,'0.0',slots.slice(0,1)), 'slot 1');
  assert.equal(label(t,'0.2',slots), 'slot 3');
  const mixed = [...slots, {tool:'2.0'}, {tool:'3'}];
  assert.equal(label(t,'2.0',mixed), 'tool 3 · slot 1');
  assert.deepEqual(groups(mixed).map(g => g.head), ['0','2','']);
  assert.equal(feederName(t,groups(slots)[0],false), 'MMU3 · ' + new Intl.NumberFormat().format(.4) + ' mm');
});

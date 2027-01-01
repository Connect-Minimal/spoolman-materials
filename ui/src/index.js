import { defineModule } from '@prusa/connect-ui/slots';
import Positions from './positions.js';
import FilamentPicker from './filament-picker.js';
import Job from './job.js';
import Print from './print.js';
import { setup } from './session.js';

export default defineModule((host) => {
  setup(host);
  host.describeSetting?.('spoolman_url', {
    title: host.t('settings.url'),
    placeholder: async () => 'http://spoolman:7912',
  });
  host.describeSetting?.('update_inventory', { title: host.t('settings.update') });
  host.describeSetting?.('use_millimeters', { title: host.t('settings.millimeters') });
  const compact = (anchor, props) => Positions(anchor, {
    get deviceId() { return props.deviceId; }, compact: true,
  });
  host.register.deviceHeader('spools', compact);
  host.register.deviceCard('spools', compact);
  host.register.deviceTab('tools', Positions);
  host.register.jobColumn('consumption', (anchor, props) => Job(anchor, {
    get jobId() { return props.jobId; }, compact: true,
  }));
  host.register.jobSection('consumption', Job);
  host.register.printSection('spools', Print);
  host.register.component('printer-positions', Positions);
  host.register.component('filament-picker', FilamentPicker);
});

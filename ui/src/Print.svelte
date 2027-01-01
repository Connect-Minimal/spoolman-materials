<script>
  import { printDialogContext } from '@prusa/connect-ui/slots';
  import Positions from './positions.js';
  const dialog = printDialogContext();
</script>
{#each dialog.selected as deviceId (deviceId)}
  <Positions {deviceId} compact showName />
{/each}

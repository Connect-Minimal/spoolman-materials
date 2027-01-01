<img src="docs/brand/connect-minimal.svg" alt="Connect Minimal" width="212">

# <img src="docs/brand/icon.png" alt="" width="32" align="absmiddle"> Minimal Spoolman Materials

Track how much filament each print uses in **Prusa Connect Local**. Choose a spool for each tool or MMU slot and the extension deducts usage from [Spoolman](https://github.com/Donkie/Spoolman) as you print.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/header-dark.png">
  <img src="docs/screenshots/header-light.png" alt="CORE One printer page with a square swatch beside Extruder, PLA and 513 g remaining">
</picture>

Select the **square swatch** on the printer page or card to choose a spool. Open **Spools** to see what’s loaded or follow a spool’s name to its record in Spoolman.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/idle-dark.png">
  <img src="docs/screenshots/idle-light.png" alt="Spools tab showing Galaxy Black loaded and two entries between prints, one awaiting assignment">
</picture>

Loading and purging appear under **Filament use between prints**. Select an entry to assign it or correct it without changing the loaded spool. Unassigned lengths appear in millimeters.

Open a print in **Jobs** to see usage by tool and section. Select a section to correct the spool, even during a print. The extension credits the original spool and deducts the same length from the replacement.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/jobs-5-dark.png">
  <img src="docs/screenshots/jobs-5-light.png" alt="Five tools and three print sections with totals for each tool and the whole print">
</picture>

When the printer asks you to **Replace filament**, a new section starts. If the printer still reports the old tag, confirm the replacement in **Spools**. **Change** corrects the entire current section for that tool. If the printer missed the swap, open the picker on the printer page or card and select **Start a new section**.

## Connect Spoolman

1. Open **Settings → Extensions → Minimal Spoolman Materials**. Enter a **Spoolman URL** the server and your browser can reach, such as `http://spoolman.local:7912`.
2. **Update Spoolman inventory** is on by default. Disable other trackers that deduct filament for this printer, or turn this setting off for a preview. Save and reload.
3. Open **Spools** and select **Assign** beside a loaded tool. Search by name, material, location or spool number, such as `#2`.

Preview usage stays separate and never changes Spoolman balances. **Unload** still operates the printer.

## Register a tagged spool

In Spoolman, open the physical spool and select **Tags → Add tag**. Enter the chip’s serial number, including leading zeroes. On iPhone, scan it with **NFC Tools → Read** and copy **Serial number**.

Load the spool on a printer with an OpenPrintTag reader. The contactless icon beside the tool means **Detected via NFC**. If there’s no unique match, choose the spool manually.

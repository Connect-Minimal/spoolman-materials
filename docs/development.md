# Developing Minimal Spoolman Materials

The [Go service](../internal/materials) and [Svelte components](../ui/src) share one [manifest](../module.yaml). The identifier is `com.nebhale.connect-minimal.spoolman-materials`, the module path is `spoolman-materials.connect-minimal.nebhale.com` and the executable prefix is `minimal-spoolman-materials`.

## Build and install locally

Use Go 1.27.5, Node.js 22.12 or later, npm, Make and shasum. Build on the same platform as your [PCL demo](https://github.com/prusa3d/prusa-connect/blob/v0.1.0-beta.4/docs/src/content/docs/writing-your-first-module.md).

```sh
npm --prefix ui ci --ignore-scripts
go vet ./...
make test
make build
(cd dist && shasum -a 256 -c checksums.txt)
```

Use a separate demo configuration with simulated printers and a disposable Spoolman server. Review the permissions in [module.yaml](../module.yaml) and substitute your demo configuration path.

```sh
prusa-connect module add spoolman-materials.connect-minimal.nebhale.com@0.1.3 \
  -config /path/to/demo.yaml -from "$PWD/dist" -approve -database sqlite
```

Follow the [Spoolman setup instructions](../README.md#connect-spoolman). PCL beta.4 may briefly report the extension as stopped while applying settings. Reload the page once it restarts.

## Configuration

PCL applies the manifest default of `update_inventory: true` when the setting is omitted. For preview, explicitly set `update_inventory: false` before saving the server URL. Recheck the assignments when switching modes. Each mode keeps its own manual selections. Both use the same tag registrations. Switching modes establishes a fresh odometer baseline and never submits preview measurements to Spoolman.

The global **Show filament in millimeters** setting (`use_millimeters`) changes the display unit for loaded balances, the picker, printer cards, jobs and activity. It defaults to grams. When diameter or density is missing, the UI shows measured usage in millimeters, including any total containing that entry. The spool link uses Spoolman’s `/spool/show/{id}` route under the configured web root.

## Measurement

[Telemetry](../internal/materials/telemetry.go) subscribes to the device event bus, coalesces wakeups and samples again every ten seconds. A notification prompts a fresh read. Disconnected printers retain their last baseline. The SDK tool tree excludes disabled tools and feeder heads. A slot with no independent odometer cannot be measured.

The [ledger](../internal/materials/ledger.go) stores the last odometer and epoch for each position. The first valid reading and each changed epoch establish a baseline. Duplicates and regressions in the same epoch add nothing. Cumulative millimetres are rounded to integer micrometres before subtraction. This is the sole usage signal. NFC weight and slicer estimates never add a second deduction. A printer without tool odometers can still report a tag and accept a manual assignment.

A Connect job UUID identifies the print. While PCL is still recording the job, the extension keeps the run under a local ID. If the UUID arrives after the printer returns to idle, the extension checks the printer, machine job number and time window before linking the finished print. The SDK provides only the current and last jobs. The extension cannot recover a print that started and finished entirely between observations.

A Buddy `xx829` prompt or a loaded tool becoming explicitly empty closes the old print section at the current sample. The same reading starts the next one. The CORE One can change the dialog ID repeatedly during a single `31829` exchange. The ledger remembers the first prompt until the printer returns to `PRINTING` with no replacement prompt. A new tag during the exchange resolves that section. A tag change outside the exchange can start another section.

During a pending swap, the first explicit empty reading moves that tool’s unassigned usage through the unload back into the outgoing section. The measurement and the odometer update share a transaction. Missing material telemetry, a missing tag and repeated empty readings do not move usage. If no empty reading arrives, confirmation assigns the entire held amount to the replacement. A manual choice made before the unload stays staged while the tool reports empty.

Measurements across a print start go to the new print, and the final measurement at settlement goes to the finishing print. Exact timing inside a sample interval and unobserved use before a reset cannot be reconstructed.

[Between-print tracking](../internal/materials/idle.go) persists a batch per tool or slot. A positive delta on the first explicit empty reading belongs to the outgoing spool. The assignment clears even if it was manual. Subsequent movement while empty accumulates without a debit. A matching tag, a confirmed pending load or an explicit assignment for the incoming load fills the same cell. An omitted material reading cannot confirm an unload. The UI only enables selection again once the tool reports filament.

A return from BUSY to IDLE after movement closes the batch to new extrusion. Identification can still arrive for that batch until the next movement or five minutes of inactivity. A print, a counter reset, an unrelated spool change or a correction to that entry also separates batches. Idle entries use the same incremental reconciliation as print cells. The database upgrade preserves existing totals without inferring historical unloads.

## Automatic selection

For the [registration test](../README.md#register-a-tagged-spool), use Spoolman 0.27.1 and a CORE One with the [OpenPrintTag reader](https://help.prusa3d.com/article/prusa-openprinttag-upgrade-for-core-one-l_1246289). Spoolman accepts separators in the eight-byte hardware UID. Allow one inventory refresh for a new registration, then check the spool number and NFC indicator in [light mode](screenshots/tag-light.png) and [dark mode](screenshots/tag-dark.png).

PCL beta.4 reports an OpenPrintTag instance UUID. An explicitly encoded UUID can differ from the value derived from the chip serial number. In that case, choose the spool manually. The extension never writes to the tag or changes Spoolman’s registrations.

[Tag matching](../internal/materials/spoolman.go) indexes the hardware UIDs on active Spoolman spools. It normalizes NFC-V byte order, derives the standard OpenPrintTag instance UUID and requires one matching spool. Repeated tags on one spool count once. Unknown or ambiguous tags leave the tool unassigned. A manual override survives inventory refreshes until the printer reports a different tag or clears the current one.

[Replacement handling](../internal/materials/replacement.go) uses the active tool or slot, falling back to the only advancing odometer. If neither identifies the position, all candidates wait for confirmation. The pending run, section, previous tag and spool survive a restart. An unchanged or missing tag keeps the position unassigned. A different, uniquely matched tag or explicit choice fills its unassigned cells back to that section. A late reading for the same swap preserves manual choices.

After an unresolved swap, open **Spools** and select **Keep current spool** or **Choose replacement spool**. Once another print starts, correct any outstanding usage from the previous print in **Jobs**. If the printer misses a swap entirely, use **Start a new section** in the printer header or card. History retains its original assignments when the tag registry changes. The extension ignores the obsolete links table and any custom fields.

## Spoolman and recovery

The SDK opens and migrates a private SQLite or PostgreSQL database. The schema holds typed rows for runs, current positions and usage cells. Each cell is unique by run, tool and section. A transaction persists the baselines and upserts the corresponding totals. Preview and live usage have separate scopes. A different base URL has its own assignments. Changing the inventory behind the same URL can reuse spool IDs.

Every five seconds, or after a correction, [reconciliation](../internal/materials/changes.go) compares the measured and applied lengths. It records the exact spool, signed length and attempt ID before calling `PUT /api/v1/spool/{id}/use`. A correction credits the original first and then charges the desired spool. A later change during either request is reconciled against the confirmed result. A failed request or crash with an outstanding attempt leaves it for review. A failed inventory read pauses new writes. The worker refreshes inventory every 30 seconds.

The usage spinner appears only when an individual Spoolman write has been in flight for two seconds. Time spent waiting for the next reconciliation cycle is excluded. The worker signals the UI at that threshold so a slow write is visible even without new printer readings.

The extension recommends a 64 MiB memory budget. It reads the Spoolman array one record at a time and builds a new inventory alongside the current one. An incomplete array, including one cut off by the 32 MiB input limit, leaves the current inventory in place.

[Spoolman](../internal/materials/spoolman.go) converts signed lengths using that spool’s filament properties. Editing those properties later can affect gram conversions. A correction is two independent writes, so balances can temporarily disagree. Spoolman clamps used weight at zero. Use one inventory writer per printer. The extension sends only inventory reads and signed lengths addressed by spool ID. It refuses redirects, credentials embedded in URLs, query strings, fragments and ports outside 80, 443, 7912 and 8000.

For an uncertain write, open the affected entry in **Jobs** or **Filament Use Between Prints**. Check the indicated spool, direction and length in Spoolman before acting. An administrator can select **Already applied** to record the transfer locally or **Not applied** to let the worker reconcile the outstanding amount. Measurements continue while the entry awaits review.

## Access and placement

The background observer uses the module’s observe grant. The [HTTP routes](../internal/materials/openapi.json) use the host principal for printer visibility. People who can see a printer can see spool choices. Changing an assignment or correcting a cell requires operate on the printer. Reviewing an uncertain write also requires configure_resource on the sink resource kind. A stale selection revision cannot redirect a correction. PCL events announce changes without printer or inventory data. The client then requests an authorized snapshot.

The printer card, header, Spools tab, Jobs column, job detail and print confirmation use published slots. The bundle exports `printer-positions` and `filament-picker` for [CL-1004](https://beta.prusa3d.com/connect-local/ideas/7afd51e7-fa6e-4713-8496-fbc71ec22483). PCL beta.4 cannot select a third-party provider for the native controls. The [filament picker](../ui/src/FilamentPicker.svelte) targets the [development callback contract](https://github.com/prusa3d/prusa-connect/blob/34c5a2f4e18190470ebcb434b6a689e392c9c2a1/extensions/materials/ui/src/printer-material/load-picker.svelte). It hands PCL a type and optional colour. Only acceptance stages a choice. The observer waits up to ten minutes for matching material after an empty reading or a material change. New NFC evidence takes priority. Use manual selection if the printer never reports the transition. The Spools tab uses PCL’s command client for an explicit **Unload** on a connected, idle printer. It checks permissions and the active head. It never addresses a virtual slot or clears an assignment based on command acceptance. Preview disables inventory writes and still permits an operator to unload filament.

## Verification

Run the Go tests against SQLite by default. For PostgreSQL set `MATERIALS_TEST_POSTGRES` to a **disposable test database**. Tests migrate the schema and write isolated records. Never point them at a working inventory. Check repeated odometer readings, resets, delayed job identity, repeated sections, review after an ambiguous write, permissions and transfers during a correction.

Render single-, five- and eight-tool fixtures and a five-slot MMU in both themes. Check **Extruder**, numbered tools and the active slot. Exercise keyboard search and a narrow layout. Verify that **Spools** lists only between-print use even when recent prints fill the first page. Make a mid-print change and check that **Jobs** reflects it for the entire current section of just that tool. Check both replacement choices and refused and accepted callbacks for the exported picker. In preview, verify a physical tag on the CORE One and observe the dialog ID and tag through an in-print replacement before enabling live deductions.

The [README screenshots](../README.md) use simulated printer and inventory data. PCL beta.4 still draws its own material controls when the bundled Materials extension is disabled. Look for the separate square swatch. Check that an explicit empty reading clears even a manual assignment and hides the assignment and unload buttons. A feeder shares one unload button across its slots.

## Dependency updates

[Dependabot](../.github/dependabot.yml) checks Go modules, npm packages in `ui/` and GitHub Actions daily. It groups minor and patch updates by ecosystem. [CI](../.github/workflows/ci.yml) checks formatting, dependencies and versions, runs the Go race detector and UI tests, then builds the local package and verifies its checksums.

For Svelte updates, open the printer card, header, **Spools** and a job in the target PCL version. The browser loads Svelte from PCL’s import map. The [bundle build](../ui/build.mjs) rejects unsupported runtime imports.

## Release

Keep the version unchanged between releases. PCL’s installer restarts the extension when reinstalling the same version. Verify the deployed files against the build checksums and reload the printer page to pick up new JavaScript. PCL keys its entry import by module version, so an already open page can keep running the previous code.

**Known checkout issue.** Prusa’s verified builder at `v1.0.2` uses checkout v5, which fails on this SHA-256 repository. Until the builder includes [SHA-256 support](https://github.com/prusa3d/prusa-connect-marketplace-publish/pull/1) and the workflow pins that revision, expect the GitHub release to have no attached package and no marketplace submission. Use the [local build](#build-and-install-locally) for testing.

### One-time setup

1. Follow [Prusa’s trusted publishing guide](https://plugin-marketplace.prusa3d.com/docs/connect/github-actions) to register the public signing key. Keep the private key outside the repository.
2. Create a GitHub environment named `release`. Allow only tags matching `v*` and store the private key as the environment secret `PRUSA_CONNECT_EXTENSION_SIGNING_KEY`.
3. Register `com.nebhale.connect-minimal.spoolman-materials` with repository `Connect-Minimal/spoolman-materials`, workflow `release.yml` and environment `release` in the marketplace.

### Publish a version

Set the same version in [module.yaml](../module.yaml), [module.go](../internal/materials/module.go) and [openapi.json](../internal/materials/openapi.json). After merging, publish a GitHub release tagged `v<version>` at the reviewed commit.

The [release workflow](../.github/workflows/release.yml) checks that the tag matches the version and the commit belongs to the default branch. It reruns CI and calls Prusa’s verified builder to build the declared platforms and UI, sign the package and submit it with the source. The final job attaches `minimal-spoolman-materials-<version>.tar.gz` to GitHub only if its SHA-256 matches the submitted archive.

## Artwork

The extension README and organization profile share the [square icon](brand/icon.png). Use the [wide image](brand/social-preview.png) for the repository’s social preview.

Regenerate the artwork with librsvg and Helvetica Neue installed.

```sh
cd docs/brand
rsvg-convert icon.svg -o icon.png
rsvg-convert social-preview.svg -o social-preview.png
```

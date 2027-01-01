-- Keep the last explicit empty reading distinct from missing telemetry.
-- An open batch belongs to a single tool, even on a multi-tool printer.
ALTER TABLE positions ADD COLUMN reported_empty BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE positions ADD COLUMN idle_run TEXT NOT NULL DEFAULT '';
ALTER TABLE positions ADD COLUMN idle_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE positions ADD COLUMN idle_phase TEXT NOT NULL DEFAULT '';
ALTER TABLE positions ADD COLUMN incoming BOOLEAN NOT NULL DEFAULT FALSE;

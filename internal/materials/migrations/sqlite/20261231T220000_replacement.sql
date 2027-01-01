-- A replacement can outlast the printer dialog and an extension restart.
ALTER TABLE positions ADD COLUMN swap_run TEXT NOT NULL DEFAULT '';
ALTER TABLE positions ADD COLUMN swap_section INTEGER NOT NULL DEFAULT 0;
ALTER TABLE positions ADD COLUMN swap_tag TEXT NOT NULL DEFAULT '';
ALTER TABLE positions ADD COLUMN previous_spool BIGINT NOT NULL DEFAULT 0;

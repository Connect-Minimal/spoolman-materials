-- Lengths are integer micrometres. Only the latest counter and one running
-- total per tool and section are needed, regardless of the sampling rate.
CREATE TABLE runs (
  id TEXT PRIMARY KEY, scope TEXT NOT NULL, device TEXT NOT NULL,
  job TEXT NOT NULL, machine TEXT NOT NULL, name TEXT NOT NULL,
  started BIGINT NOT NULL, observed BIGINT NOT NULL,
  section INTEGER NOT NULL, prompt TEXT NOT NULL, printing BOOLEAN NOT NULL
);
CREATE INDEX runs_history ON runs (scope, device, started DESC, id DESC);
CREATE INDEX runs_job ON runs (scope, job);
CREATE TABLE printers (
  scope TEXT NOT NULL, device TEXT NOT NULL, run TEXT NOT NULL REFERENCES runs(id),
  PRIMARY KEY (scope, device)
);
CREATE TABLE positions (
  scope TEXT NOT NULL, device TEXT NOT NULL, tool TEXT NOT NULL,
  spool BIGINT NOT NULL, epoch BIGINT NOT NULL, baseline BIGINT NOT NULL,
  tag TEXT NOT NULL, source TEXT NOT NULL, revision TEXT NOT NULL,
  material TEXT NOT NULL, loading BIGINT NOT NULL, deadline BIGINT NOT NULL,
  saw_empty BOOLEAN NOT NULL,
  PRIMARY KEY (scope, device, tool)
);
CREATE TABLE links (
  account TEXT NOT NULL, tag TEXT NOT NULL, spool BIGINT NOT NULL,
  PRIMARY KEY (account, tag)
);
CREATE TABLE usage_cells (
  id TEXT PRIMARY KEY, run TEXT NOT NULL REFERENCES runs(id),
  tool TEXT NOT NULL, section INTEGER NOT NULL, measured BIGINT NOT NULL,
  spool BIGINT NOT NULL, revision TEXT NOT NULL,
  applied BIGINT NOT NULL DEFAULT 0, charged BIGINT NOT NULL DEFAULT 0,
  pending_spool BIGINT NOT NULL DEFAULT 0, pending BIGINT NOT NULL DEFAULT 0, attempt TEXT NOT NULL DEFAULT '',
  UNIQUE(run, tool, section)
);
CREATE INDEX usage_unsettled ON usage_cells(run) WHERE
  charged <> spool OR (spool <> 0 AND measured <> applied);
CREATE INDEX usage_review ON usage_cells(run) WHERE pending <> 0;

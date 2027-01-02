-- 0003_silver.sql: labels from the judge model (silver), compared with batch labels and gold.
CREATE TABLE silver (
  kind TEXT NOT NULL, item TEXT NOT NULL, label TEXT NOT NULL, note TEXT, run_id INTEGER NOT NULL,
  PRIMARY KEY (kind, item)
);

-- 0001_init.sql: schema of app.sqlite (plan 1, section 6). Never edit after deployment; add a new migration.
CREATE TABLE part (                 -- one stenographic part (turn)
  id_steno    INTEGER PRIMARY KEY,  -- psp.steno.id_steno
  obdobi      TEXT    NOT NULL,     -- '2021ps'
  id_org      INTEGER NOT NULL,     -- 173, 174
  schuze      INTEGER NOT NULL,
  turn        INTEGER NOT NULL,
  date        TEXT    NOT NULL,     -- YYYY-MM-DD, psp.steno.od_steno
  from_min    INTEGER, to_min INTEGER,  -- psp.steno.od_t / do_t
  file        TEXT    NOT NULL,     -- 's065170.htm'
  url         TEXT    NOT NULL,
  audio_window TEXT,                -- 'RRRRMMDDhhmmHHMM' or NULL
  html_sha256 TEXT    NOT NULL,
  chars       INTEGER NOT NULL,
  fetched_at  TEXT    NOT NULL, parsed_at TEXT NOT NULL,
  UNIQUE (obdobi, schuze, turn)
);
CREATE TABLE speech (               -- one speaker's text inside one part
  id          INTEGER PRIMARY KEY,  -- id_steno * 1000 + seq
  id_steno    INTEGER NOT NULL REFERENCES part(id_steno),
  seq         INTEGER NOT NULL,     -- order in the part, from 1
  aname       INTEGER,              -- psp.rec.aname when known
  id_osoba    INTEGER,              -- NULL when unresolved
  id_source   TEXT    NOT NULL,     -- href | aname | order | continuation | none
  label       TEXT    NOT NULL,     -- anchor text as published
  role        TEXT    NOT NULL,     -- mp | government | chair | other
  id_klub     INTEGER,              -- club valid on part.date, NULL for non-MPs
  id_bod      INTEGER, id_tisk INTEGER, reading INTEGER,  -- via psp.rec / bod_schuze; reading = bod_schuze.id_typ
  continues   INTEGER,              -- speech.id this one continues from the previous part
  utterance   INTEGER NOT NULL,     -- id of the first speech in the chain (= id when not a continuation)
  text        TEXT    NOT NULL,     -- display text, normalised by rules N1–N4
  chars       INTEGER NOT NULL,
  UNIQUE (id_steno, seq)
);
CREATE INDEX speech_osoba ON speech(id_osoba);
CREATE INDEX speech_tisk  ON speech(id_tisk);
CREATE INDEX speech_utt   ON speech(utterance);

CREATE TABLE passage (              -- retrieval unit, ~700 characters
  id INTEGER PRIMARY KEY, speech_id INTEGER NOT NULL, seq INTEGER NOT NULL,
  start INTEGER NOT NULL, "end" INTEGER NOT NULL      -- rune offsets into speech.text
);
CREATE VIRTUAL TABLE passage_fts USING fts5(stems, content='', contentless_delete=1, tokenize="unicode61 remove_diacritics 2");  -- rowid = passage.id

CREATE TABLE run (
  id INTEGER PRIMARY KEY, kind TEXT NOT NULL, started_at TEXT NOT NULL, finished_at TEXT,
  model TEXT, prompt TEXT, git_commit TEXT, host TEXT, stats TEXT   -- stats = JSON
);
CREATE TABLE stance (               -- speaker's stance towards a print in one utterance
  utterance INTEGER NOT NULL, id_tisk INTEGER NOT NULL,
  label TEXT NOT NULL,              -- for | against | conditional | neutral | unclear | none
  quote TEXT NOT NULL, speech_id INTEGER, start INTEGER, "end" INTEGER,
  confidence REAL NOT NULL, run_id INTEGER NOT NULL, superseded_by INTEGER,
  PRIMARY KEY (utterance, id_tisk, run_id)
);
CREATE TABLE statement (
  id TEXT PRIMARY KEY,              -- 'v' + first 12 hex of sha256(utterance || 0x00 || norm(quote))
  speech_id INTEGER NOT NULL, start INTEGER NOT NULL, "end" INTEGER NOT NULL,
  quote TEXT NOT NULL,              -- exact substring of speech.text
  claim TEXT NOT NULL,              -- self-contained wording
  kind TEXT NOT NULL,               -- fact | opinion | prediction | procedural
  class TEXT,                       -- A | B | NULL
  checkworthy REAL NOT NULL,
  structure TEXT,                   -- JSON from struct-v1 (class A only)
  run_id INTEGER NOT NULL
);
CREATE TABLE verdict (              -- class A result, Pravdoměr vocabulary
  statement_id TEXT NOT NULL, method TEXT NOT NULL,    -- 'tab-v1'
  label TEXT NOT NULL,              -- supported | refuted | unverifiable | not_checked
  reason TEXT,                      -- see §9.4
  evidence TEXT NOT NULL,           -- JSON array, Pravdoměr Evidence shape + "psp" object
  run_id INTEGER NOT NULL, superseded_by INTEGER,
  PRIMARY KEY (statement_id, method, run_id)
);
CREATE TABLE alignment (            -- class V result per person and print
  id_osoba INTEGER NOT NULL, id_tisk INTEGER NOT NULL,
  id_hlasovani INTEGER, vote TEXT,  -- PSP letter: A B N C F @ M W K
  utterance INTEGER, stance TEXT, stance_date TEXT, stance_reading INTEGER, vote_date TEXT,
  label TEXT NOT NULL,              -- match | differ | abstained | not_voted | no_final_vote | unclear
  id_klub INTEGER, run_id INTEGER NOT NULL, superseded_by INTEGER,
  PRIMARY KEY (id_osoba, id_tisk, run_id)
);
CREATE TABLE agg_week (             -- §11.7
  week TEXT NOT NULL, id_klub INTEGER NOT NULL,       -- ISO week 'RRRR-Www'; id_klub 0 = whole chamber
  metric TEXT NOT NULL, value REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (week, id_klub, metric)
);
CREATE TABLE gold (                 -- hand-checked labels, §11.6
  kind TEXT NOT NULL, item TEXT NOT NULL, label TEXT NOT NULL, note TEXT, annotated_at TEXT NOT NULL,
  PRIMARY KEY (kind, item)
);

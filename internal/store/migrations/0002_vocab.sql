-- 0002_vocab.sql: document frequency of index terms (for rare-term candidates and IDF weights).
CREATE VIRTUAL TABLE passage_vocab USING fts5vocab(passage_fts, 'row');

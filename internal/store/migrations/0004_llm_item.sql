-- 0004_llm_item.sql: LLM work items already answered (the daily queue is what is missing here).
CREATE TABLE llm_item (key TEXT PRIMARY KEY, run_id INTEGER NOT NULL);

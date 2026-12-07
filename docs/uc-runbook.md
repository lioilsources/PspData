# Plán 2 — jak spustit jednotlivé UC

Postup pro `Prompts/02-PSP_UC_PLAN.md`. Data jsou mimo repo v `$PSP_DATA` (na VM `/cold/datasets/psp`). GPU se používá jen přes `qctl`
(profil `off` pro vlastní procesy, `L` a `A` pro vLLM). Dlouhé úlohy bez GPU běží přes `nohup` s logem v `run/`.

## A0 — jeden průchod AudioPSP (§5.2)

1. `psp audio plan`: soupis 27 608 souborů z `audioPSP-meta.audioFile.tsv` a vzorky se seedem (bona 39, longform 33, clipsrc 35) → `audio/plan.json`.
2. Na VM přes nohup: `python -I ml/audio_pass/run.py`. Pro každý kvartál stáhne tar (`psp audio tar`: jedno spojení, Range, pokračování po přerušení), spočítá obálky, uloží vzorky a tar smaže. Hotový kvartál má značku `audio/done/<tar>.json`; nový start hotové kvartály přeskočí.

## UC33 — ASR (§6)

- Data: `hf download ufal/parczech4speech-segmented` (dev, test a dva ze tří train shardů), `google/fleurs` `cs_cz`.
- `psp asr longform`: reference sady L ze stenozáznamu.
- Srovnání: `python -I ml/asr_bench/bench.py --model fw-turbo|hf-turbo|hf-v3|nemo-canary|nemo-parakeet --sets P,F,L` → `recon/uc33_bench.json`. NeMo běží ve vlastním venv `/cold/venvs/nemo`.
- Data pro T1: `python -I ml/asr_ft/prep.py` → `asr/train.jsonl`, `asr/dev.jsonl`, `recon/pc4s_inspect.json` (U1, U3), `recon/uc33_data.json` (U4).
- Pilot: `train.py --config ml/asr_ft/config_pilot.json --pilot --max-steps 300 --sigterm-at 100`, potom totéž s `--resume`. Výsledek jde do `recon/uc33_pilot.json`.
- Trénink: `train.py --config ml/asr_ft/config.json --resume`. Běží jako výplň (`"filler": true`), na SIGTERM uloží checkpoint a skončí.

## UC39 — detektory (§11)

- `python -I ml/detector_cal/score.py --only check`: kontrola proti R7c. Potom bez `--only`: pravá řeč z A0 a sady ASVspoof 2019 LA a In-the-Wild, vše ve čtyřech podobách.
- `python -I ml/detector_cal/calibrate.py` → `recon/detector_calibration.json`.

## H0 — starší období (§5.3)

`psp steno fetch --obdobi 2006ps,2010ps,2013ps,2017ps`, `psp parse --obdobi …`, `psp quality --obdobi …` → `recon/base_quality_<obd>.json`.
U 2017ps (anonymní kotvy) se řečník určuje podle příjmení v hlavičce. Když číslování kotev nesedí s `rec`, opraví se taky podle příjmení. Bez shody zůstane `id_osoba` prázdné.

## UC35 — klip → archiv (§10)

`psp clip meta` → `ml/clipmatch/archive.py build` → `archive.py asr` (GPU) → `psp clip text` → `archive.py audio [--blind]` (GPU) → `archive.py score` → `recon/uc35_clip.json`.

## UC34 — hledání (§7)

`psp index passages`, `psp index fts`, `psp emb corpus`, `psp emb queries export` → `psp llm run` (profil L) → `psp emb queries import`, `psp emb prints`, `psp emb bm25`.
Potom `ml/emb_ft/emb.py encode`, `eval`, `negatives`, `train`, `export` → `recon/uc34_emb.json`, `index/passage.f16`.

## UC36 — celý archiv a destilace (§8)

`psp llm export --kind extract --obdobi <obd>` → `psp llm run` (profil L, výplň) → `psp llm import`, `psp align --obdobi <obd>`, `psp agg`.
Destilace: `psp stance export` → `ml/stance_distill/train.py --student mmbert|xlmr` → `export.py` (ONNX int8, U12).

## UC38 — srovnání modelů (§9)

`psp qa bench export` (na Macu, kde jsou stránky důkazů) → `psp qa bench run --mode none|evidence|sql --tag <model>` (na VM, s běžícím profilem) → `psp qa bench score` → `recon/uc38_bench.json`.
Na VM mají profil jen Qwen3-32B (A), Qwen3-30B-A3B (L, K) a Qwen3-8B (S). Ostatní modely z plánu se nespouštějí (U10).

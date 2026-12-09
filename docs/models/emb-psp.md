# emb-psp — MODEL_CARD (návrh)

Model se nezveřejňuje bez pokynu Olina (E6). Do `index/` jde jen tehdy, když splní brány z plánu 2 §7.2. Jinak tam jdou vektory základního modelu.

## Základ

- `Qwen/Qwen3-Embedding-0.6B` (Apache-2.0). Dotazy mají instrukci, dokumenty ne.

## Data

- Pasáže stenozáznamů Poslanecké sněmovny PČR 2006ps–2025ps (psp.cz), ~700 znaků.
- Dotazy vygenerované lokálním LLM (Qwen3-30B-A3B-Instruct-2507, prompt `llm_prompts/query-v1.md`). Dotaz smí z pasáže převzít nejvýš tři po sobě jdoucí slova a nesmí uvádět řečníka.
- Dělení po schůzích: train, dev a test jsou z různých schůzí. Test v čase je jen z 2025ps.
- Těžké negativy pocházejí z BM25 a ze základního modelu (pozice 5–30, mimo projev se správnou pasáží).

## Trénink

MultipleNegativesRankingLoss uvnitř Matryoshky (1024 / 512 / 256), lr 1e-5, dávka 32 (64 se do 44 GB nevešla), 1 průchod (1 334 kroků, 2,9 h na L40S), vstup 512 tokenů.

## Licence výsledku

Apache-2.0. Zdroj textu: „Poslanecká sněmovna PČR, psp.cz“.

## Měření a omezení

Viz `recon/uc34_emb.json`. Recall@10 na testu je 81,7 % proti 54,1 % u výchozího modelu (1024 dimenzí).
Brána `print@10` neprošla (55,0 proti 56,9), takže `index/` zatím obsahuje vektory výchozího modelu (report/UC34.md).

Dotazy jsou syntetické a model se přizpůsobil jejich stylu: na dotazech podle názvu tisku je mírně horší než výchozí.
Test podle názvů tisků je na LLM nezávislý, ale měří jen jeden druh hledání.

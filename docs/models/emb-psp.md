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

MultipleNegativesRankingLoss uvnitř Matryoshky (1024 / 512 / 256), lr 1e-5, dávka 64, 1 průchod, vstup 512 tokenů.

## Licence výsledku

Apache-2.0. Zdroj textu: „Poslanecká sněmovna PČR, psp.cz“.

## Měření a omezení

Viz `recon/uc34_emb.json`. Dotazy jsou syntetické. Test podle názvů tisků je na LLM nezávislý, ale měří jen jeden druh hledání.

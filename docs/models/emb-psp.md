---
language: cs
license: apache-2.0
base_model: Qwen/Qwen3-Embedding-0.6B
library_name: sentence-transformers
pipeline_tag: sentence-similarity
tags: [sentence-transformers, feature-extraction, retrieval, matryoshka, czech, parliament]
---

# emb-psp

Vektory pro hledání v projevech Poslanecké sněmovny PČR. Doladěný `Qwen/Qwen3-Embedding-0.6B`, 1024 dimenzí, zkrátit jde na 512 nebo 256.

## Použití

```python
from sentence_transformers import SentenceTransformer
m = SentenceTransformer("Ol1n/emb-psp", truncate_dim=512)
q = m.encode(["proč se odkládá digitalizace stavebního řízení"], prompt_name="query")
d = m.encode(["text pasáže…"])
print(m.similarity(q, d))
```

Dotazy potřebují instrukci (`prompt_name="query"`), dokumenty ne. Instrukce je uložená v modelu: „Najdi pasáž z projevu v Poslanecké sněmovně, která odpovídá na dotaz“.

## Data

- Pasáže stenozáznamů 2006–2026 (psp.cz), ~700 znaků.
- Dotazy vygeneroval lokální LLM (Qwen3-30B-A3B-Instruct-2507). Dotaz smí z pasáže převzít nejvýš tři po sobě jdoucí slova a nesmí uvádět řečníka.
- Dělení po schůzích: train, dev a test jsou z různých schůzí. Test v čase je jen z období od roku 2025.
- Těžké negativy pocházejí z BM25 a ze základního modelu (pozice 5–30, mimo projev se správnou pasáží).

## Trénink

MultipleNegativesRankingLoss uvnitř Matryoshky (1024 / 512 / 256), lr 1e-5, dávka 32, 1 průchod (1 334 kroků, 2,9 h na L40S), vstup 512 tokenů.

## Měření

| Recall@10 | Základní model | emb-psp |
|---|---|---|
| Generované dotazy, test (n = 1 690), 1024 dimenzí | 54,1 % | **81,7 %** |
| Totéž, 512 dimenzí | 52,9 % | **79,4 %** |
| Dotazy podle názvu sněmovního tisku (n = 1 000), 1024 dimenzí | **56,9 %** | 55,0 % |
| Totéž, 512 dimenzí | **53,6 %** | 50,9 % |

## Omezení

- Dotazy v tréninku i v testu jsou syntetické a model se přizpůsobil jejich stylu. Podle názvu tisku hledá o něco hůř než základní model, proto ho kombinujte s BM25.
- Mimo sněmovní řeč měřený není.

## Licence a zdroje

Apache-2.0 jako základní model. Zdroj textu: Poslanecká sněmovna PČR, psp.cz. Kód a měření: https://github.com/lioilsources/PspData

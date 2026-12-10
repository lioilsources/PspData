# Kapitola pro T-MOBILE_L40S_REPORT: 20 let Poslanecké sněmovny na jedné L40S

Podklad pro `T-MOBILE_L40S_REPORT.md`; do repa TMobileSandbox ho přenese jeho session. Všechno běželo na jedné L40S (48 GB) ve frontě `qctl`, kterou s kartou sdílí další projekty. Dlouhé úlohy byly výplně: uhnou kratším úlohám a z checkpointu navážou. Cena je počítána při ~55 Kč za hodinu GPU.

## 1. Trénink na jedné kartě: Whisper na parlamentní češtině

Doladěný Whisper large-v3-turbo snížil WER na sněmovní řeči z 6,3 % na 2,1 % a na celých jednacích dnech proti stenozáznamu z 13,4 % na 8,7 %. Lépe než výchozí model je i na FLEURS (11,7 → 8,1 %). Trénink trval 21,3 h čistého GPU (23,4 h na kartě) a spotřeboval 7,7 kWh, tedy ~1 290 Kč.

- **Data:**
  - ParCzech4Speech po vyřazení testovacích řečníků a filtrech: 732,7 h (273 tis. položek po sloučení na ≤ 28 s).
  - FLEURS cs 3×.
  - Celkem 281 tis. položek a 758 h.
- **Výchozí stav** (WER na ParCzech4Speech test):

  | Model | WER |
  |---|---|
  | Whisper turbo | 6,3 % |
  | Whisper large-v3 | 6,0 % |
  | NVIDIA Canary-1b-v2 | 4,7 % |

- **Pilot:**
  - 607 kroků za hodinu (dávka 16 × 4), VRAM 19,5 GB.
  - Po 300 krocích WER 4,3 % na 200 dev segmentech.
  - Přerušení a navázání z checkpointu funguje.
- **Běh:**
  - 13 191 kroků, 3 průchody, 2 274 h zvuku, tedy ~107 h zvuku za hodinu GPU.
  - Vytížení 97 % při 329 W, špička VRAM 34,5 GB.
  - Dev WER klesal plynule: 5,6 → 3,7 → 2,9 → 2,35 %. Model ještě nebyl nasycený.
- **Po doladění** (WER, report/UC33.md):

  | Sada | Výchozí turbo | Doladěný | Canary-1b-v2 |
  |---|---|---|---|
  | Sněmovna, krátké úseky (P) | 6,3 % | **2,1 %** | 4,7 % |
  | FLEURS (F) | 11,7 % | **8,1 %** | 8,7 % |
  | Celé jednací dny (L) | 13,4 % | **8,7 %** | 14,7 % |

- **Past:**
  - Fronta posílá SIGTERM celé skupině procesů. Ten zabil workery DataLoaderu a trénink spadl dřív, než uložil checkpoint.
  - Oprava: workery SIGTERM ignorují a přerušený krok se vrátí.

## 2. Destilace: velký model označí 20 let projevů, malý se to naučí

- **Učitel Qwen3-30B-A3B:** z 224 tis. projevů (2006–2026) vytáhl výroky a postoj řečníka k tisku. Zvládl ~3 projevy/s.
- **Žák XLM-R large:** doučený za 1,3 h (0,34 kWh) na 78,5 tis. projevech.
  - Na GPU zvládne 202 projevů/s, 65× víc než učitel.
  - Na dvou jádrech CPU v int8 2,2 projevu/s v 1,9 GB RAM.
- **O kolik je horší:**
  - Se štítky učitele se shoduje v 69 % (macro-F1 63).
  - Učitel se s větším rozhodčím (Qwen3-32B) shodne jen ve 45–53 %. Žák tedy naráží na šum ve štítcích, ne na svou velikost.
  - int8 stojí další 2,3 bodu.

## 3. Dávková inference: 224 tisíc projevů

| | |
|---|---|
| Projevů | 224 093 (šest volebních období 2006–2026) |
| Tokenů | 364 mil. vstup, 130 mil. výstup |
| Propustnost | 11–14 tis. projevů/h; ~6 000 vstupních a ~2 150 výstupních tokenů/s |
| Vytížení | GPU 100 %, 320 W, VRAM 44 GB (vLLM, souběh 256) |
| Čas a energie | 16,8 h GPU, 5,4 kWh |
| Cena | ~920 Kč, tedy ~4 Kč a 24 Wh na 1 000 projevů |

Neplatný JSON se objevil u méně než 0,1 % projevů. Asi 10 % citací model nepřepsal doslova a zahazují se (report/UC36.md).

## 4. Hledání: recall před a po doladění embeddingů

Korpus má 798 751 pasáží. Recall@10 na 1 690 testovacích dotazech:

| Metoda | Recall@10 |
|---|---|
| BM25 | 70,8 % |
| Qwen3-Embedding-0.6B výchozí | 54,1 % |
| **doladěný (2,9 h, 0,88 kWh)** | **81,7 %** |
| hybrid + reranker, výchozí / doladěný | 80,5 % / **87,8 %** |

Zakódování korpusu trvá 61 min (211 pasáží/s). Doladěný model je ale mírně horší na hledání podle názvu tisku, takže do produkce zatím nejde (rozhodnutí vlastníka, report/UC34.md).

## 5. Zvuk: hledání klipu ve 4 590 hodinách a plané poplachy detektorů

- **Hledání klipu** v archivu pléna 2013–2023 (4 590 h, 27 608 oken):
  - Věrně překódovaný klip se najde v 95 % případů, sestřih ze dvou míst v 82 %, cizí nahrávka se odmítne vždy.
  - Medián hledání je 0,18 s přes přepis a 1,9 s, když se obálka porovná na GPU s celým archivem.
  - Celé měření 720 klipů zabralo 12 min GPU.
- **Detektory podvržené řeči na pravé češtině** (10 783 úseků):
  - Při výchozím prahu označí za podvrh 29 % (XLSR-SLS) a 61 % (W2V2-AASIST) pravých projevů.
  - S prahem nastaveným na 1 % planých poplachů chytí XLSR-SLS 92 % anglických podvrhů.
  - Skórování 167 tis. nahrávek ve čtyřech podobách trvalo 37 min.

## 6. Souhrn

| Úloha | Hodin GPU | kWh | Hlavní číslo |
|---|---|---|---|
| UC33 srovnání ASR (5 modelů, sady P, F, L) | 3,0 | 0,49 | Canary 4,7 % WER, Whisper turbo 6,3 % |
| UC33 doladění Whisperu (T1) + měření | 25,2 | 7,96 | WER 6,3 → 2,1 %, dlouhý záznam 13,4 → 8,7 % |
| UC34 embeddingy (dotazy, kódování, trénink, vyhodnocení) | 6,3 | 1,94 | recall@10 54 → 82 % |
| UC35 hledání klipů | 0,4 | 0,08 | 95 % věrných klipů nalezeno |
| UC36 dávka 224 tis. projevů + rozhodčí + destilace | 20,3 | 6,41 | žák 65× rychlejší, 69 % shoda s učitelem |
| UC38 srovnání modelů a strukturace výroků | 0,7 | 0,23 | 30B-A3B s důkazem 84,6 %; řetězec 97 % |
| UC39 detektory podvrhů | 1,0 | 0,15 | 1 % FPR → 92 % podvrhů chyceno |
| **Celkem** | **~57** | **~17** | ~3 100 Kč |

**Co pak běží doma na malém stroji:**
- výchozí model pro dotazy a předpočítané vektory (0,8 GB float16);
- klasifikátor postoje v ONNX int8 na dvou jádrech;
- kontrola výroků s SQLite;
- přepis doladěným Whisperem v CTranslate2 (faster-whisper v dávkách VAD).

L40S je potřeba jen na dávky a trénink, ne na provoz.

## Pro MODEL_NOTES.md

- **Qwen3-30B-A3B (profil L)** na dlouhých projevech s JSON výstupem: ~2 150 výstupních tokenů/s při souběhu 256, GPU 100 %, 320 W.
- **Whisper large-v3-turbo full fine-tune** v transformers 4.57: gradient checkpointing jen s `use_reentrant=False`, jinak chyba „backward through the graph a second time“. Dávka 16 × akumulace 4 se vejde do 19,5 GB.
- **NeMo (Canary, Parakeet)** ve vlastním venv s torch 2.9.1+cu128 napoprvé. Venv nemá torchaudio, převzorkování jde přes ffmpeg.
- **Qwen3-Embedding-0.6B** trénink s Matryoshkou (1024/512/256): dávka 64 se do 44 GB nevejde, 32 ano.
- **ONNX:**
  - torch 2.9 `torch.onnx.export` potřebuje `onnxscript`, jinak je nutné `dynamo=False`;
  - model nad 2 GB rozhází váhy do souborů po tenzorech, proto přeuložit s `all_tensors_to_one_file`;
  - mmBERT (ModernBERT) dynamickou kvantizaci int8 nesnese.
- **Detektory podvrhů:** AAC kódovat přes `.m4a`, ne surový ADTS, jinak posun okna o priming vzorky.
- **faster-whisper:** PyAV padá na některých MP3 (`metadata_errors`), dekódovat přes ffmpeg.

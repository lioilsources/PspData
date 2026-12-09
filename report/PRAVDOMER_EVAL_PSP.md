# PspData pro Pravdoměr: ASR, detektory podvrhů, hledání klipů a destilace postoje

Podklad pro repo Pravdoměru; do něj ho přenese jeho session. Čísla jsou z `recon/*.json` tohoto repa, měřeno na L40S (VM), prosinec 2026.

## S5 — Přepis řeči (ASR)

Česká parlamentní řeč, test P je ParCzech4Speech 1.0 (5 123 segmentů, 10,2 h). Test F je FLEURS cs (723 segmentů). WER je po normalizaci (malá písmena, bez interpunkce); RTF je čas přepisu na sekundu zvuku na jedné L40S.

| Model | WER P | WER F | WER P, výroky ≤ 3 s | RTF P | VRAM | Licence |
|---|---|---|---|---|---|---|
| NVIDIA Canary-1b-v2 (NeMo) | **4,67 %** | **8,71 %** | 6,1 % | 0,012 | 12,4 GB | CC BY 4.0 |
| Whisper large-v3 (transformers) | 5,97 % | 10,40 % | 7,3 % | 0,019 | 9,3 GB | MIT |
| faster-whisper large-v3-turbo (CTranslate2) | 6,25 % | 11,63 % | 8,5 % | 0,019 | — | MIT |
| Whisper large-v3-turbo (transformers) | 6,30 % | 11,71 % | 8,3 % | 0,008 | 2,6 GB | MIT |
| NVIDIA Parakeet-tdt-0.6b-v3 (NeMo) | 6,62 % | 12,30 % | 10,0 % | **0,003** | 8,9 GB | CC BY 4.0 |
| Whisper turbo doladěný na PSP (T1) | *běží* | *běží* | — | — | — | CC BY 4.0 (data) |

- **Doporučení dnes:**
  - Canary-1b-v2 je nejpřesnější. Potřebuje ale NeMo, které služba `asr` na SPARKu nemá (formát služby je otevřená otázka U7).
  - Pro faster-whisper je nejlepší volbou doladěný Whisper turbo, až doběhne T1. V pilotu měl po 300 krocích WER 4,3 % na 200 dev segmentech; výchozí model má na dev 5,6 %.
  - Výsledný model bude ve formátu CTranslate2 float16, který faster-whisper načte přímo.
- **Opakovaná slova u krátkých výroků** (známá vada Whisperu) jsou pod 0,5 % segmentů u všech modelů.
- **Licence dat:** ParCzech4Speech je podle LINDAT CC BY 4.0 (na HF chybně cc-by-2.0, U2). Doladěný model nese uvedení zdroje: ÚFAL MFF UK, LINDAT, FLEURS.

## S4 — Detektory podvržené řeči: prahy a falešné poplachy

Na 10 783 pravých sněmovních úsecích (2013–2023) a na podvrzích z ASVspoof 2019 LA a In-the-Wild (anglicky) vyšlo:

| Detektor | Falešné poplachy na pravé češtině při výchozím prahu 0,5 | Podvrhy chycené při 1 % falešných poplachů (ASVspoof / ITW) |
|---|---|---|
| XLSR-SLS | 29 % (Opus 24k 59 %) | 92 % / 92 % |
| W2V2-AASIST | 61 % | 90 % / 85 % |

- **Výchozí prah na sněmovní češtině nefunguje.** Prahy pro 1 % a 0,1 % falešných poplachů jsou podle podoby zvuku (původní, AAC, Opus, 8 kHz) v `recon/detector_calibration.json`. Je tam i logistická kalibrace, která sníží ECE z 0,32–0,40 na 0,02.
- **Opus 24k (WhatsApp, Telegram) detektory skoro vyřazuje:** při 1 % falešných poplachů chytí XLSR-SLS 56–68 % podvrhů.
- **Pro Pravdoměr:**
  - Vracet kalibrovanou pravděpodobnost s pásmem nejistoty podle podoby zvuku, nikdy štítek „podvrh“.
  - U Opusu výsledek označit jako málo spolehlivý.
- **Neměřeno:**
  - Česká syntetická řeč (MLAAD `fake/cs` má CC BY-NC, čeká na E4, vlastní syntéza na E5).
  - Rozdíly mezi řečníky.

## S3 — Hledání klipu v archivu

Archiv: plénum 2013-11-25 až 2023-07-26 (27 tisíc oken AudioPSP). Testovalo se na 720 klipech.

| Klip | Nalezeno |
|---|---|
| Věrně překódovaný (AAC, MP3, Opus, 8 kHz, −12 dB) | 95 % |
| Krátký 5 s / 10 s | 72 % / 94 % |
| Se šumem (babble 10 dB, růžový 15 dB) | 88 % |
| Zrychlený ±3 % | 78 % |
| Sestřih ze dvou míst | 82 % nalezeno, 76 % označeno jako sestřih |
| Cizí nahrávka | 100 % odmítnuto |

- **Rychlost:** medián hledání je 0,18 s po textové cestě (přepis → stenozáznam → obálka) a 1,9 s po slepé cestě (obálka proti celému archivu na GPU).
- **Formát odpovědi:**

  ```json
  {"found": true, "window": "<okno AudioPSP>", "part": "<část stenozáznamu>", "offset_s": 123.4,
   "audio_ncc": 0.93, "text_score": 0.81, "path": "text|blind", "tempo": 1.0,
   "consistent": false, "sub_matches": [{"from_s": 0.0, "window": "…", "offset_s": 120.1}, …],
   "reasons": ["úseky klipu odpovídají různým místům archivu (sestřih)"], "seconds": 0.18}
  ```

  Při nenalezení dává `found: false` a v `reasons` důvody: zvuk neodpovídá žádnému oknu nad prahem NCC 0,85, přepis nebyl ve stenozáznamech nalezen, a vždy „archiv pokrývá jen plénum 2013-11-25 až 2023-07-26“.
- **Vada:** jako sestřih se neprávem označí 28 % zrychlených a 18 % zašuměných klipů. Do opravy brát „sestřih“ jen jako podnět ke kontrole.

## S6 — Klasifikátor postoje jako vzor destilace

*Doplní se po destilaci (UC36, žáci mmBERT-base a XLM-R large, ONNX int8 na 2 jádrech).*

Postup se dá přenést na „teplotu“:
1. Velký model (Qwen3-30B-A3B) označí 20 let projevů. Extrakce výroků a postoje k bodu dává ~13 tis. projevů za hodinu.
2. Shoda s hlasováním slouží jako slabá kontrola: postoj v rozpravě odpovídá závěrečnému hlasování řečníka v 75–85 % (podle období).
3. Malý kodér se doučí na označených datech a běží na CPU.

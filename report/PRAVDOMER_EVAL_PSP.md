# PspData pro Pravdoměr: ASR, detektory podvrhů, hledání klipů a destilace postoje

Podklad pro repo Pravdoměru; do něj ho přenese jeho session. Čísla jsou z `recon/*.json` tohoto repa, měřeno na L40S (VM), prosinec 2026.

## S5 — Přepis řeči (ASR)

Česká parlamentní řeč, test P je ParCzech4Speech 1.0 (5 123 segmentů, 10,2 h). Test F je FLEURS cs (723 segmentů). WER je po normalizaci (malá písmena, bez interpunkce); RTF je čas přepisu na sekundu zvuku na jedné L40S.

| Model | WER P | WER F | WER L (dlouhé záznamy) | WER P, výroky ≤ 3 s | RTF P | VRAM | Licence |
|---|---|---|---|---|---|---|---|
| NVIDIA Canary-1b-v2 (NeMo, kousky 30 s) | **4,67 %** | **8,71 %** | 14,7 % | 6,1 % | 0,012 | 12,4 GB | CC BY 4.0 |
| Whisper large-v3 (transformers) | 5,97 % | 10,40 % | 19,6 % | 7,3 % | 0,019 | 9,3 GB | MIT |
| faster-whisper large-v3-turbo (CTranslate2, VAD) | 6,25 % | 11,63 % | **13,6 %** | 8,5 % | 0,019 | — | MIT |
| Whisper large-v3-turbo (transformers) | 6,30 % | 11,71 % | 20,1 % | 8,3 % | 0,008 | 2,6 GB | MIT |
| NVIDIA Parakeet-tdt-0.6b-v3 (NeMo) | 6,62 % | 12,30 % | 16,8 % | 10,0 % | **0,003** | 8,9 GB | CC BY 4.0 |
| **Whisper turbo doladěný na PSP (T1), CTranslate2** | **2,07 %** | **8,08 %** | **8,7 %** (dávky VAD) | **2,2 %** | 0,016 | — | CC BY 4.0 (data) |

Sada L: 12 jednacích dnů 2021ps, ~20 h souvislého zvuku, srovnání proti stenozáznamu. Stenozáznam je redigovaný, takže L ukazuje i redakci, ne jen chyby modelu. Na dlouhém záznamu vyhrává faster-whisper s VAD. Pipeline v transformers (kousky 30 s bez časových značek) ztrácí 6 bodů.

- **Doporučení dnes:**
  - Doladěný Whisper turbo (T1) je nejpřesnější na všech třech sadách. Je ve formátu CTranslate2 float16, který faster-whisper načte přímo (`$PSP_DATA/models/whisper-psp-turbo/whisper-psp-turbo-ct2`, hash v `recon/uc33_ft.json`).
  - Dlouhý záznam přepisuj jen v `BatchedInferencePipeline` s `without_timestamps=True`. Model se učil bez časových značek a v sekvenčním režimu faster-whisperu má 22 % WER.
  - Canary-1b-v2 je druhý nejlepší, ale potřebuje NeMo, které služba `asr` na SPARKu nemá (U7).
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

Postup se dá přenést na „teplotu“ i jiné štítky nad projevy:
1. **Učitel:** Qwen3-30B-A3B označil 224 tis. projevů 2006–2026 za 16,8 h GPU a 5,4 kWh (~4 Kč na 1 000 projevů).
2. **Slabá kontrola:** postoj v rozpravě sedí se závěrečným hlasováním řečníka v 75–85 % podle období.
3. **Rozhodčí:** větší model (Qwen3-32B) na 300 projevech za období ukáže, kde je hranice štítků neostrá. Učitel a rozhodčí se shodnou jen ve 45–53 % všech šesti tříd, ale u pro/proti v 64–78 %; opačná polarita je výjimečná.
4. **Žák:** XLM-R large doučený na 78,5 tis. projevech za 1,3 h dává:
   - macro-F1 63,0 a přesnost 69 % proti učiteli;
   - ECE 0,087;
   - 202 projevů/s na GPU;
   - v ONNX int8 2,2 projevu/s na dvou jádrech a 1,9 GB RAM, za cenu 2,3 bodu přesnosti.
5. **Pasti:**
   - mmBERT (ModernBERT) dynamickou kvantizaci int8 nesnese: přesnost spadne z 68 % na 56 %.
   - Torch 2.9 exportuje do ONNX přes `onnxscript`; bez něj je nutné `dynamo=False`.
   - Model nad 2 GB se ukládá s externími váhami do jednoho souboru.
6. **Před zobrazením uživatelům je potřeba zlatý vzorek:** brány pro/proti proti zlatu a rozptyl mezi kluby. Štítky hodnotí výrok, ne člověka, a žebříčky osob se nedělají.

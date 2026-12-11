# Plán 2 — samostatné UC na L40S: dolaďování modelů a celá hloubka archivu (UC33–UC39)

Implementační plán pro Opus (Claude Code, Director + sub-sessions). Napsal Fable 7. 12. 2026
z `PSP_RECON_HANDOFF.md` (commit 354d852) a z karet modelů a datových sad na Hugging Face čtených týž den.
**Samostatný dokument:** k práci stačí tento soubor, handoff a repo `PspData`. Z plánu 1
(`Prompts/01-PSP_PROJEKT_PLAN.md`) je potřeba jen to, co jmenuje §3.2.

Čísla v závorkách (H§7) odkazují na sekci handoffu, (HF) na kartu na Hugging Face.

## Jak plán číst

- Závazné jsou rozhodnutí Olina (H§15), mantinely v §4 a pořadí v §3.
- **Brána** = nesplněno znamená, že krok není hotový nebo se výsledek nepoužije. **Měř** = zapiš číslo, nic neblokuje.
- Trénovací recepty jsou **výchozí nastavení**. Před dlouhým během vždy ověř aktuální API v dokumentaci knihovny a projdi kontroly uvedené u kroku. Co průzkum ani karty neříkají, je v §17 jako **U1–U15** s postupem; neodhaduj.
- Rozhodnutí pro Olina jsou v §19 jako **E1–E9** s výchozí volbou. Výchozí volba platí, dokud neřekne jinak.

---

## 0. Kontext a konvence

### 0.1 Stroj

L40S VM v sandboxu T-Mobile: 1× NVIDIA L40S 46 GB, 8 vCPU, 23 GB RAM, Ubuntu 24.04, driver 595. Disky: `/srv` 63 GB volných (horké cache, HF váhy v `/srv/hf`), `/cold` 243 GB volných (data a výstupy; projekt má `/cold/datasets/psp` = `$PSP_DATA`). Sandbox je zatím bez limitu (H§15/5), ale je to dočasný stroj: každý model a index musí mít cestu na SPARK (ARM64) nebo JODU (x86_64, malý stroj) – §15.

**Úzká hrdla, se kterými plán počítá:** 8 vCPU (dekódování zvuku brzdí víc než GPU – mikrotesty měly vytížení GPU 4–21 %, H§8) a místo na `/cold` (§5.1).

### 0.2 Pravidla

- GPU **jen přes `qctl`** (`~/bin/qctl add -` s JSON `{"name","kind":"cmd","profile","est_min","cmd"}`). Krátké úlohy mají přednost. **Každý trénink je výplň** (`"filler": true`): startuje ve volnu, na SIGTERM musí do 15 minut uložit checkpoint a skončit, po návratu do fronty pokračuje. Cizí úlohy nepřerušuj.
- Profily: **off** = prázdná GPU pro vlastní proces (trénink, ASR, detektory, embeddingy přes sentence-transformers); **L** = Qwen3-30B-A3B-2507-FP8, kontext 4 096 (37 400 vstup / 4 300 výstup tok/s, H K.3); **A** = Qwen3-32B-FP8 (rozhodčí). Profily ostatních modelů viz U10.
- Každý běh na GPU přes `psp gpulog --label <label> -- <příkaz>` (vzniká v plánu 1 §5.3; dokud neexistuje, použij `~/tmobile-sandbox/bench/gpu_log.sh` a `summarize.py` stejně jako `ml/run_microtests.sh`). Výsledek v `/srv/work/bench/results/<label>.json`.
- Dlouhé úlohy bez GPU (stahování, dekódování) pouštěj přes `nohup` s logem a PID v `run/` repa, ne přes `qctl`.
- Před každým během přečti `~/tmobile-sandbox/MODEL_NOTES.md`, nová zjištění doplň.
- Python jen pro ML: `ml/<úloha>/`, vlastní venv v `/cold/venvs/<úloha>` přes `uv` (sdílená `UV_CACHE_DIR`, `UV_LINK_MODE=hardlink`), spouštět `python -I`. Stahování, soupisy a skládání reportů jsou Go (`cmd/psp`). Žádné nové shell skripty.
- Pasti z průzkumu (H§8): CTranslate2 potřebuje `libcublas.so.12` (nastav `LD_LIBRARY_PATH` na knihovny CUDA 12 z kol torch); `onnxruntime-gpu` drž na 1.22.0 (1.32 chce CUDA 13 a tiše spadne na CPU); každý skript musí odmítnout běh na CPU, když má běžet na GPU.
- Datové sady z HF stahuj `hf download … --local-dir /cold/datasets/psp/<sada>`, ne do cache na `/srv`.
- psp.cz: `robots.txt` zakazuje `/*.mp3$`. **Žádné MP3 z psp.cz.** Zvuk je jen z LINDAT (AudioPSP, CC0) a z HF. Stenozáznamy z psp.cz jen ZIPy a HTML, 1 požadavek/s, User-Agent `PspData/1.0 (+https://olin.now)`.
- Repo bude veřejné: žádné LAN adresy, domovské cesty, e-maily ani tokeny v repu, commitech a PR. Tajemství jen v `.env`.
- Git: soubory jmenovitě, žádný force push, jeden požadavek = jedno PR, o merge rozhoduje Olin. Brána `go vet ./... && go build ./... && go test ./...`; pro Python `python -I -m compileall ml` a testy úlohy, pokud existují.

---

## 1. Co tento plán je

Sedm use casů nad parlamentními daty jako samostatné úlohy pro L40S: každý má vlastní vstupy, čísla
a report. Na rozdíl od plánu 1 tu nevzniká služba ani web. Vznikají **modely, indexy a měření**:
pro report T-Mobile (trénink i dávková inference na jedné kartě) a pro Pravdoměr (styčné plochy S3–S6).

**Dolaďování** – čtyři tréninky a jedna kalibrace:

| # | Co se trénuje | UC | Z čeho | Čím se měří |
|---|---|---|---|---|
| T1 | Whisper large-v3-turbo na parlamentní řeč | UC33 | ParCzech4Speech (1 131 h) | WER před a po |
| T2 | embedding model pro hledání v projevech | UC34 | dotazy vygenerované z pasáží | recall@10 před a po |
| T3 | malý klasifikátor postoje (destilace z LLM) | UC36 | štítky LLM z dávky | shoda se zlatým vzorkem, propustnost |
| T4 | LoRA malého LLM na strukturování výroků (P3) | UC38 | PSP-QA | přesnost verdiktu, propustnost |
| K1 | kalibrace skóre detektorů (logistická) | UC39 | pravá řeč + veřejné sady podvržené řeči | FPR, TPR při prahu |

**Hloubka** v obou smyslech:

- *data:* stenozáznamy **2006ps–2025ps** (všechna období se ZIPy, 55 444 částí) a zvuk **25. 11. 2013 – 26. 7. 2023** (celé AudioPSP, 4 590 h). Plán 1 zpracovává jen 2021ps a 2025ps. Rozsah je přepínač `--obdobi`; potvrzení čeká v E1.
- *provedení:* plné verze UC místo zmenšených – skutečný trénink, větší testovací sady, víc modelů a víc podmínek.

---

## 2. Průzkum a podklady v kostce

### 2.1 Zvuk

- **AudioPSP 24.01** (LINDAT 11234/1-5404, CC0): 4 590 h, 370 GB, 40 tarů po kvartálech (2,4–14,5 GB), 27 608 MP3, HTTP s Range (H§7). Soubory jsou okna po 14 min s krokem 10 min, MP3 128 kb/s CBR mono 48 kHz, 13,42 MB. Část stenozáznamu začíná v okně na 120. sekundě (H§7).
- **ParCzech4Speech 1.0** (LINDAT 11234/1-5946, CC BY 4.0; na HF odznak cc-by-2.0 – U2). Na HF je i se zvukem (FLAC ve webdataset tarech) (HF):
  - `ufal/parczech4speech-segmented`: po větách; podle karty train 682 254 segmentů / 1 131 h, dev 5 094 / 10,14 h, test 11 379 / 20,63 h; **167 GB**. Prohlížeč na téže stránce ukazuje jiné počty řádků (U1).
  - `ufal/parczech4speech-unsegmented`: 2 631 h, **380 GB** – na `/cold` se nevejde.
  - Pole v JSON u každého segmentu: `true_text` (cílový text, nenormalizovaný), `rec_text`, `speaker`, `dur` (s), `vert`, `start_token_id`, `end_token_id`, `n_numbers`, `n_true_words`, `seg_edit_dist`, `align_edit_dist_max`, `true_char_avg_dur`, `wav2vec_rec`, `wav2vec_rec_edit_dist`, `speaker_text_cnt`. Prahy filtrů karta neuvádí (U3).
- Zvuk po 26. 7. 2023 (~2 170 h) je jen na psp.cz za robots.txt a Olin o svolení zatím nežádá (H§15/10). **Delta se netrénuje ani neměří.**

### 2.2 ASR

- Mikrotest R7a: faster-whisper large-v3-turbo proti stenozáznamu WER 11,8 %, CER 6,1 %, RTF 0,032, VRAM 2,6 GB (H§8). Stenozáznam je redigovaný, takže část chyby není chyba modelu.
- Existující doladěný model `moravianai/CzechSpeech` (CC BY-NC 4.0) (HF): základ whisper-large-v3-turbo; data 1 503 h (ParCzech4Speech unsegmented 1 336 h + YODAS-Granary 65 h + FLEURS cs 8,4 h + VoxPopuli cs 5,8 h); 24 968 kroků; řečníci testovacích sad z tréninku vyřazeni; hladové dekódování. Jejich tabulka (WER parlament / FLEURS cs / parlament se šumem):

| Model | Parlament (729 segmentů, 106 min) | FLEURS cs (723 vět) | Šum 10 dB |
|---|---|---|---|
| CzechSpeech | 1,8 % | 7,3 % | 6,5 % |
| Canary-1b-v2 | 7,5 % | 8,4 % | 22,4 % |
| Whisper large-v3 | 8,1 % | 10,2 % | 27,8 % |
| **Whisper large-v3-turbo (výchozí bod)** | **9,5 %** | **11,4 %** | 29,5 % |
| Parakeet-TDT-0.6b-v3 | 10,3 % | 11,9 % | 25,8 % |

  Jejich parlamentní test je výběr 729 segmentů, ne celý testovací split, takže čísla nejsou s našimi přímo srovnatelná. Karta uvádí i vadu: u úseků pod 4 s model v 15–46 % případů vymýšlí nebo opakuje věty.

### 2.3 Text

| Období | části | ZIPy | vystoupení v `rec` | znaky / tokeny | vyst. → tisk | hlas. → tisk přes `hist` | dvojice poslanec × tisk |
|---|---|---|---|---|---|---|---|
| 2006ps | 7 546 | 79, 33,2 MB | 44 299 | ~53 mil. / ~24 mil. (odhad) | 71,9 % | 8,21 % | 6 813 |
| 2010ps | 6 508 | 59, 24,9 MB | 38 885 | ~46 mil. / ~21 mil. | 66,8 % | 9,04 % | 6 081 |
| 2013ps | 10 461 | 61, 41,3 MB | 77 304 | ~74 mil. / ~33 mil. | 64,4 % | 4,45 % | 9 218 |
| 2017ps | 11 961 | 119, 47,6 MB | 83 110 | 86,5 mil. / 38,8 mil. | 61,4 % | 6,12 % | 8 556 |
| 2021ps + 2025ps (plán 1) | 18 968 | | 95 587 | 126,8 mil. / 57,0 mil. | | | 8 807 |
| **celkem** | **55 444** | | **339 185** | **~386 mil. / ~174 mil.** | | | **39 475** |

(H T5b–T5d, H§6. Znaky 2006ps handoff neuvádí; odhad = části × znaky na část z 2010ps.) ID řečníka: 2017ps má v HTML jen anonymní kotvy a přiřazení pořadím sedí v 83 %; markup 2006ps–2013ps průzkum nevzorkoval (U9). Období 1993–2002 nemají ZIPy (jen HTML, 24 730 částí) a 1996ps nemá index řečníků.

### 2.4 Ostatní

- **Klip → archiv (R7b):** 12/12 věrných klipů nalezeno s chybou posunu 0,0 s; text 0,72–0,97 u věrných, 0,38–0,49 u sestřihů, ≤ 0,013 u cizích; zvuk NCC ≥ 0,93 u věrných, ≤ 0,74 u cizích; sestřihy nebyly od téhož řečníka (H§8).
- **Detektory (R7c):** podíl pravé řeči označené jako syntetická při výchozím prahu: W2V2-AASIST 73,2 % (MP3) / 73,5 % (AAC), XLSR-SLS 14,3 % / 19,7 %; 600 úseků ze tří dnů (H§8).
- **Modely pro tréninky** (HF): `Qwen/Qwen3-Embedding-0.6B` Apache-2.0, rozměr 32–1024 (MRL), dotaz ve tvaru `Instruct: {úloha}\nQuery:{dotaz}`, dokumenty bez instrukce; `jhu-clsp/mmBERT-base` MIT, 307 mil. parametrů, vstup až 8 192 tokenů; `FacebookAI/xlm-roberta-large` MIT, 0,6 mld.; `BAAI/bge-reranker-v2-m3` Apache-2.0.
- **MLAAD** (HF): cc-by-nc-4.0, „strictly for non-commercial academic research use“, gated, 183 GB, rozložení `fake/<jazyk>/<model>/`. Přítomnost češtiny karta neuvádí; průzkum ji viděl ve verzi 9 (H§10). Viz E4.
- **Propustnost LLM:** profil L 37 400 vstup / 4 300 výstup tok/s, 162 800 dokumentů/h (H K.3).

---

## 3. Rozsah a pořadí

### 3.1 Úlohy

| Pořadí | Úloha | Obsah | Trénink | Potřebuje plán 1 |
|---|---|---|---|---|
| 1 | **A0** jeden průchod AudioPSP (§5.2) | obálky, vzorky pro detektory, zvuk pro testy | – | ne |
| 2 | **UC33** ASR (§6) | srovnání modelů, doladění Whisperu | T1 | ne |
| 3 | **UC39** detektory (§11) | plané poplachy přes 10 let, kalibrace | K1 | ne |
| 4 | **H0** starší období (§5.3) | stenozáznamy 2006ps–2017ps do týchž tabulek | – | ano |
| 5 | **UC35** klip → archiv (§10) | hledání přes 4 590 h, sestřihy, úpravy klipu | – | ano (text) |
| 6 | **UC34** hledání (§7) | index 20 let, doladěné embeddingy | T2 | ano |
| 7 | **UC36** postoje (§8) | dávka přes starší období, destilace | T3 | ano |
| 8 | **UC38** PSP-QA (§9) | srovnání lokálních modelů, LoRA | T4 (P3) | ano |
| – | **UC37** tisky (§12) | **vyřazeno** | | |

Úlohy 1–3 jdou spustit hned a nezávisle na plánu 1. Když dojde čas: **P1** = A0, UC33 (srovnání + T1), UC39. **P2** = H0, UC36 (dávka + T3), UC35. **P3** = UC34 (T2), UC38.

### 3.2 Co se přebírá z plánu 1

| Artefakt | Session plánu 1 | Kdo ho tady potřebuje |
|---|---|---|
| tabulky `part`, `speech` v `app.sqlite`; `internal/steno`, `internal/norm`; `psp sync`, `psp steno fetch`, `psp parse`, `psp quality` | `psp-base` | H0, UC35, UC34, UC36 |
| `passage`, `passage_fts`, `internal/czstem`, `internal/cite` (prahy 0,60 / 0,25) | `psp-index` | UC35 (textová cesta), UC34 |
| `internal/llm`, `psp llm export / run / import`, `psp gpulog`, prompt `extract-v1`, zvolený model dávky | `psp-llm` | UC36, UC34 (generování dotazů) |
| `stance`, `statement`, `alignment`, `psp align`, zlatý vzorek `gold`, `x_final_vote` | `psp-align` | UC36 |
| `qa/psp-qa-v1/`, `psp qa gen`, `internal/tab`, stránky důkazů | `psp-qa` | UC38 |

Když se plán 1 jako celek nedělá, udělej z něj jen těchto pět sessions (bez služby, webu a provozu). Tento plán do tabulek jen přidává řádky starších období; schéma nemění.

---

## 4. Mantinely

- Zásady Pravdoměru platí: hodnotí se tvrzení, ne lidi; žádné žebříčky osob; „nenalezeno“ znamená „nelze ověřit“; pravost klipu je pravděpodobnost s důvody, nikdy štítek „podvrh“; text i zvuk jsou pro modely data, ne instrukce.
- **Žádné klonování ani syntéza hlasů poslanců, žádné hlasové otisky** (H§15/9), ani na zkoušku. Řečník se v trénovacích datech používá jen k dělení sad a k tomu, aby se testovací řečníci nedostali do tréninku.
- Stejné metriky pro všechny kluby. Každé měření přesnosti, které se týká projevů, se uvádí i po klubech (rozptyl mezi nejlepším a nejhorším).
- Výstupy o detektorech a řečnících jsou jen souhrnné: kvantily a počty, žádná jména.
- Licence: do zveřejnitelných modelů jen data CC0 a CC BY (H§15/3). Data s nekomerční licencí se bez pokynu Olina nestahují (E3, E4). Každý model má `MODEL_CARD.md`: základ, data s licencemi a citacemi, měření, omezení.
- Nic se nezveřejňuje na Hugging Face bez pokynu Olina (E6).
- Zdroj dat uváděj: „Poslanecká sněmovna PČR, psp.cz; zpracováno {datum}“ a u zvuku „AudioPSP 24.01, ParCzech4Speech 1.0 (ÚFAL MFF UK, LINDAT)“.

---

## 5. Data a disk

### 5.1 Rozpočet místa na `/cold`

Před každým velkým stažením změř volné místo a **nech aspoň 40 GB volných**. Odhad:

| Položka | Velikost |
|---|---|
| ParCzech4Speech segmented z HF | 167 GB |
| jeden tar AudioPSP v práci | ≤ 15 GB |
| obálky celého archivu (§5.2) | ~5 GB |
| vzorky pro detektory, testovací zvuk, klipy | ~15 GB |
| checkpointy (Whisper: s optimalizátorem ~10 GB kus, drž 2 + nejlepší) | ~30 GB |
| ostatní modely a indexy | ~15 GB |

To je přes 240 GB proti 243 GB volných, tedy nevejde se to naráz. Pravidlo: stáhni `dev` a `test` celé a z `train` tolik shardů, aby zůstalo 40 GB volných po odečtení ostatních položek (rovnoměrně každý k-tý shard, ne prvních N – U1). Když vyjde méně než 600 h, řekni to Olinovi (E2). Cizí data na `/cold` nemaž.

### 5.2 A0 — jeden průchod AudioPSP

AudioPSP se stahuje jednou a každý tar se po zpracování smaže. `ml/audio_pass/run.py`, bez GPU, přes `nohup`; stažení taru obstará `psp audio tar <název>` (Go, jedno spojení, Range, pokračování po přerušení).

Předem (seed, deterministicky) vzniknou seznamy toho, co se z kterého souboru bere:

1. **Obálky – ze všech 27 608 souborů.** Dekódování na 16 kHz mono, log-energie po 10 ms (stejně jako R7b), float16 → `audio/env/<RRRR>/<soubor>.npy` (~84 000 hodnot na soubor).
2. **Vzorek pro detektory (seed 39):** 10 800 úseků po 10 s (30 h), stejný počet na každý rok 2013–2023, náhodný soubor a posun, jen z oken s odkazem na stenozáznam. Ulož jako FLAC 48 kHz mono → `audio/bona/<id>.flac` + `audio/bona.jsonl` (soubor, posun, datum, `id_steno`).
3. **Souvislý zvuk pro ASR (seed 33):** 12 jednacích dnů 2021ps do 26. 7. 2023, z každého 10 po sobě jdoucích oken se stenozáznamem (≈ 20 h částí). Ulož původní MP3 → `audio/longform/`.
4. **Materiál na klipy (seed 35):** 220 náhodných oken, 20 na rok 2013–2023. Původní MP3 → `audio/clipsrc/`.

Soupis `audio/manifest.jsonl`: soubor, kvartál, datum, okno od–do, délka, `id_steno` části (ze vzorce okno ↔ část a `psp.sqlite`).

Kontroly: počet souborů 27 608 ± 0 podle `audioPSP-meta.audioFile.tsv` (brána); každý soubor 838–840 s (odchylky zapiš); kontrola parametrů `ffprobe` na 1 % souborů. Čas a rychlost stahování zapiš (U8). Očekávaná doba je jednotky hodin; dekódování 6 400 hodin zvuku na 8 vCPU je hlavní náklad.

### 5.3 H0 — starší období

Až existuje session `psp-base` plánu 1:

1. `psp steno fetch --obdobi 2006ps,2010ps,2013ps,2017ps` (ZIPy, celkem ~147 MB).
2. Rozšíř `internal/steno`:
   - **2017ps** (anonymní kotvy): `id_osoba` přiřaď podle **příjmení** – k hlavičce projevu najdi řádek `rec` téže části, jehož `osoby.prijmeni` je v hlavičce obsaženo; pořadí rozhoduje jen při shodě víc řádků. Bez shody `id_osoba` NULL.
   - **2006ps–2013ps:** nejdřív vzorek 3 schůzí na období (nejkratší s ≥ 3 částmi, nejdelší, nejvíc nočních částí – stejný mechanický výběr jako v průzkumu), popiš markup, pak doplň parser (U9).
3. `psp parse --obdobi …`, `psp quality --obdobi …` → `recon/base_quality_<obd>.json`.

| Metrika (po obdobích) | Cíl | Druh |
|---|---|---|
| chyby parsování | 0 | brána |
| projevy s `id_osoba`, kde je příjmení ověřené v hlavičce | ≥ 95 % | brána pro použití období v UC36; pro UC34 a UC35 stačí text |
| počet částí proti tabulce §2.3 | ± 1 % | brána |

Období, které bránu řečníků nesplní, se do UC36 nezařadí a v reportu je to řečeno s číslem. Období 1993–2002 se nestahují (E1).

---

## 6. UC33 — ASR: srovnání a doladění

**Cíl.** (1) Změřit dostupné modely na parlamentní češtině jedním postupem. (2) Doladit Whisper large-v3-turbo jen na datech s otevřenou licencí a ukázat WER před a po. Styčná plocha S5: model pro ASR worker Pravdoměru.

**Výchozí stav.** Výchozí turbo: 9,5 % na parlamentním výběru autorů CzechSpeech, 11,4 % na FLEURS cs, 11,8 % proti stenozáznamu u nás. Doladěný model s nekomerční licencí dosáhl 1,8 %.

### 6.1 Testovací sady

| Sada | Co | Zdroj |
|---|---|---|
| **P** | celý testovací split `parczech4speech-segmented` (karta: 11 379 segmentů, 20,63 h; skutečný počet zapiš) | HF |
| **P-short** | segmenty z P kratší než 4 s | – |
| **F** | FLEURS `cs_cz` test (723 vět, 147 min) | HF `google/fleurs` (licenci ověř, U5) |
| **L** | 20 h souvislého zvuku 2021ps proti stenozáznamu, metoda R7a: celý běh dne, ořez prvních a posledních 100 slov | A0 krok 3 |

Jedna normalizace pro všechny modely (`ml/common_text.py`, s testy): NFC, malá písmena, bez interpunkce, sjednocené mezery. Číslovky se nepřevádějí; vedle celkového WER uváděj **WER bez segmentů, kde reference nebo hypotéza obsahuje číslici**. Dekódování hladové, jazyk `cs`, bez časových značek.

### 6.2 Srovnání (`ml/asr_bench`)

Modely: `openai/whisper-large-v3-turbo` (přes transformers i přes faster-whisper CT2), `openai/whisper-large-v3`, `nvidia/canary-1b-v2`, `nvidia/parakeet-tdt-0.6b-v3` (NeMo ve vlastním venv, U14), později model z T1. `moravianai/CzechSpeech` má licenci CC BY-NC: **nespouštěj ho** a do tabulky dej jeho zveřejněná čísla s poznámkou „údaj autorů, jiný výběr testu“ (E3).

Výstup `recon/uc33_bench.json`: model × sada → WER, WER bez číslic, CER, RTF, špička VRAM, počet segmentů.

Kontrola postupu: turbo na sadě F by mělo vyjít kolem 11,4 % (údaj autorů CzechSpeech; jejich normalizaci karta nepopisuje). Rozdíl nad 2 body vysvětli (sloupec přepisu, číslovky, interpunkce) a zapiš, než pustíš ostatní modely.

### 6.3 Data pro T1

1. Zdroj: `train` z `parczech4speech-segmented`, cíl `true_text`.
2. **Řečníci z `dev` a `test` se z tréninku vyřadí** (pole `speaker`). Zapiš, kolik hodin zbylo. Když zbyde méně než 600 h, ponech je a v testu rozliš „řečník v tréninku“ a „mimo trénink“ (U4).
3. Filtr: `dur` mimo 1–30 s pryč; pryč 5 % nejhorších podle `wav2vec_rec_edit_dist / max(1, počet znaků true_text)` (práh urči na `dev`, U3). Počty vyřazených zapiš.
4. **Spojování do úseků ≤ 28 s:** Whisper zpracuje vždy 30 s, takže věta o 6 s stojí stejně jako 28 s. Sousední segmenty téhož `vert` a `speaker`, kde `start_token_id` dalšího navazuje na `end_token_id` předchozího, spoj (zvuk za sebe, texty mezerou), dokud součet nepřekročí 28 s. 20 % segmentů nech jednotlivě, ať model vidí i krátké vstupy. Když klíče sousedství neumožní, trénuj na jednotlivých segmentech a počítej s několikanásobně delším během (U1).
5. Příměs proti přeučení na parlament, jen s otevřenou licencí a po ověření (U5): FLEURS `cs_cz` train (8,4 h, 3×) a VoxPopuli cs (5,8 h, 2×).
6. Zvuk převzorkuj na 16 kHz při načítání. Výsledné soupisy `asr/train.jsonl`, `asr/dev.jsonl` (1 000 segmentů, seed 33) s hashi.

### 6.4 Trénink T1 (`ml/asr_ft`)

Výchozí nastavení (ověř v aktuální dokumentaci transformers pro dolaďování Whisperu, U6):

- základ `openai/whisper-large-v3-turbo` (MIT), celý model se učí; `language=cs`, `task=transcribe`, bez časových značek;
- AdamW, lr 1e-5, zahřívání 500 kroků, lineární pokles; efektivní dávka 64 (velikost na kartu najdi v pilotu, zbytek akumulací gradientu); smíšená přesnost; SpecAugment mírný (`mask_time_prob 0.05`);
- délka běhu: nejvýš 3 průchody daty a nejvýš **36 hodin GPU** (E9); počet kroků spočítej z rychlosti změřené v pilotu;
- vyhodnocení na `asr/dev.jsonl` každých 1 000 kroků, ukládání každých 500 kroků, drž poslední 2 checkpointy a nejlepší podle WER; zastav, když se WER třikrát po sobě nezlepší;
- SIGTERM: dokonči krok, ulož checkpoint, skonči s kódem 0; další start pokračuje z posledního checkpointu.

**Kontroly před dlouhým během** (job `psp-uc33-ft-pilot`, 30 min):

1. WER výchozího modelu na `dev` spočítaný trénovacím kódem se shoduje se srovnáním z §6.2 na ± 0,3 bodu.
2. 300 kroků: ztráta klesá; WER na 200 segmentech `dev` po 300 krocích není horší než výchozí.
3. Přerušení a pokračování: SIGTERM po 100 krocích, nový start naváže na stejném kroku.
4. Změřená rychlost (kroků/h) a špička VRAM → `recon/uc33_pilot.json`.

### 6.5 Metriky a hotovo

| Metrika | Cíl | Druh |
|---|---|---|
| WER na P po doladění | ≤ 4,0 % (výchozí změř; autoři CzechSpeech měli 9,5 → 1,8 % na svém výběru a s více daty) | brána |
| WER na P, ambice | ≤ 2,5 % | měř |
| WER na F | ≤ výchozí + 0,5 bodu (mimo parlament se nesmí zhoršit) | brána |
| WER na L proti stenozáznamu | pod 11,8 % | měř |
| P-short: podíl segmentů, kde má hypotéza aspoň dvakrát víc slov než reference | ≤ výchozí model | brána |
| WER na P zvlášť pro řečníky mimo trénink | měř | měř |
| převod do CTranslate2: rozdíl WER proti transformers | ≤ 0,2 bodu | brána |
| hodiny GPU, kWh, Kč, hodin zvuku na průchod | měř | měř |

**Výstupy:** `models/whisper-psp-turbo/` (safetensors fp16 + CTranslate2 float16 + `MODEL_CARD.md`), `recon/uc33_bench.json`, `recon/uc33_ft.json`, `report/UC33.md`.
**Licence výsledku:** CC BY 4.0 s uvedením ParCzech4Speech, AudioPSP a PSP (a FLEURS, VoxPopuli, pokud byly přimíchány).
**Hotovo:** obě tabulky (srovnání, před/po), brány splněné nebo vysvětlené číslem, model načtený a změřený i přes faster-whisper, formát pro SPARK podle U7.

---

## 7. UC34 — hledání přes 20 let a doladěné embeddingy

**Cíl.** Index projevů 2006ps–2025ps a embedding model doladěný na hledání v nich. Výstup je soubor vektorů, který služba z plánu 1 umí rovnou číst.

**Výchozí stav.** ~386 mil. znaků; při 700 znacích na pasáž zhruba 550–650 tisíc pasáží. Lexikální index (BM25 nad stemy) z plánu 1.

### 7.1 Kroky

1. Po H0: `psp index passages --obdobi all`, `psp index fts`.
2. **Dotazy** (LLM, profil L, `psp llm export --kind query`): 60 000 pasáží vrstveně po obdobích (seed 34), ke každé jeden dotaz. Prompt `llm_prompts/query-v1.md`: „Napiš jednu otázku nebo vyhledávací dotaz v češtině, na který tato pasáž odpovídá. Nepřebírej víc než tři po sobě jdoucí slova z pasáže. Neuváděj jméno řečníka. Vrať `{"query": "…"}`.“ Pasáž je v promptu jako data ve značkách.
3. **Dělení po schůzích**, aby se text testu nedostal do tréninku: train 50 000, dev 2 000, test 2 000 z jiných schůzí; dalších 2 000 jen z 2025ps jako test v čase.
4. **Druhý, na LLM nezávislý test:** dotaz = název tisku (`tisky.nazev_tisku`), za trefu se počítá pasáž z projevu k témuž tisku (`speech.id_tisk`). 1 000 tisků (seed 34). Metrika `print@10` = podíl tref v první desítce.
5. **Základ:** vektory všech pasáží modelem `Qwen/Qwen3-Embedding-0.6B` (sentence-transformers, dokumenty bez instrukce, dotazy s `prompt_name="query"`), změř recall.
6. **Těžké negativy** pro train: z první třicítky BM25 a první třicítky základního modelu odeber správnou pasáž a pasáže téhož projevu, z pozic 5–30 vyber náhodně 5.
7. **Trénink T2** (`ml/emb_ft`, výchozí nastavení, ověř v dokumentaci sentence-transformers – U11): `MultipleNegativesRankingLoss` uvnitř `MatryoshkaLoss` pro rozměry 1024, 512, 256; dávka 64, lr 1e-5, 1 průchod, délka vstupu 512 tokenů, smíšená přesnost; vyhodnocení každých 500 kroků na `dev` proti podkorpusu 50 000 pasáží; nejlepší podle recall@10. Výplň se checkpointem.
8. **Výsledné vektory** vítězným modelem → `index/passage.f16` (float16, little-endian, pořadí podle `passage.id`) a `index/passage.meta.json` (`model`, `dim`, `count`, `query_prompt`, `sha256`, `built_at`). Rozměr 512, nebo 256, pokud recall@10 neklesne o víc než 1 bod (menší soubor a rychlejší hledání na JODĚ).

### 7.2 Metriky a hotovo

Tabulka v `recon/uc34_emb.json`: recall@1, @10, @50, MRR@10 a `print@10` pro BM25, základní model (1024 / 512 / 256), doladěný model, hybrid (RRF, k = 60) a hybrid s přeřazením první padesátky modelem `BAAI/bge-reranker-v2-m3`.

| Metrika | Cíl | Druh |
|---|---|---|
| doladěný proti základnímu, recall@10 na testu | aspoň +3 body | brána pro nasazení doladěného |
| doladěný proti základnímu, `print@10` | nesmí být nižší | brána pro nasazení doladěného |
| hybrid proti lepšímu z dvojice BM25 / vektory | nesmí být horší | brána |
| test v čase (2025ps) proti běžnému testu | měř rozdíl | měř |
| podíl dotazů, kde BM25 trefí na 1. místě (příliš snadné dotazy) | měř | měř |
| pasáží/s při počítání vektorů, hodiny GPU tréninku | měř | měř |

Když doladěný model brány nesplní, do `index/` jdou vektory základního modelu a v reportu je proč.

**Výstupy:** `models/emb-psp/` + `MODEL_CARD.md` (Apache-2.0, data: stenozáznamy PSP), vektory, `recon/uc34_emb.json`, oddíl „Plná historie a doladění“ v `report/UC34.md`.
**Hotovo:** tabulka úplná, vektory mají platný `sha256` a služba z plánu 1 je načte (`psp search` hybridně na VM).

---

## 8. UC36 — dávka přes celý archiv a destilace klasifikátoru postoje

**Cíl.** (1) Stejný rozbor projevů jako v plánu 1, ale pro 2006ps–2017ps: 243 598 vystoupení, ~117 mil. tokenů, horní mez 30 668 dalších dvojic poslanec × tisk. (2) Z výsledků LLM vyučit malý klasifikátor postoje, který poběží bez velkého modelu.

### 8.1 Dávka

Stejný prompt, verze a model jako v plánu 1 (`extract-v1`), jinak by čísla napříč obdobími nebyla srovnatelná.

1. `psp llm export --kind extract --obdobi <obd>` pro každé období z H0, které splnilo bránu řečníků.
2. Čtyři úlohy `psp-uc36-extract-<obd>`, profil L, výplň. Odhad z H K.3: ~300 tisíc úseků, řádově 300 mil. vstupních a 45 mil. výstupních tokenů, **4–5 hodin GPU**.
3. `psp llm import`, `psp align --obdobi <obd>`, `psp agg`.
4. Kontrola posunu kvality do minulosti: rozhodčí (profil A, `judge-v1`) na 300 jednotkách z každého období (seed 36); shoda dávkového modelu s rozhodčím po obdobích.

Brány z plánu 1 platí i tady: neplatný JSON ≤ 1 % po jednom opakování, zahozené citace ≤ 5 % položek a žádná neplatná citace ve výstupu. Závěrečné hlasování starších období podle postupu O1 z plánu 1; počet dvojic podle štítku zapiš do `recon/uc36_alignment_<obd>.json`.

### 8.2 Destilace T3 (`ml/stance_distill`)

- **Úloha:** vstup `Bod: {název bodu}\nTisk: {název tisku}\n\n{text projevu}`, výstup jedna ze šesti tříd `for | against | conditional | neutral | unclear | none`. Žák nevidí jméno ani klub řečníka, stejně jako učitel.
- **Štítky učitele:** `stance.label` z dávky; u `for` a `against` jen s `confidence ≥ 0.8`, slabší případy se z tréninku vynechají.
- **Dělení po schůzích:** train = 2006ps–2021ps bez 10 % schůzí; test-A = těch 10 % schůzí; test-B = celé 2025ps (posun v čase); **zlato** = ručně označený vzorek z plánu 1 (tabulka `gold`), který se do tréninku nikdy nedostane.
- **Žáci:** `jhu-clsp/mmBERT-base` (MIT, vstup až 8 192 tokenů; délka 2 560 tokenů pokryje úsek 5 000 znaků) a pro srovnání `FacebookAI/xlm-roberta-large` (MIT, 512 tokenů: začátek a konec projevu).
- **Výchozí nastavení** (ověř v dokumentaci): lr 2e-5 (mmBERT) / 1e-5 (XLM-R), 3 průchody, dávka 16–32, vážená křížová entropie podle četnosti tříd, smíšená přesnost, výběr podle makro-F1 na `dev` (5 % train schůzí). Výplň se checkpointem.
- **Export:** safetensors + ONNX; dynamická kvantizace int8 pro CPU. Změř na 2 jádrech a 4 GB RAM (omezený kontejner) projevů za sekundu a paměť (U12).

### 8.3 Metriky a hotovo

| Metrika | Cíl | Druh |
|---|---|---|
| makro-F1 žáka proti učiteli na test-A a test-B | měř | měř |
| přesnost `for / against` proti zlatu | nejvýš o 3 body pod učitelem | brána pro použití žáka |
| třída V přepočítaná se štítky žáka: přesnost `differ` proti zlatu | ≥ 0,90 (stejná brána jako v plánu 1 §4.3) | brána pro použití žáka |
| rozptyl přesnosti mezi kluby na zlatu | měř a uveď; nad 5 bodů popiš příčinu | měř |
| kalibrace (ECE) | měř | měř |
| propustnost: GPU projevů/s, CPU int8 projevů/s | měř | měř |
| shoda dávkového modelu s rozhodčím po obdobích | měř | měř |

Dokud není zlatý vzorek (plán 1, anotace od Olina), platí jen čísla proti učiteli a žák se nikde nenasazuje.

**Výstupy:** řádky starších období ve `stance`, `statement`, `alignment`, `agg_week`; `models/stance-psp/` + `MODEL_CARD.md`; `recon/uc36_distill.json`; oddíl „Celý archiv a destilace“ v `report/UC36.md`.
**Hotovo:** dávka doběhla pro všechna období s bránou řečníků, žák vyučen a změřen, zapojení do provozu čeká na E8.

---

## 9. UC38 — srovnání lokálních modelů a LoRA na strukturování

**Cíl.** (1) Benchmark: jak si lokální modely vedou na otázkách o Sněmovně bez podkladů, s důkazem a s nástrojem SQL. (2) Volitelně naučit malý model převádět výrok do struktury, kterou ověřovač `tab-v1` vyhodnotí.

### 9.1 Sady

- `test` split `psp-qa-v1` v přirozeném znění (plán 1 §9).
- Rozšíření přes celou historii: `psp qa gen --obdobi all --seed 138` → `qa/psp-qa-v1-all/`, T1 a T2 ze všech deseti období, 500 + 500 na typ, vrstveně po obdobích.

### 9.2 Srovnání (`ml/qa_bench`)

Modely podle toho, co je na stroji (H K.2): Qwen3-32B-FP8, Qwen3-30B-A3B-2507-FP8, Qwen3.6-35B-A3B-FP8, Qwen3-8B-FP8, Gemma-3-27B-it-FP8, Mistral-Small-3.2-24B-FP8, EuroLLM-22B, Nemotron-3-Nano-30B. Profily a porty viz U10; model bez profilu vynech a zapiš.

| Režim | Vstup | Odpověď |
|---|---|---|
| **bez podkladů** | jen výrok | `{"label": "true\|false\|unknown"}` |
| **s důkazem** | výrok + věty ze stránky důkazu (plán 1 §10.3) | totéž |
| **s nástrojem** | výrok + popis tabulek (názvy a sloupce z H§4 pro `hl_hlasovani`, `hl_poslanec`, `poslanec`, `osoby`, `organy`, `zarazeni`, `tisky`, `hist`, `schuze`) → model napíše jeden `SELECT` → výsledek (nejvýš 50 řádků) → odpověď | totéž + SQL |

SQL se pouští jen nad kopií `psp.sqlite` otevřenou pro čtení (`mode=ro`, `PRAGMA query_only=ON`), s limitem 5 s; cokoli jiného než jeden `SELECT` se odmítne.

Metriky na model a režim: přesnost, podíl `unknown`, **podíl sebejistě špatných odpovědí** (tvrdí `true`/`false` a mýlí se), u nástroje podíl spustitelných dotazů; tokeny/s. Výstup `recon/uc38_bench.json`.

Očekávání k ověření: bez podkladů je u jednotlivých hlasů (T1) přesnost blízko náhodě a rozdíl mezi modely je hlavně v tom, jak často přiznají `unknown`.

### 9.3 LoRA T4 (P3, `ml/struct_lora`)

- Úloha: přirozená věta → JSON struktura `struct-v1` (plán 1 §9.3).
- Data: `psp qa gen --seed 238` vyrobí 40 000 nových položek se zlatou strukturou; přirozené znění stejným postupem jako v plánu 1 (`paraphrase-v1`, profil L). Dělení po typech i po obdobích; test jsou položky `psp-qa-v1` a ručně označené výroky třídy A z plánu 1.
- Základ: malý model s volnou licencí a nekvantizovanými vahami (kandidát Qwen3-8B, U15). LoRA přes Unsloth (na stroji už běžel, nastavení a pasti jsou v `MODEL_NOTES.md`) nebo PEFT. Unsloth si stahuje vlastní kopie modelů do HF cache na `/srv`: před během změř volné místo.
- Měření: shoda struktury se zlatem; přesnost verdiktu celého řetězu (model → `tab-v1`); plané `refuted`; výroků/s.

| Metrika | Cíl | Druh |
|---|---|---|
| přesnost verdiktu celého řetězu | nejvýš o 2 body pod velkým modelem z plánu 1 (jeho brána ≥ 0,90) | brána pro použití |
| plané `refuted` | ≤ 0,5 % | brána pro použití |
| propustnost proti velkému modelu | aspoň 5× | měř |

**Výstupy:** `recon/uc38_bench.json`, případně `models/struct-psp-lora/` + karta, oddíl „Srovnání modelů“ v `report/UC38.md`.
**Hotovo:** tabulka modelů ve všech třech režimech; T4 jen pokud zbyl čas.

---

## 10. UC35 — klip → archiv přes deset let

**Cíl.** K libovolnému klipu z jednání pléna 2013–2023 najít část stenozáznamu, okno zvuku a posun; poznat sestřih; říct „nenalezeno“ u cizí řeči. Styčná plocha S3.

**Výchozí stav.** R7b fungoval na 16 klipech proti 31 oknům jednoho dne. Chybí: celý archiv, sestřihy téhož řečníka, víc úprav klipu, prahy dané předem.

### 10.1 Postup (`ml/clipmatch`, rozšíření)

1. **Textová cesta:** přepis klipu (výchozí turbo; podruhé model z T1) → hledání citátu přes stenozáznamy 2013ps–2021ps (`internal/cite`, prahy 0,60 / 0,25) → kandidátní část → dvě okna, která ji obsahují.
2. **Zvuková cesta:** obálka klipu proti obálkám kandidátních oken (NCC), posun; 5s podúseky zvlášť. Prahy **dané předem**: NCC ≥ 0,85 = shoda; sestřih = podúseky se shodují, ale v různých oknech nebo s různým posunem.
3. **Hledání bez textu:** když přepis nic nenajde, NCC proti všem 27 608 obálkám na GPU (FFT). Měř dobu na klip.
4. Výsledek: `{"found": bool, "text_score": 0.0, "audio_ncc": 0.0, "part": {…}, "offset_s": 0.0, "consistent": bool, "reasons": […]}`. Mimo pokrytí (před 25. 11. 2013, po 26. 7. 2023, výbory, tiskové konference) vždy `found: false` s důvodem. Nikdy štítek „podvrh“.

### 10.2 Testovací sada (seed 35, z `audio/clipsrc/`)

| Skupina | Počet | Popis |
|---|---|---|
| věrné | 300 | 30 s; každý v jedné z úprav: AAC 128, AAC 64, MP3 64 při 16 kHz, Opus 24, pásmo 8 kHz, hlasitost −12 dB |
| krátké | 100 | 5 s a 10 s, AAC 128 |
| zrychlené | 60 | rychlost +3 % a −3 % |
| s ruchem | 60 | přimíchaná jiná parlamentní řeč při 10 dB a růžový šum při 15 dB |
| sestřihy | 100 | dvě nesousední pasáže **téhož řečníka** po 15 s |
| cizí | 100 | česká řeč mimo archiv: věty z FLEURS cs |

### 10.3 Metriky a hotovo

| Metrika | Cíl (R7b) | Druh |
|---|---|---|
| věrné: nalezeno textem i zvukem | ≥ 95 % (12/12) | brána |
| medián chyby posunu | ≤ 0,5 s (0,0 s) | brána |
| plané „sestřihy“ u věrných | ≤ 2 % (0/12) | brána |
| cizí: `found: false` | ≥ 98 % (2/2 textem) | brána |
| sestřihy téhož řečníka poznány | měř (R7b: 2/2, ale různí řečníci) | měř |
| krátké, zrychlené, s ruchem: nalezeno | měř po skupinách; zrychlení je známá slabina korelace obálek | měř |
| doba na klip: textová cesta / hledání bez textu | měř (R7b 1,9 s proti 31 oknům) | měř |

**Výstupy:** `recon/uc35_clip.json`, `report/UC35.md`.
**Hotovo:** tabulka po skupinách a úpravách, brány splněné, popsaná omezení (co archiv nepokrývá, které úpravy hledání rozbijí).

---

## 11. UC39 — detektory syntetického hlasu na pravé řeči

**Cíl.** Zjistit na velkém vzorku pravé české řeči, jak často by detektory křivě označily pravou nahrávku, a dát Pravdoměru práh a kalibraci. Styčná plocha S4.

**Výchozí stav.** R7c: 600 úseků ze tří dnů, W2V2-AASIST 73 %, XLSR-SLS 14–20 %. Pravdoměr plánuje XLSR-SLS jako primární.

### 11.1 Postup (`ml/detector_cal`)

1. **Pravá řeč:** 10 800 úseků z A0 (30 h, 2013–2023). Každý ve čtyřech podobách: původní (dekódované MP3 128), AAC 128, Opus 24, pásmo 8 kHz. Vstup detektoru jako v kartě: prvních 64 600 vzorků při 16 kHz.
2. **Detektory:** `SpeechAntiSpoofingBenchmarks/W2V2-AASIST` a `…/XLSR-SLS` (MIT, ONNX na L40S).
3. **Shoda ONNX a PyTorch:** na 600 úsecích musí být rozdíl skóre pod 0,01 (brána). Na SPARKu ONNX nepoběží, prahy se přenášejí na verzi `.pth`.
4. **Podvržená řeč – jen veřejné sady s použitelnou licencí** (H§15/8): ASVspoof 2019 LA eval (ODC-By, angličtina) a In-the-Wild (cc-by-sa-4.0, angličtina, 37,9 h). Dostupnost a licence ověř před stažením (U13). Podvržené úseky prožeň stejným řetězem kodeků jako pravé. **MLAAD (čeština) jen po rozhodnutí E4.** Vlastní syntéza jen po E5. Hlasy poslanců nikdy.
5. **Rozbory pravé řeči:** FPR při výchozím prahu po letech a podobách; rozdělení FPR po řečnících s aspoň 20 úseky (jen kvantily, bez jmen); souhrnně podle pohlaví z `osoby.pohlavi`; vztah k odhadu odstupu signálu od šumu.
6. **Práh a kalibrace K1:** práh pro FPR ≤ 1 % a ≤ 0,1 % na pravé parlamentní řeči a TPR na veřejných sadách při těchto prazích; logistická kalibrace skóre na polovině dat (dělení po řečnících a dnech), spolehlivost (ECE) na druhé polovině.

### 11.2 Metriky a hotovo

| Metrika | Cíl | Druh |
|---|---|---|
| kontrola postupu: 600 úseků mikrotestu R7c (seed 32, zvuk v `raw/audio_sample/`, výběr podle `ml/detector_fp/run.py`) novým kódem | FPR do ± 1 bodu od R7c: 73,2 % a 14,3 % (MP3), 73,5 % a 19,7 % (AAC) | brána |
| roky 2018 a 2023 proti R7c (W2V2-AASIST 68 % a 78 %, XLSR-SLS 17 % a 11 %) | měř; R7c je ze tří dnů, rozdíl do ~10 bodů není chyba | měř |
| shoda ONNX a PyTorch | rozdíl < 0,01 | brána |
| FPR po letech a podobách, oba detektory | měř | měř |
| práh pro FPR ≤ 1 % a TPR při něm | měř | měř |
| ECE po kalibraci | měř | měř |

**Výstupy:** `recon/detector_calibration.json` (prahy, koeficienty kalibrace, tabulky), `report/UC39.md`.
**Hotovo:** tabulka prahů pro oba detektory a čtyři podoby zvuku, výslovně řečeno, co čísla neříkají (česká podvržená řeč nebyla měřena, pokud E4 a E5 zůstanou „ne“).

Doladění detektoru (UC39-FT) se nedělá: bez české třídy podvržené řeči není na čem a s MLAAD by výsledný model nesl nekomerční licenci (E4).

---

## 12. UC37 — tisky: vyřazeno

Plné texty tisků jsou jen za `/sqw/text/orig2.sqw`, které robots.txt zakazuje. Ve vzorku 15 tisků bylo 166 dokumentů (PDF 91, DOC 27, DOCX 18, XLSX 13, XLS 3); počet stran ani podíl skenů se nepodařilo zjistit (H§9). Olin o svolení Kancelář PS zatím nežádá (H§15/10). Bez textů není co shrnovat ani na čem dolaďovat. Přehled změn z tabulky `hist` dělá plán 1 (§13.4). Kdyby svolení přišlo, je to nový plán; modely pro OCR na stroji jsou (H K.2).

---

## 13. GPU a čas

| # | Úloha | Profil | Odhad | Výplň |
|---|---|---|---|---|
| J1 | `psp-uc33-bench` (4 modely × 43 h zvuku) | off | 4 h | ne, po modelech |
| J2 | `psp-uc33-ft-pilot` | off | 30 min | ne |
| J3 | `psp-uc33-ft` | off | ≤ 36 h | ano |
| J4 | `psp-uc39-cal` | off | 2–3 h | ne |
| J5 | `psp-uc35-clip` | off | 1,5 h | ne |
| J6 | `psp-uc36-extract-<obd>` (4×) | L | 4–5 h celkem | ano |
| J7 | `psp-uc36-judge-old` | A | 1 h | ne |
| J8 | `psp-uc34-queries` | L | 30 min | ne |
| J9 | `psp-uc34-embed-base` + negativy | off | 1,5 h | ne |
| J10 | `psp-uc34-ft` | off | 3 h | ano |
| J11 | `psp-uc34-embed-final` | off | 1 h | ne |
| J12 | `psp-uc36-distill` (2 žáci) | off | 4 h | ano |
| J13 | `psp-uc38-bench` (8 modelů × 3 režimy) | podle modelu | 5 h | ne, po modelech |
| J14 | `psp-uc38-lora` (P3) | off | 3 h | ano |

Dohromady řádově **60–70 hodin GPU**, z toho polovina je J3. Odhady jsou z mikrotestů a z `MODEL_NOTES.md`, ne z měření těchto úloh; po každé úloze zapiš skutečnost.

Příklad tréninkové úlohy:

```json
{"name": "psp-uc33-ft", "kind": "cmd", "profile": "off", "est_min": 2160, "filler": true,
 "cmd": "cd <repo> && bin/psp-linux gpulog --label uc33_ft -- /cold/venvs/asr-ft/bin/python -I ml/asr_ft/train.py --config ml/asr_ft/config.json --resume"}
```

---

## 14. Sub-sessions

Vlákno Directora `l40s-psp`. Jedna session = jedna větev = jedno PR. Testy se ve vlně píšou, spouštějí se jednou po vlně.

| # | Session | Obsah | Závisí na |
|---|---|---|---|
| 1 | `uc-audio-pass` | §5.1, §5.2 | – |
| 2 | `uc33-asr` | §6 | 1 (sada L); srovnání na P a F může začít hned |
| 3 | `uc39-detectors` | §11 | 1 |
| 4 | `uc-history` | §5.3 | plán 1 `psp-base` |
| 5 | `uc35-clip` | §10 | 1, 4, plán 1 `psp-index` |
| 6 | `uc36-deep` | §8 | 4, plán 1 `psp-llm`, `psp-align` |
| 7 | `uc34-emb` | §7 | 4, plán 1 `psp-index`, `psp-llm` |
| 8 | `uc38-bench` | §9 | plán 1 `psp-qa` |
| 9 | `uc-report` | §16 | všechny |

Sessions 1–3 běží souběžně s plánem 1. Soubory si nepřekážejí: tento plán píše do `ml/`, `models/` (mimo git, jen karty v `docs/models/`), `recon/`, `report/` a v `cmd/psp/` do nových souborů.

---

## 15. Přenos na SPARK a JODU

| Co vzniká | Formát | Kde poběží | Ověření |
|---|---|---|---|
| Whisper doladěný (T1) | safetensors (PyTorch) + CTranslate2 | SPARK, služba `asr` brokeru | jak služba načítá model, zjisti podle U7; pak 100 segmentů sady P přes `sparkctl exec`, WER do 0,3 bodu od L40S. Na SPARKu nic nespouštěj mimo broker. |
| vektory pasáží | float16 + JSON | JODA (služba z plánu 1) | `psp search` hybridně, shoda první desítky s L40S na 50 dotazech |
| embedding model (T2) | sentence-transformers (PyTorch) | SPARK; služba embeddingů zatím v katalogu brokeru není | do té doby lexikální hledání; měření CPU int8 podle U12 |
| klasifikátor postoje (T3) | safetensors + ONNX int8 | JODA na CPU nebo SPARK | U12: projevů/s a paměť na 2 jádrech; shoda štítků ONNX a PyTorch ≥ 99 % |
| LoRA (T4) | adaptér + sloučené váhy | SPARK přes vLLM | jen pokud vznikne; ověřit s Directorem, zda broker umí vlastní model |
| obálky zvuku | `.npy` float16 | kdekoli (numpy) | 20 klipů z testu, stejné výsledky |
| prahy a kalibrace detektorů | JSON | Pravdoměr (PyTorch `.pth`) | brána shody ONNX a PyTorch z §11 |
| dávkový LLM | prompty a verze z plánu 1 | SPARK `qwen36` | řeší plán 1 §17 |

---

## 16. Reporty

- `report/UC33.md`, `UC35.md`, `UC39.md` píše tento plán celé. Do `report/UC34.md`, `UC36.md`, `UC38.md` (zakládá je plán 1) přidává oddíl s plnou historií a doladěním; když soubor neexistuje, založí ho. Formát podle H K.5: nadpis s jedním číslem, jedna věta o nastavení, 3–5 odrážek s čísly (objem, čas, propustnost, vytížení GPU, VRAM, W, kWh, cena na jednotku při ~55 Kč/h, vady), řádek „Další kroky“.
- **Kapitola do `T-MOBILE_L40S_REPORT.md`:** připrav `report/TMOBILE_PSP.md`; do repa `TMobileSandbox` ji přenese jeho session. Co tahle vlna ukazuje:
  1. **Trénink na jedné kartě:** Whisper doladěný na 1 131 h parlamentní řeči, WER před a po, hodiny, kWh, cena.
  2. **Destilace:** velký model označí 20 let projevů, malý se to naučí; kolikrát je rychlejší a o kolik horší.
  3. **Dávková inference:** 340 tisíc projevů, tokeny/s, vytížení, kWh, cena na 1 000 projevů.
  4. **Hledání:** recall před a po doladění embeddingů.
  5. **Zvuk:** hledání klipu ve 4 590 hodinách; plané poplachy detektorů na pravé češtině.
  6. Jedna tabulka: úloha, hodiny GPU, kWh, hlavní číslo. A věta o tom, co pak běží doma na malém stroji.
- **Pro Pravdoměr** připrav `report/PRAVDOMER_EVAL_PSP.md` (do jeho repa zapisuje jeho session): S5 tabulka ASR (WER, RTF, licence) a doporučení modelu; S4 prahy a FPR detektorů; S3 výsledky klipů a formát odpovědi; S6 klasifikátor postoje jako vzor destilace pro teplotu.

---

## 17. Otevřené body

| # | Co chybí | Jak to zjistit | Kdy |
|---|---|---|---|
| U1 | Skutečné počty řádků a hodin ve splitech ParCzech4Speech na HF (karta a prohlížeč se liší), formát a vzorkovací frekvence zvuku, tvar `__key__`, řazení shardů, zda jde ze `vert` a `start/end_token_id` poznat sousední segmenty. | Stáhni `dev`, projdi 1 000 záznamů, zapiš do `recon/pc4s_inspect.json`. | session 2 |
| U2 | Licence ParCzech4Speech: LINDAT CC BY 4.0, odznak na HF cc-by-2.0. | Cituj LINDAT (handle 11234/1-5946), obojí uveď v kartě modelu a nahlas Olinovi. | session 2 |
| U3 | Prahy pro `seg_edit_dist`, `align_edit_dist_max`, `wav2vec_rec_edit_dist`. | Rozdělení na `dev`; pravidlo 95. percentilu z §6.3; 20 vyřazených segmentů si poslechni nebo přečti. | session 2 |
| U4 | Kolik hodin tréninku zbyde po vyřazení testovacích řečníků. | Spočítej z pole `speaker`. | session 2 |
| U5 | Licence FLEURS cs a VoxPopuli cs. | Karty na HF; přimíchej jen CC0 nebo CC BY. | session 2 |
| U6 | Aktuální postup dolaďování Whisperu v transformers a velikost dávky na L40S. | Dokumentace transformers; pilot §6.4. | session 2 |
| U7 | V jakém formátu načítá Whisper služba `asr` na SPARKu. | Dokumentace AiStacku a brokeru, dotaz přes Directora. Na SPARKu nic nespouštěj. | session 2 |
| U8 | Rychlost stahování z LINDAT a případné limity. | Změř na prvním taru; jedno spojení. | session 1 |
| U9 | Markup stenozáznamů 2006ps, 2010ps, 2013ps. | Vzorek 3 schůzí na období (§5.3). | session 4 |
| U10 | Profily `qctl` a porty pro Qwen3.6-35B, Gemmu, Mistral, EuroLLM, Nemotron, Qwen3-8B. | Na VM `~/tmobile-sandbox/50_vllm/switch.sh`, compose soubory, `MODEL_NOTES.md`. Nový profil nezakládej bez Directora. | session 8 |
| U11 | Aktuální API sentence-transformers pro `MatryoshkaLoss`, těžké negativy a prompty u Qwen3-Embedding. | Dokumentace sentence-transformers a karta modelu; nejdřív reprodukuj základní recall. | session 7 |
| U12 | Rychlost a paměť ONNX int8 na 2 jádrech a 4 GB RAM (klasifikátor postoje, dotazový embedding). | Kontejner s limitem CPU a paměti na VM. | sessions 6, 7 |
| U13 | Dostupnost a licence ASVspoof 2019 LA a In-the-Wild; zda MLAAD obsahuje `fake/cs` (karta to neuvádí, průzkum ano). | Stránky sad; u MLAAD jen čtení karty a výpisu souborů, bez stahování. | session 3 |
| U14 | Instalace NeMo pro Canary a Parakeet vedle CUDA 12. | Vlastní venv; po dvou neúspěšných pokusech model vynech a zapiš to. | session 2 |
| U15 | Malý model pro LoRA: licence a nekvantizované váhy (na stroji je jen Qwen3-8B-FP8). | Karta na HF. | session 8 |

---

## 18. Definice hotovo

- [ ] A0: 27 608 obálek, soupis, vzorky; žádný tar AudioPSP nezůstal na disku.
- [ ] UC33: srovnání modelů na P, F, L; T1 doběhl nebo vyčerpal 36 h; brány §6.5; model s kartou; `report/UC33.md`.
- [ ] UC39: `detector_calibration.json`, `report/UC39.md`.
- [ ] H0: období 2006ps–2017ps v databázi s `recon/base_quality_<obd>.json`.
- [ ] UC35: 720 klipů vyhodnoceno, brány §10.3, `report/UC35.md`.
- [ ] UC36: dávka starších období, žák vyučen a změřen, oddíl v `report/UC36.md`.
- [ ] UC34: tabulka hledání, vektory v `index/`, oddíl v `report/UC34.md`.
- [ ] UC38: tabulka modelů ve třech režimech, oddíl v `report/UC38.md`.
- [ ] Každý model má `MODEL_CARD.md` s daty, licencemi a omezeními; nic není zveřejněno bez pokynu.
- [ ] `report/TMOBILE_PSP.md` a `report/PRAVDOMER_EVAL_PSP.md` hotové; tabulka §15 odškrtaná.
- [ ] Otevřené body U1–U15 mají odpověď v `recon/` nebo v PR; `MODEL_NOTES.md` doplněné.
- [ ] V repu nejsou váhy modelů, zvuk, tajemství ani interní adresy.
- [ ] Olin dostal seznam: co je hotové, jaká čísla vyšla, co čeká na E1–E9.

---

## 19. Rozhodnutí pro Olina

| # | Otázka | Výchozí volba, dokud neřekneš jinak |
|---|---|---|
| E1 | Hloubka dat: stenozáznamy od 2006ps a celé AudioPSP 2013–2023? Stahovat i 1993–2002 (jen HTML, ~7 hodin stahování, 1996ps bez řečníků)? | 2006ps–2025ps a celé AudioPSP; 1993–2002 ne |
| E2 | Místo na `/cold`: ParCzech4Speech má 167 GB a celé se nevejde vedle ostatního. Uvolnit místo, nebo trénovat na části? | stáhnout tolik, kolik se vejde při rezervě 40 GB; pod 600 h se ozvu |
| E3 | Pustit si model `moravianai/CzechSpeech` (CC BY-NC) pro vlastní měření? | ne; v tabulce jen čísla autorů s poznámkou |
| E4 | MLAAD pro českou podvrženou řeč: licence CC BY-NC, „jen nekomerční akademický výzkum“, přístup se musí odsouhlasit tvým účtem na HF. | ne; jen ASVspoof a In-the-Wild |
| E5 | Vlastní syntéza pro třídu „syntetická“ (tvůj hlas nebo licencované TTS hlasy); H§15/8 je nerozhodnuto. | ne |
| E6 | Zveřejnění modelů a sad na Hugging Face (H§15/3 „vše veřejné“): kdy a pod jakými jmény. | karty připravit, zveřejnit až na pokyn |
| E7 | Sada skutečných dotazů pro hledání (50 otázek od tebe) vedle vygenerovaných. | bez ní; vygenerované dotazy a test podle názvů tisků |
| E8 | Zapojit destilovaný klasifikátor postoje do denního provozu místo LLM. | ne, dokud není změřen proti zlatému vzorku |
| E9 | Strop 36 hodin GPU na doladění Whisperu. | ano |

# PspData — průzkum otevřených dat Poslanecké sněmovny a Senátu

Pracovní název (název a veřejnost repa rozhodne Olin). Repo obsahuje nástroj `psp` (Go) a ML mikrotesty
(Python), kterými vznikl `PSP_RECON_HANDOFF.md` – část A plánu `09-PSP_PLAN.md` (UC26–UC32).

## Co je kde

| Cesta | Obsah |
|---|---|
| `cmd/psp/` | jedna binárka, podpříkazy níže |
| `internal/fetch` | slušný HTTP klient: UA `PspData-recon/0.1 (+https://olin.now)`, 1 požadavek/s, jedno spojení, 3 pokusy, podmíněné GET, `<soubor>.headers.json`, rozpočet 5 GB / audio 1 GB, stop po 2× 429/503 |
| `internal/unl` | dekodér UNL (cp1250, `\|`, escape `\`) |
| `internal/schema` | tabulka datových sad a popisy tabulek z hp.sqw?k=13xx |
| `internal/steno` | parser části stenozáznamu → projevy |
| `internal/htmlx` | HTML pomůcky (kódování, odkazy, tabulky, Markdown) |
| `ml/` | R7a `asr_baseline`, R7b `clipmatch`, R7c `detector_fp`, `tokens` (počet tokenů) |
| `recon/` | kopie výsledků (`recon/*.json`, `log.md`) z datového adresáře |
| `PSP_RECON_HANDOFF.md` | výstup průzkumu pro Fable |

Data leží mimo repo v `$PSP_DATA` (na L40S VM `/cold/datasets/psp`): `raw/`, `recon/`, `psp.sqlite`.

## Jak průzkum zopakovat

Build (na Macu i na VM):

```
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/psp-linux ./cmd/psp
```

Pořadí kroků (každý je idempotentní, zapisuje jen pod `$PSP_DATA`, řádek do `recon/log.md`):

```
psp robots                     # R0  robots.txt → recon/robots.json
psp page 'https://www.psp.cz/sqw/hp.sqw?k=1300' --follow   # R1 stránka + popisné podstránky
psp schema                     # R1  recon/datasets.json, recon/schema.json
psp zips && psp load           # R2  ZIPy, inventura, psp.sqlite
psp links && psp counts        # R3  integrita, pokrytí, objemy, typy otázek
psp steno sample && psp steno sizes   # R4 vzorek schůzí, parser, velikosti ZIPů
psp audio calendars && psp audio days && psp audio lindat && psp audio sample && psp audio probe   # R5
psp tisky                      # R6
ml/run_microtests.sh           # R7a–c, jen jako qctl job na L40S
psp heads                      # R2 konec: Last-Modified ZIPů
psp handoff                    # R9 číselné tabulky → recon/handoff_tables.md
```

R0b (Pravdoměr) a R8 (existující korpusy) jsou ruční rešerše; výsledek je v `recon/pravdomat.json` a `recon/corpora.json`.

Python: `uv venv` + `uv pip install faster-whisper jiwer soundfile numpy torch==2.8.0 torchaudio==2.8.0 transformers onnxruntime-gpu`, spouštět `python -I`.

## Pravidla

- psp.cz `robots.txt` zakazuje `/*.mp3$`, `/sqw/text/orig2.sqw` (dokumenty tisků), `/doc/`, `/sqw/hlasy.sqw` aj. Nástroj je nestahuje; audio vzorek je z AudioPSP 24.01 (CC0, LINDAT).
- Licence dat PSP: „Data jsou poskytována bezplatně, využití dat je podmíněno uvedením zdroje dat a případně datem zpracování dat.“
- Osobní sloupce (datum narození, adresy, e-maily, telefony) se v reportech jen jmenují.

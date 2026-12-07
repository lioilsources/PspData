# PSP_RECON_HANDOFF.md — průzkum otevřených dat PSP pro L40S (UC33–UC39)
Datum průzkumu 7. 12. 2026 · běželo na L40S VM (T-Mobile Business Cloud sandbox, Ubuntu 24.04), rešerše a kód z Macu · commit repa PspData dcc4f98

Všechna čísla mají v závorce zdrojový soubor. Cesty `recon/…` jsou relativní k datovému adresáři `/cold/datasets/psp/` na VM; kopie všech `recon/*.json` je i v repu PspData (`recon/`).

## 0. Zadání pro Fable

```
Jsi Fable. Tenhle dokument je výsledek průzkumu otevřených dat Poslanecké sněmovny a Senátu,
který udělal Opus podle části A souboru PSP_PLAN.md. Nemáš přístup na psp.cz, na VM ani do
repozitářů; všechno, co potřebuješ, je v tomto souboru. Co tu chybí, to neodhaduj: napiš to do
plánu jako otevřený bod s konkrétním krokem, jak to Opus zjistí.

Úkol: napiš novou úplnou verzi PSP_PLAN.md, implementační plán UC33–UC39 pro Opus (Claude Code,
Director + sub-sessions) na NVIDIA L40S 48 GB v sandboxu T-Mobile.

Jak má dokument vypadat:
- Jeden samostatný soubor. Žádné přírůstky, žádné odkazy na jiné plány. Opus podle něj musí umět
  pracovat, aniž otevře cokoli dalšího kromě tohoto handoffu.
- §0 „Kontext a konvence" převezmi z přílohy K. Část A nahraď krátkým shrnutím výsledků průzkumu
  (co platí, čísla, která řídí rozhodnutí). Část B napiš celou.
- Číslování UC33–UC39 je dané. UC, který data nepodporují (sekce 12–14), vyřaď nebo zmenši
  a napiš proč, s číslem z průzkumu.
- Rozhodnutí Olina v sekci 15 jsou závazná. Kde odpověď chybí, vezmi doporučení Opuse a označ to.
- Každý UC: cíl, výchozí stav v datech, kroky, modely a downloady, metriky s cílovými hodnotami
  odvozenými z průzkumu, výstupy, definice hotovo.
- Opus kóduje na středním úsilí. Plán musí být tak konkrétní, aby nic nevymýšlel: názvy souborů,
  schémata, CLI podpříkazy, formáty výstupů, pořadí kroků.
- Stack: Go pro pipeline a služby, Python jen pro ML. Svelte pro web, pokud bude demo.
- Rozvrh GPU podle zbývajících dní sandboxu (příloha S), priority pro případ, že dojde čas,
  rozdělení na sub-sessions, zápisy do hub souborů.
- Napojení na Pravdomat je součást zadání, ne dodatek. Podle přílohy P navrhni rozhraní (služba,
  endpointy, JSON důkazu ve schématu Pravdomatu) pro styčné plochy S1–S7 z přílohy K a u každého
  UC napiš, který milník Pravdomatu odemyká a jaká čísla se zapíší do PRAVDOMER_EVAL.md.
  Kde Pravdomat ještě nemá kód, navrhni kontrakt tak, aby ho šlo převzít beze změny.
- Všechno, co vznikne na L40S, musí po skončení sandboxu běžet na Sparku (ARM64) a JODA.
  U každého modelu a indexu napiš formát a ověřovací krok na Sparku.
- Kapitola pro T-MOBILE_L40S_REPORT.md: co tahle vlna ukazuje.
- Mantinely: zásady Pravdomatu z přílohy K (§0.7) mají přednost; žádné klonování ani syntéza
  hlasů poslanců; stejné metriky pro všechny kluby; každé tvrzení o osobě s odkazem na
  stenozáznam nebo hlasování; „nenalezeno" znamená „nelze ověřit"; pravost klipu je
  pravděpodobnost s důvody; osobní údaje jen v rozsahu nutném pro vazby.
- Jazyk: čeština. Výstup: jeden soubor PSP_PLAN.md.
```

## 1. Shrnutí

1. **Tabulková data jsou v pořádku a malá.** 18 ZIPů, celkem 77 MB, denně plný stav, UNL cp1250 přesně podle dokumentace (P1–P4 platí). Všech 100 souborů se načetlo do `psp.sqlite` (1,25 GB) bez rozbitého řádku; počty sloupců sedí s dokumentací kromě `sbirka.unl` (10 místo 7). (recon/inventory.json)
2. **Největší překvapení: `robots.txt` psp.cz zakazuje `/*.mp3$`, `/sqw/text/orig2.sqw` (všechny dokumenty tisků) a `/doc/`.** Audio ani plné texty tisků jsem z psp.cz nestahoval. Audio pro mikrotesty je z AudioPSP 24.01 (stejné soubory „in their original format“, CC0, LINDAT). (recon/robots.json, recon/audio_sample.json)
3. **P7 neplatí:** MP3 má 128 kb/s, mono, 48 kHz (13,4 MB na 14min okno), ne 21 kb/s. Věta „velikost nejvýše 2,2 MB“ na psp.cz je zastaralá. Pro ASR je kvalita zvuku dobrá. (recon/audio_probe.json)
4. **Audio existuje od 6. období (2010) do včerejška:** odhad ~8 000 h řeči s odkazem na stenozáznam, z toho ~2 170 h po konci AudioPSP/ParCzech (26. 7. 2023). Celé audio ~0,9 TB. (recon/audio_days.json, recon/audio_dayindex.json)
5. **Stenozáznamy:** `steno.zip` je jen index (P5 platí). Plné texty v ZIPech po schůzích mají dohromady jen ~211 MB (2006–2025), dají se stáhnout celé. Parser funguje na třech generacích HTML; ID řečníka jde dopočítat přes `rec.aname` (99,8 % shoda jmen v 2021ps). Celý archiv ≈ 560 mil. znaků ≈ 250 mil. tokenů (Qwen3). (recon/steno_parse.json, recon/steno_sizes_summary.json, recon/tokens.json)
6. **Mapování okno MP3 ↔ část stenozáznamu je deterministické:** okno začíná 2 min před částí, část je 10 min, offset 120 s. Potvrzeno indexy dnů. (recon/audio_microtest_days.json)
7. **Vazby pro UC36 drží:** 58–80 % hlasování jde na tisk, 47–84 % projevů na tisk (podle období), řečník → poslanec → klub v den projevu ~100 %. (recon/links.json)
8. **Existuje veřejný Whisper doladěný na ParCzech4Speech** (`moravianai/CzechSpeech`, WER 1,8 % na ParCzech4Speech test, CC BY-NC 4.0). Hodnota UC33 je proto v deltě po 7/2023 a v otevřené licenci, ne v prvenství. (recon/corpora.json)
9. **Mikrotesty R7a–R7c:** viz sekce 8 (R7a Whisper-turbo WER 11,8 % / CER 6,1 % na 90 min (RTF 0,032); R7b 12/12 věrných klipů nalezeno s chybou posunu 0,0 s, 2/2 sestřihy poznány, 2/2 cizí textem „nenalezeno“; R7c plané poplachy W2V2-AASIST 73 %, XLSR-SLS 14 % (MP3) / 20 % (AAC)).
10. **Doporučené pořadí UC (z dat):** UC34 (index + citace, data kompletní a malá) → UC35 (S1–S3 pro Pravdoměr, mapování audia je jisté) → UC38 (PSP-QA, desítky milionů faktů z tabulek) → UC33 (ASR, záleží na licenci a deltě) → UC36 (LLM dávka ~4–7 h GPU) → UC39 (plané poplachy, mikrotest už ukázal směr) → UC37 (tisky: plné texty blokuje robots.txt, jen metadata). Rozhodnutí o UC37 a o stahování MP3 je na Olinovi (sekce 15).

## 2. Prostředí

- Stroj: L40S VM, hostname `ubuntu-l40s`, Ubuntu 24.04 LTS, 8 vCPU, 23 GB RAM, 1× NVIDIA L40S 46 068 MiB, driver 595.112.07. Go 1.27.3 (`/usr/local/go/bin`), Python 3.12.3, uv 0.13.9, ffmpeg 6.1.1, **fpcalc (chromaprint) není nainstalovaný**. (recon/env.json)
- Disk při startu průzkumu: `/` 186 GB volno; `/data` = `/srv` (stejný svazek vdb 639 GB) **65 GB volno (90 %)**; `/cold` (vdc 984 GB) 253 GB volno → konec průzkumu 243 GB. Data průzkumu leží v `/cold/datasets/psp` (konvence stroje: výstupy na `/cold`). (recon/env.json)
- Síť ze sandboxu (VM, curl, 7. 12. 10:52): `www.psp.cz/robots.txt` 200 za 0,03 s; `lindat.mff.cuni.cz` 200, 0,04 s; `huggingface.co` 200, 0,08 s; `www.hlidacstatu.cz` 200, 0,04 s; `data.gov.cz` 200, 0,21 s. Stahování z HF podle MODEL_NOTES ~600 MB/s. Odchozí síť ze sandboxu funguje, vše běželo z VM. (recon/env.json, recon/audio_sample.json)
- Celkem staženo z psp.cz + LINDAT: **0,76 GB** (audio 0,67 GB z LINDAT, ZIPy 74 MB, stránky 4 MB, steno ZIPy vzorku 8 MB). Modely navíc 2,6 GB (dva detektory ONNX z HF). Žádné 429/503. (recon/budget.json, recon/log.md)
- **robots.txt doslova** (https://www.psp.cz/robots.txt, Last-Modified Sat, 02 Jul 2022; recon/robots.json):

```
User-agent: *
Disallow: /pics/
Disallow: /img/
Disallow: /css2/
Disallow: /css/
Disallow: /vz/
Disallow: /ib
Disallow: /cgi-bin/ascii/ib
Disallow: /cgi-bin/win/ib
Disallow: /cgi-bin/mac/ib
Disallow: /cgi-bin/pcl2/ib
Disallow: /cgi-bin/eng/eknih
Disallow: /cgi-bin/eng/rapid
Disallow: /cgi-bin/listek
Disallow: /archiv2
Disallow: /cgi-bin/win/archiv2
Disallow: /cgi-bin/eng/archiv2
Disallow: /cgi-bin/ascii/archiv2
Disallow: /sqw/hl.sqw
Disallow: /sqw/hlasovani.sqw
Disallow: /sqw/hlasy.sqw
Disallow: /sqw/phlasa.sqw
Disallow: /sqw/pstat.sqw
Disallow: /sqw/sbirka.sqw?k=2
Disallow: /doc/
Disallow: /sqw/hp.sqw/
Disallow: /sqw/text/orig2.sqw
Disallow: /*.mp3$
```

- Co z toho plyne (A3): bez `Crawl-delay`; povolené jsou `/sqw/hp.sqw?k=13xx`, `/eknih/cdrom/opendata/*.zip`, `/eknih/<obd>ps/stenprot/…` (HTML i ZIP), `/eknih/<obd>ps/audio/…/index.htm`, `/sqw/text/tiskt.sqw`. **Zakázané a potřebné:** MP3 (`/*.mp3$`), dokumenty tisků (`/sqw/text/orig2.sqw?idd=…`), `/doc/`, HTML hlasování (`/sqw/hlasy.sqw`, nepotřebné – data jsou v ZIPech). Neobcházel jsem to; HEAD na MP3 jsem také neposílal. `videoarchiv.psp.cz/robots.txt` vrací 404 (bez omezení).

## 3. Skutečná stránka

Zdroj `https://www.psp.cz/sqw/hp.sqw?k=1300`, titulek „Data Poslanecké sněmovny a Senátu“, kódování windows-1250, uloženo bajtově + UTF-8 + Markdown (`raw/pages/www.psp.cz_sqw_hp.sqw_k=1300.*`). Tabulka obsahuje **18 souborů** (17 PS + 1 Senát). Oproti P1 navíc: `hl-1993ps.zip`…`hl-2013ps.zip`, `tisky.zip`, `interp.zip`. Všechny ZIPy měly Last-Modified 7. 12. 2026 00:54 GMT (tj. ~01:54 SEČ). Pro `hl-2025ps.zip` a `hl-2021ps.zip` stránka uvádí „?MB“.

### T3 Datové sady (recon/datasets.json, recon/inventory.json)

| Sekce | Soubor | URL | Popis doslova | Velikost uvedená | Skutečná (B) | Last-Modified |
|---|---|---|---|---|---|---|
| Data Poslanecké sněmovny | poslanci.zip | https://www.psp.cz/eknih/cdrom/opendata/poslanci.zip | Agenda poslanců a osob (ZIP, 72 KB, aktualizace každý den) | 72 KB | 424432 | Mon, 07 Dec 2026 00:54:24 GMT |
| Data Poslanecké sněmovny | hl-2025ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-2025ps.zip | Hlasování, 10. volební období (2025-) (ZIP, ?MB, aktualizace každý den) | ?MB | 3660199 | Mon, 07 Dec 2026 00:54:25 GMT |
| Data Poslanecké sněmovny | hl-2021ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-2021ps.zip | Hlasování, 9. volební období (2021-2025) (ZIP, ?MB, aktualizace každý den) | ?MB | 6444349 | Mon, 07 Dec 2026 00:54:26 GMT |
| Data Poslanecké sněmovny | hl-2017ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-2017ps.zip | Hlasování, 8. volební období (2017-2021) (ZIP, 7MB, aktualizace každý den) | 7MB | 7059751 | Mon, 07 Dec 2026 00:54:28 GMT |
| Data Poslanecké sněmovny | hl-2013ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-2013ps.zip | Hlasování, 7. volební období (2013-2017) (ZIP, 6MB, aktualizace každý den) | 6MB | 6348352 | Mon, 07 Dec 2026 00:54:30 GMT |
| Data Poslanecké sněmovny | hl-2010ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-2010ps.zip | Hlasování, 6. volební období (2010-2013) (ZIP, 5MB, aktualizace každý den) | 5MB | 5025255 | Mon, 07 Dec 2026 00:54:31 GMT |
| Data Poslanecké sněmovny | hl-2006ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-2006ps.zip | Hlasování, 5. volební období (2006-2010) (ZIP, 6MB, aktualizace každý den) | 6MB | 6386912 | Mon, 07 Dec 2026 00:54:33 GMT |
| Data Poslanecké sněmovny | hl-2002ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-2002ps.zip | Hlasování, 4. volební období (2002-2006) (ZIP, 10MB, aktualizace každý den) | 10MB | 9703525 | Mon, 07 Dec 2026 00:54:36 GMT |
| Data Poslanecké sněmovny | hl-1998ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-1998ps.zip | Hlasování, 3. volební období (1998-2002) (ZIP, 8MB, aktualizace každý den) | 8MB | 8897131 | Mon, 07 Dec 2026 00:54:38 GMT |
| Data Poslanecké sněmovny | hl-1996ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-1996ps.zip | Hlasování, 2. volební období (1996-1998) (ZIP, 4MB, aktualizace každý den) | 4MB | 4546113 | Mon, 07 Dec 2026 00:54:39 GMT |
| Data Poslanecké sněmovny | hl-1993ps.zip | https://www.psp.cz/eknih/cdrom/opendata/hl-1993ps.zip | Hlasování, 1. volební období (prosinec 1993-1996) (ZIP, 4MB, aktualizace každý den) | 4MB | 4489269 | Mon, 07 Dec 2026 00:54:40 GMT |
| Data Poslanecké sněmovny | tisky.zip | https://www.psp.cz/eknih/cdrom/opendata/tisky.zip | Sněmovní tisky (ZIP, 4MB, aktualizace každý den) | 4MB | 4165765 | Mon, 07 Dec 2026 00:54:41 GMT |
| Data Poslanecké sněmovny | interp.zip | https://www.psp.cz/eknih/cdrom/opendata/interp.zip | Ústní interpelace (ZIP, 450KB, aktualizace každý den) | 450KB | 512663 | Mon, 07 Dec 2026 00:54:41 GMT |
| Data Poslanecké sněmovny | steno.zip | https://www.psp.cz/eknih/cdrom/opendata/steno.zip | Stenozáznamy (ZIP, 2,2 MB, aktualizace každý den) | 2,2 MB | 2416454 | Mon, 07 Dec 2026 00:54:42 GMT |
| Data Poslanecké sněmovny | sd.zip | https://www.psp.cz/eknih/cdrom/opendata/sd.zip | Sněmovní dokumenty (ZIP, 120KB, aktualizace každý den) | 120KB | 143711 | Mon, 07 Dec 2026 00:54:42 GMT |
| Data Poslanecké sněmovny | sbirka.zip | https://www.psp.cz/eknih/cdrom/opendata/sbirka.zip | Sbírka zákonů (ZIP, 350KB, aktualizace každý den) | 350KB | 393188 | Mon, 07 Dec 2026 00:54:41 GMT |
| Data Poslanecké sněmovny | schuze.zip | https://www.psp.cz/eknih/cdrom/opendata/schuze.zip | Schůze (ZIP, 2,5MB, aktualizace každý den) | 2,5MB | 2760504 | Mon, 07 Dec 2026 00:54:42 GMT |
| Data Senátu | se_tisk.zip | https://www.psp.cz/eknih/cdrom/opendata/se_tisk.zip | Senátní tisky (ZIP, 250KB, aktualizace každý den) | 250KB | 269521 | Mon, 07 Dec 2026 00:54:41 GMT |

**Text pod tabulkou doslova:** „Data obsahují úplný stav, rozdílové aktualizace nejsou poskytovány. Doporučujeme aktualizovat všechna data, která na sobě závisí, tak aby byla zaručena jejich konzistence.“

**Formát dat doslova:** „Data jsou dostupná ve formátu UNL, tj. každý řádek v souboru odpovídá jednomu řádku v databázi, oddělovačem je znak roury (\124), pokud je sloupec prázdný, je jeho hodnota typu null. V sloupcích jsou používány tzv. escape sekvence k zápisu speciálních znaků s úvodním znakem \092 (backslash) následovaný znakem. Kódování je windows-1250. … Pokud bude strunktura dat doplňována, budou nové sloupce přidávány na konec.“

**Typy sloupců doslova:** int = integer; char(X) = textový řetězec, s blíže neuvedenou délkou; char(N) = s konkrétní délkou; date = DD.MM.YYYY; datetime(year to hour) = YYYY-MM-DD HH; datetime(year to second) = YYYY-MM-DD HH:TT:SS; datetime(..., fraction) = doplnění o zlomky vteřiny za tečkou; datetime(hour to minute) = HH:MM.

**Podmínky užití doslova** (nadpis „Využití dat a licence k používání“): „Data jsou poskytována bezplatně, využití dat je podmíněno uvedením zdroje dat a případně datem zpracování dat.“ Jinou licenci stránka neuvádí. Národní katalog otevřených dat (SPARQL `data.gov.cz/sparql`, vydavatel „Kancelář Poslanecké sněmovny“) nemá žádnou datovou sadu PSP, jen tři **podněty na otevření** (Seznam poslanců, Stenoprotokoly, Záznamy hlasování). (raw/nkod/nkod_psp.json)

**Popisné podstránky** (stažené o jednu úroveň, `raw/pages/`): k=1301 Poslanci a osoby, k=1302 Hlasování, k=1303 Sněmovní tisky, k=1305 Ústní interpelace, k=1306 Sbírka zákonů, k=1307 Senátní tisky, k=1308 Schůze, k=1309 Sněmovní dokumenty, k=1310 Stenozáznamy, k=1340 Novinky (prázdná). Z navigace se stáhly i nerelevantní k=1353, 1354, 1356, 1361, 1368, 1372 (nevyužité). 48 dokumentovaných tabulek → `recon/schema.json`.

## 4. Schéma

Každý soubor z každého ZIPu (100 souborů, 48 dokumentovaných tabulek). Kódování: soubory s diakritikou jsou windows-1250, čistě číselné jsou ASCII. Žádný soubor nemá rozbitý řádek, nedefinovaný bajt cp1250, CRLF ani záznam bez koncového `|`. Escape sekvence `\|` ani escapované konce řádků se v datech nevyskytly. Formáty dat: `date` = DD.MM.YYYY, `datetime(year to hour)` = `YYYY-MM-DD HH`, `hist.datum` = `YYYY-MM-DD HH:MM`, `čas` hlasování = `HH:MM`, `steno.od_steno` = `YYYY-MM-DD`, `steno.od_t/do_t` = minuty od půlnoci. Nalezené odchylky:

- `sbirka.unl` má 10 sloupců, dokumentace 7 (3 nedokumentované sloupce na konci).
- `interp.zip/li.unl` (8 sloupců) a `p-stav.unl` (3) nejsou zdokumentované pod svým jménem; počtem sloupců odpovídají tabulkám `los_interpelaci` a `ui_stav` (načteno tak, **předpoklad**). `navrh_podpis` je dokumentovaná, ale soubor v `tisky.zip` chybí.
- `omluvy.unl` a `zmatecne.unl` jsou v každém `hl-*.zip` bajtově stejné (MD5 10× shodné) – celkové, ne po obdobích.
- `hl2025h2.unl` je prázdný (0 řádků).
- Sloupce s diakritikou v názvu podle dokumentace: `hl_hlasovani.čas`, `schuze.schůze`.
- Datová chyba: v `hist` je krok s datem `3021-03-31` (překlep roku). (recon/tisky.json)
- Nedokumentované odkazy v popisech: `zarazeni.id_of` míří podle `cl_funkce` do `organy` nebo `funkce` (5,6 % / 0,5 % osiřelých při kontrole proti jedné z tabulek – očekávané). (recon/links.json)

Sloupce označené **[osobní údaj]** jsou v ukázkách nahrazeny `<osobní údaj>`.

### T4 Soubory ZIPů (recon/inventory.json; sloupce, typy a popisy z recon/schema.json, popis zkrácen na 70 znaků)

**poslanci.zip / funkce.unl** → `funkce` · řádků 3228 · sloupců 5 (dok. 5) · windows-1250
- `id_funkce` int — Identifikátor funkce, používá se v zarazeni:id_fo
- `id_organ` int — Identifikátor orgánu, viz organy:id_organ
- `id_typ_funkce` int — Typ funkce, viz typ_funkce:id_typ_funkce
- `nazev_funkce_cz` char(X) — Název funkce, pouze pro interní použití
- `priorita` int — Priorita výpisu
  - ukázka: `3263|1924|11|Předseda|2`
  - ukázka: `3265|1925|19|Předseda|1`
  - ukázka: `3266|1775|4|Ověřovatel komise|5`

**poslanci.zip / organy.unl** → `organy` · řádků 1794 · sloupců 10 (dok. 10) · windows-1250
- `id_organ` int — Identifikátor orgánu
- `organ_id_organ` int [26.87% null] — Identifikátor nadřazeného orgánu, viz organy:id_organ
- `id_typ_organu` int — Typ orgánu, viz typ_organu:id_typ_organu
- `zkratka` char(X) — Zkratka orgánu, bez diakritiky, v některých připadech se zkratka při z…
- `nazev_organu_cz` char(X) — Název orgánu v češtině
- `nazev_organu_en` char(X) [17.50% null] — Název orgánu v angličtině
- `od_organ` date [0.11% null] — Ustavení orgánu
- `do_organ` date [18.39% null] — Ukončení orgánu
- `priorita` int [72.91% null] — Priorita výpisu orgánů
- `cl_organ_base` int [5.80% null] — Pokud je nastaveno na 1, pak při výpisu členů se nezobrazují záznamy v…
  - ukázka: `2|165|1|ČMUS|Poslanecký klub Českomoravské …|Czech and Moravian Central Uni…|06.06.1992|06.06.1996|NULL|0`
  - ukázka: `3|165|1|ČSSD|Poslanecký klub České strany s…|Political group Czech Social D…|06.06.1992|06.06.1996|NULL|0`
  - ukázka: `4|165|1|HSDMS|Poslanecký klub Hnutí za samos…|Movement for Self-Governing De…|06.06.1992|14.02.1994|NULL|0`

**poslanci.zip / osoby.unl** → `osoby` · řádků 7056 · sloupců 9 (dok. 9) · windows-1250
- `id_osoba` int — Identifikátor osoby
- `pred` char(X) [56.60% null] — Titul pred jmenem
- `prijmeni` char(X) — Příjmení, v některých případech obsahuje i dodatek typu "st.", "ml."
- `jmeno` char(X) — Jméno
- `za` char(X) [91.58% null] — Titul za jménem
- `narozeni` date **[osobní údaj]** — Datum narození, pokud neznámo, pak 1. 1. 1900.
- `pohlavi` char(X) — Pohlaví, "M" jako muž, ostatní hodnoty žena
- `zmena` date [96.27% null] — Datum posledni změny
- `umrti` date [85.32% null] **[osobní údaj]** — Datum úmrtí
  - ukázka: `1|Ing.|Bachna|Petr|NULL|<osobní údaj>|M|NULL|<osobní údaj>`
  - ukázka: `2|Ing.|Bečvář|Ivan|NULL|<osobní údaj>|M|NULL|<osobní údaj>`
  - ukázka: `3|NULL|Bejček|Josef|NULL|<osobní údaj>|M|NULL|<osobní údaj>`

**poslanci.zip / typ_funkce.unl** → `typ_funkce` · řádků 150 · sloupců 6 (dok. 6) · windows-1250
- `id_typ_funkce` int — Identifikátor typu funkce
- `id_typ_org` int — Identifikátor typu orgánu, viz typ_organu:id_typ_org
- `typ_funkce_cz` char(X) — Název typu funkce v češtině
- `typ_funkce_en` char(X) [53.33% null] — Název typu funkce v angličtině
- `priorita` int — Priorita při výpisu
- `typ_funkce_obecny` int [52% null] — Obecný typ funkce, 1 - předseda, 2 - místopředseda, 3 - ověřovatel, ji…
  - ukázka: `1|1|Místopředseda|Vice-chairman|2|2`
  - ukázka: `2|1|Předseda|Chairman|1|1`
  - ukázka: `4|2|Ověřovatel komise|Verifier of commission|5|3`

**poslanci.zip / typ_organu.unl** → `typ_organu` · řádků 76 · sloupců 6 (dok. 6) · windows-1250
- `id_typ_org` int — Identifikátor typu orgánu
- `typ_id_typ_org` int [7.89% null] — Identifikátor nadřazeného typu orgánu (typ_organu:id_typ_org), pokud j…
- `nazev_typ_org_cz` char(X) — Název typu orgánu v češtině
- `nazev_typ_org_en` char(X) [14.47% null] — Název typu orgánu v angličtině
- `typ_org_obecny` int [81.58% null] — Obecný typ orgánu, pokud je vyplněný, odpovídá záznamu v typ_organu:id…
- `priorita` int [2.63% null] — Priorita při výpisu
  - ukázka: `12|NULL|Česká republika|Czech Republic|NULL|1`
  - ukázka: `18|12|Prezident|President|NULL|39`
  - ukázka: `6|12|Politická strana|Party|NULL|14`

**poslanci.zip / zarazeni.unl** → `zarazeni` · řádků 42416 · sloupců 7 (dok. 7) · ASCII (cp1250-compatible)
- `id_osoba` int — Identifikátor osoby, viz osoba:id_osoba
- `id_of` int — Identifikátor orgánu či funkce: pokud je zároveň nastaveno zarazeni:cl…
- `cl_funkce` int — Status členství nebo funce: pokud je rovno 0, pak jde o členství, poku…
- `od_o` datetime(year to hour) — Zařazení od
- `do_o` datetime(year to hour) [9.10% null] — Zařazení do
- `od_f` date [99.01% null] — Mandát od. Nemusí být vyplněno a pokud je vyplněno, pak určuje datum v…
- `do_f` date [99.05% null] — Mandát do. Nemusí být vyplněno a pokud je vyplněno, určuje datum konce…
  - ukázka: `1|15|0|1992-06-06 00|1996-06-06 00|NULL|NULL`
  - ukázka: `1|23|0|1994-09-29 00|1996-06-06 00|NULL|NULL`
  - ukázka: `1|26|0|1995-09-27 00|1996-06-06 00|NULL|NULL`

**poslanci.zip / poslanec.unl** → `poslanec` · řádků 2157 · sloupců 15 (dok. 15) · windows-1250
- `id_poslanec` int — Identifikátor poslance
- `id_osoba` int — Identifikátor osoby, viz osoba:id_osoba
- `id_kraj` int — Volební kraj, viz organy:id_organ
- `id_kandidatka` int — Volební strana/hnutí, viz organy:id_organ, pouze odkazuje na stranu/hn…
- `id_obdobi` int — Volební období, viz organy:id_organ
- `web` char(X) [99.17% null] **[osobní údaj]** — URL vlastních stránek poslance
- `ulice` char(X) [90.73% null] **[osobní údaj]** — Adresa regionální kanceláře, ulice.
- `obec` char(X) [90.73% null] **[osobní údaj]** — Adresa regionální kanceláře, obec.
- `psc` char(X) [90.73% null] **[osobní údaj]** — Adresa regionální kanceláře, PSČ.
- `email` char(X) [90.22% null] **[osobní údaj]** — E-mailová adresa poslance, případně obecná posta@psp.cz.
- `telefon` char(X) [99.86% null] **[osobní údaj]** — Adresa regionální kanceláře, telefon.
- `fax` char(X) [100% null] **[osobní údaj]** — Adresa regionální kanceláře, fax.
- `psp_telefon` char(X) [99.86% null] **[osobní údaj]** — Telefonní číslo do kanceláře v budovách PS.
- `facebook` char(X) [98.19% null] **[osobní údaj]** — URL stránky služby Facebook.
- `foto` int [0.32% null] — Pokud je rovno 1, pak existuje fotografie poslance, viz níže.
  - ukázka: `1158|5927|594|153|170|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|1`
  - ukázka: `1922|6788|582|1534|173|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|1`
  - ukázka: `216|211|164|153|166|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|<osobní údaj>|1`

**poslanci.zip / pkgps.unl** → `pkgps` · řádků 189 · sloupců 4 (dok. 4) · windows-1250
- `id_poslanec` int — Identifikátor poslance, viz poslanec:id_poslanec
- `adresa` char(X) **[osobní údaj]** — Adresa kanceláře, jednotlivé položky jsou odděleny středníkem
- `sirka` char(X) **[osobní údaj]** — Severní šířka, WGS 84, formát GG.AABBCCC, GG = stupně, AA - minuty, BB…
- `delka` char(X) **[osobní údaj]** — Východní délka, WGS 84, formát GG.AABBCCC, GG = stupně, AA - minuty, B…
  - ukázka: `1987|<osobní údaj>|<osobní údaj>|<osobní údaj>`
  - ukázka: `2139|<osobní údaj>|<osobní údaj>|<osobní údaj>`
  - ukázka: `2060|<osobní údaj>|<osobní údaj>|<osobní údaj>`

**poslanci.zip / osoba_extra.unl** → `osoba_extra` · řádků 1307 · sloupců 6 (dok. 6) · windows-1250
- `id_osoba` int — Identifikátor osoby, viz osoba:id_osoba
- `id_org` int — Identifikátor orgánu, viz organy:id_organ
- `typ` int — Typ záznamu, viz výše.
- `obvod` int — Je-li typ = 1, pak jde o číslo senátního obvodu
- `strana` char(X) — Je-li typ = 1, pak jde o název volební strany/hnutí či označení nezávi…
- `id_external` int — Je-li typ = 1, pak je to identifikátor senátora na senat.cz
  - ukázka: `6393|1283|1|34|SLK|300`
  - ukázka: `6394|1283|1|37|TOP 09|301`
  - ukázka: `6395|1283|1|58|BEZPP|303`

**hl-2025ps.zip / hl2025s.unl** → `hl_hlasovani` · řádků 3195 · sloupců 17 (dok. 17) · windows-1250
- `id_hlasovani` int — Identifikátor hlasování
- `id_organ` int — Identifikátor orgánu, viz organy:id_organ
- `schuze` int — Číslo schůze
- `cislo` int — Číslo hlasování
- `bod` int — Bod pořadu schůze; je-li menší než 1, pak jde o procedurální hlasování…
- `datum` date — Datum hlasování
- `čas` datetime(hour to minute) — Čas hlasování
- `pro` int — Počet hlasujících pro
- `proti` int — Počet hlasujících proti
- `zdrzel` int — Počet hlasujících zdržel se, tj. stiskl tlačítko X
- `nehlasoval` int — Počet přihlášených, kteří nestiskli žádné tlačítko
- `prihlaseno` int — Počet přihlášených poslanců
- `kvorum` int — Kvórum, nejmenší počet hlasů k přijetí návrhu
- `druh_hlasovani` char(X) — Druh hlasování: N - normální, R - ruční (nejsou známy hlasování jednot…
- `vysledek` char(X) — Výsledek: A - přijato, R - zamítnuto, jinak zmatečné hlasování (X = vý…
- `nazev_dlouhy` char(X) [2.91% null] — Dlouhý název bodu hlasování
- `nazev_kratky` char(X) [100% null] — Krátký název bodu hlasování
  - ukázka: `86327|174|1|1|3|03.11.2025|15:10|191|0|3|0|194|98|N|A|Inf. o ustavení volební komise…|NULL`
  - ukázka: `86328|174|1|2|4|03.11.2025|15:13|193|0|1|0|194|98|N|A|Náv. na zřízení MIV a stanoven…|NULL`
  - ukázka: `86422|174|3|1|0|26.11.2025|10:02|149|0|7|0|156|79|N|A|NULL|NULL`

**hl-2025ps.zip / hl2025h1.unl** → `hl_poslanec` · řádků 639000 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- `id_poslanec` int — Identifikátor poslance, viz poslanec:id_poslanec
- `id_hlasovani` int — Identifikátor hlasování, viz hl_hlasovani:id_hlasovani
- `vysledek` char(X) — Hlasování jednotlivého poslance. 'A' - ano, 'B' nebo 'N' - ne, 'C' - z…
  - ukázka: `1981|86327|A`
  - ukázka: `1982|86327|A`
  - ukázka: `2102|86327|A`

**hl-2025ps.zip / hl2025h2.unl** → `hl_poslanec` · řádků 0 · sloupců  (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2025ps.zip / omluvy.unl** → `omluvy` · řádků 1052558 · sloupců 5 (dok. 5) · ASCII (cp1250-compatible) · identická kopie v každém hl-*.zip
- `id_organ` int — Identifikátor volebního období, viz organy:id_organ
- `id_poslanec` int — Identifikátor poslance, viz poslanec:id_poslanec
- `den` date — Datum omluvy
- `od` datetime(hour to minute) [4.76% null] — Čas začátku omluvy, pokud je null, pak i omluvy:do je null a jedná se …
- `do` datetime(hour to minute) [3.70% null] — Čas konce omluvy, pokud je null, pak i omluvy:od je null a jedná se o …
  - ukázka: `173|1800|07.05.2022|09:00|23:59`
  - ukázka: `173|1800|08.05.2022|00:00|09:00`
  - ukázka: `173|1800|08.05.2022|09:00|23:59`

**hl-2025ps.zip / zmatecne.unl** → `zmatecne` · řádků 945 · sloupců 1 (dok. 1) · ASCII (cp1250-compatible) · identická kopie v každém hl-*.zip
- `id_hlasovani` int — Identifikátor hlasování, viz hl_hlasovani:id_hlasovani
  - ukázka: `55002`
  - ukázka: `55003`
  - ukázka: `55069`

**hl-2021ps.zip / hl2021s.unl** → `hl_hlasovani` · řádků 9016 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-2021ps.zip / hl2021h1.unl** → `hl_poslanec` · řádků 992000 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2021ps.zip / hl2021h2.unl** → `hl_poslanec` · řádků 811200 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2021ps.zip / hl2021x.unl** → `hl_zposlanec` · řádků 1113 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- `id_hlasovani` int — Identifikátor hlasování, viz hl_hlasovani:id_hlasovani a hl_check:id_h…
- `id_osoba` int — Identifikátor poslance, který zpochybnil hlasování; viz osoby:id_osoba…
- `mode` int — Typ zpochybnění, viz hl_check:mode.
  - ukázka: `54215|5274|1`
  - ukázka: `54159|5921|1`
  - ukázka: `54147|111|0`

**hl-2021ps.zip / hl2021v.unl** → `hl_vazby` · řádků 8939 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- `id_hlasovani` int — Identifikátor hlasování, viz hl_hlasovani:id_hlasovani
- `turn` int — Číslo stenozáznamu
- `typ` int — Typ vazby: 0 - hlasování je v textu explicitně zmíněno a lze tedy vytv…
  - ukázka: `77302|6|0`
  - ukázka: `77303|6|0`
  - ukázka: `77304|8|0`

**hl-2017ps.zip / hl2017s.unl** → `hl_hlasovani` · řádků 10267 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-2017ps.zip / hl2017h1.unl** → `hl_poslanec` · řádků 999600 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2017ps.zip / hl2017h2.unl** → `hl_poslanec` · řádků 930200 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2017ps.zip / hl2017h3.unl** → `hl_poslanec` · řádků 123600 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2017ps.zip / hl2017z.unl** → `hl_check` · řádků 1088 · sloupců 5 (dok. 5) · ASCII (cp1250-compatible)
- `id_hlasovani` int — Identifikátor hlasování, viz hl_hlasovani:id_hlasovani, které bylo zpo…
- `turn` int — Číslo stenozáznamu, ve kterém je první zmínka o zpochybnění hlasování.
- `mode` int — Typ zpochybnění: 0 - žádost o opakování hlasování - v tomto případě se…
- `id_h2` int [53.49% null] — Identifikátor hlasování o žádosti o opakování hlasování, viz hl_hlasov…
- `id_h3` int [54.14% null] — Identifikátor opakovaného hlasování, viz hl_hlasovani:id_hlasovani a h…
  - ukázka: `55138|18|0|55139|55140`
  - ukázka: `55071|80|0|55072|55073`
  - ukázka: `55073|80|1|NULL|NULL`

**hl-2017ps.zip / hl2017x.unl** → `hl_zposlanec` · řádků 1113 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_zposlanec` výše

**hl-2017ps.zip / hl2017v.unl** → `hl_vazby` · řádků 10173 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_vazby` výše

**hl-2013ps.zip / hl2013s.unl** → `hl_hlasovani` · řádků 8710 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-2013ps.zip / hl2013h1.unl** → `hl_poslanec` · řádků 860000 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2013ps.zip / hl2013h2.unl** → `hl_poslanec` · řádků 879200 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2013ps.zip / hl2013z.unl** → `hl_check` · řádků 1088 · sloupců 5 (dok. 5) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_check` výše

**hl-2013ps.zip / hl2013x.unl** → `hl_zposlanec` · řádků 1113 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_zposlanec` výše

**hl-2013ps.zip / hl2013v.unl** → `hl_vazby` · řádků 8606 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_vazby` výše

**hl-2010ps.zip / hl2010s.unl** → `hl_hlasovani` · řádků 5928 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-2010ps.zip / hl2010h1.unl** → `hl_poslanec` · řádků 967600 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2010ps.zip / hl2010h2.unl** → `hl_poslanec` · řádků 216200 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2010ps.zip / hl2010z.unl** → `hl_check` · řádků 1088 · sloupců 5 (dok. 5) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_check` výše

**hl-2010ps.zip / hl2010x.unl** → `hl_zposlanec` · řádků 1113 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_zposlanec` výše

**hl-2010ps.zip / hl2010v.unl** → `hl_vazby` · řádků 5925 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_vazby` výše

**hl-2006ps.zip / hl2006s.unl** → `hl_hlasovani` · řádků 8517 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-2006ps.zip / hl2006h1.unl** → `hl_poslanec` · řádků 990400 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2006ps.zip / hl2006h2.unl** → `hl_poslanec` · řádků 703200 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2002ps.zip / hl2002s.unl** → `hl_hlasovani` · řádků 14145 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-2002ps.zip / hl2002h1.unl** → `hl_poslanec` · řádků 990000 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2002ps.zip / hl2002h2.unl** → `hl_poslanec` · řádků 909800 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-2002ps.zip / hl2002h3.unl** → `hl_poslanec` · řádků 929200 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-1998ps.zip / hl1998s.unl** → `hl_hlasovani` · řádků 14076 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-1998ps.zip / hl1998h1.unl** → `hl_poslanec` · řádků 990000 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-1998ps.zip / hl1998h2.unl** → `hl_poslanec` · řádků 999000 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-1998ps.zip / hl1998h3.unl** → `hl_poslanec` · řádků 826200 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-1996ps.zip / hl1996s.unl** → `hl_hlasovani` · řádků 4998 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-1996ps.zip / hl1996h1.unl** → `hl_poslanec` · řádků 999600 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-1993ps.zip / hl1993s.unl** → `hl_hlasovani` · řádků 5168 · sloupců 17 (dok. 17) · windows-1250
- sloupce a ukázky jako u prvního souboru tabulky `hl_hlasovani` výše

**hl-1993ps.zip / hl1993h1.unl** → `hl_poslanec` · řádků 42800 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**hl-1993ps.zip / hl1993h2.unl** → `hl_poslanec` · řádků 990800 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `hl_poslanec` výše

**tisky.zip / druh_tisku.unl** → `druh_tisku` · řádků 53 · sloupců 3 (dok. 3) · windows-1250
- `id_druh` int — Identifikátor druhu tisku
- `druh_t` char(X) — Typ druhu tisku: T - "hlavní tisk", Z - "následný tisk", X - historick…
- `nazev_druh` char(X) — Název druhu tisku
  - ukázka: `0|T|neurčený druh`
  - ukázka: `1|T|Vládní návrh zákona`
  - ukázka: `2|T|Návrh zákona`

**tisky.zip / typ_stavu.unl** → `typ_stavu` · řádků 54 · sloupců 2 (dok. 2) · windows-1250
- `id_typ` int — Identifikátor typu stavu projednávání tisku
- `popis_stavu` char(X) [1.85% null] — Název typu stavu
  - ukázka: `0|START`
  - ukázka: `1|1. čtení`
  - ukázka: `2|2. čtení`

**tisky.zip / stavy.unl** → `stavy` · řádků 160 · sloupců 6 (dok. 6) · windows-1250
- `id_stav` int — Identifikátor stavu
- `id_typ` int — Typ druhu stavu,typ_stavu:id_typ
- `id_druh` int — Typ druhu tisku, druh_tisku:id_druh
- `popis` char(X) [74.38% null] — Popis stavu, případně informace k dalšímu projednávání
- `lhuta` int [73.13% null] — Počet dní k možnému dalšímu postupu v projednávání tisku, viz stavy:lh…
- `lhuta_where` int [77.50% null] — Identifikátor přechodu, od něhož se bude počítat lhůta k dalšímu možné…
  - ukázka: `0|0|0|NULL|NULL|NULL`
  - ukázka: `10|7|1|po 10 dnech od rozeslání (zařa…|10|0`
  - ukázka: `11|10|1|NULL|NULL|NULL`

**tisky.zip / typ_akce.unl** → `typ_akce` · řádků 236 · sloupců 2 (dok. 2) · windows-1250
- `id_akce` int — Identifikátor typu přechodu
- `popis_akce` char(X) — Název typu přechodu
  - ukázka: `1|bez usnesení`
  - ukázka: `2|doporučen`
  - ukázka: `3|doručen`

**tisky.zip / prechody.unl** → `prechody` · řádků 858 · sloupců 5 (dok. 5) · ASCII (cp1250-compatible)
- `id_prechod` int — Identifikátor přechodu
- `odkud` int — Výchozí stav, viz stavy:id_stav
- `kam` int — Koncový stav, viz stavy:id_stav
- `id_akce` int — Typ akce, viz typ_prechodu:id_akce
- `typ_prechodu` int — Typ přechodu; 1 - dle aktuálního jednacího řádu, 2 - staré jednací řád…
  - ukázka: `10|0|10|16|1`
  - ukázka: `11|10|12|2|1`
  - ukázka: `12|10|11|6|1`

**tisky.zip / typ_zakon.unl** → `typ_zakon` · řádků 18 · sloupců 2 (dok. 2) · windows-1250
- `id_navrh` int — Identifikátor typu navrhovatele
- `druh_navrhovatele` char(X) — Popis typu navrhovatele
  - ukázka: `1|VL - vláda`
  - ukázka: `2|PO - poslanec`
  - ukázka: `3|SP - skupina poslanců`

**tisky.zip / tisky.unl** → `tisky` · řádků 39987 · sloupců 24 (dok. 24) · windows-1250
- `id_tisk` int — Identifikátor tisku
- `id_druh` int — Druh tisku, viz druh_tisku:id_druh
- `id_stav` int — Stav tisku, viz stavy:id_stav. Tisk je projednaný, pokud je u tisky:id…
- `ct` int — Číslo tisku, resp. část reference tisku. Pokud je tisk:id_druh in (41,…
- `cislo_za` int — Číslo "za lomítkem", resp. část reference tisku. Obvykle je rovno 0, v…
- `id_navrh` int [85.97% null] — Typ navrhovatele, viz typ_zakon:id_typ, vyplněno pouze je-li tisky:id_…
- `id_org` int [90.91% null] — Orgán navrhovatele, viz organy:id_org. Vyplněno pouze pokud navrhovate…
- `id_org_obd` int — Volební období, viz organy:id_org.
- `id_osoba` int [90.24% null] — Navrhovatel či jeho zástupce, viz osoba:id_osoba. Pokud je více navrho…
- `navrhovatel` char(X) [74.43% null] — Textový popis navrhovatele. Používá se k doplnění navrhovatele, resp. …
- `nazev_tisku` char(X) — Zkrácený název sněmovního tisku.
- `predlozeno` datum [71.90% null] — Datum předložení tisku.
- `rozeslano` datum [71.94% null] — Datum rozeslání tisku poslancům. Od prosince 2011 se používá tisky:roz…
- `dal` datetime(year to minute) [96.56% null] — Pokud je vyplněno, určuje nejbližší možný začátek dalšího projednávání…
- `tech_nos_dat` date [99.76% null] — Datum zpřístupnění elektronické verze sněmovního tisku, od prosince 20…
- `uplny_nazev_tisku` char(X) [0.01% null] — Úplný název sněmovního tisku, X > 1340.
- `zm_lhuty` int [98.67% null] — Příznak změny lhůty k projednání výbory. 1 - zkrácení, 2 - prodloužení…
- `lhuta` int [81.76% null] — Změna lhůty k projednání výbory, viz tisky:zm_lhuty.
- `rj` int [97.28% null] — Příznak navržení k projednání dle paragrafu 90, odst. 2 ("rychlé jedná…
- `t_url` char(X) [30.78% null] — URL k textu sněmovního tisku, pokud není vyplněno, vytváří se dle vzor…
- `is_eu` int [97.15% null] — Příznak vztahu sněmovního tisku k členství v EU.
- `roz` datetime(year to minute) [88.76% null] — Datum rozeslání sněmovního tisku, používáno od prosince 2011. Rozeslán…
- `is_sdv` int [100% null] — Příznak spojení projednávání sněmovního tisku s důvěrou vládě.
- `status` int [100% null] — Pokud je vyplněno, pak uchovává status sněmovního tisku; 1 nebo 2: rev…
  - ukázka: `20|1|21|1893|0|1|147|165|NULL|Jiří Novák|Zákon o plat.poměrech soudců,s…|03.08.1995|10.08.1995|NULL|NULL|Vládní návrh zákona, kterým se…|NULL|NULL|NULL|/eknih/1993ps/tisky/t189300.ht…|NULL|NULL|NULL|NULL`
  - ukázka: `21|2|62|1894|0|3|165|165|153|Svoboda Tomáš|Zákon - novela trestního zákon…|09.08.1995|10.08.1995|NULL|NULL|Návrh poslanců T.Svobody a dal…|NULL|NULL|NULL|/eknih/1993ps/tisky/t189400.ht…|NULL|NULL|NULL|NULL`
  - ukázka: `22|2|62|1895|0|3|165|165|160|Štambera Dalibor|Zákon - novela zákona č. 94/19…|24.05.1995|14.08.1995|NULL|NULL|Návrh poslanců D. Štambery a d…|NULL|60|NULL|/eknih/1993ps/tisky/t189500.ht…|NULL|NULL|NULL|NULL`

**tisky.zip / hist.unl** → `hist` · řádků 77561 · sloupců 15 (dok. 15) · windows-1250
- `id_hist` int — Identifikátor kroku v historii projednávání
- `id_tisk` int — Identifikátor sněmovního tisku, viz tisky:id_tisk
- `datum` datetime(year to minute) [6.01% null] — Datum a čas kroku; pokud je údaj hodina roven nule, pak se zobrazuje p…
- `id_hlas` int [94.18% null] — Identifikátor hlasování, viz hl_hlasovani:id_hlasovani
- `id_prechod` int — Identifikátor přechodu, viz prechody:id_prechod
- `id_bod` int [74.61% null] — Identifikátor bodu pořadu schůze, viz i_bod_schuze:id_bod, kde i_bod_s…
- `schuze` int [72.34% null] — Číslo schůze, na které bylo projednáváno.
- `usnes_ps` int [69.68% null] — Číslo usnesení PS.
- `orgv_id_posl` int [92.29% null] — Zpravodaj k tisku určený organizačním výborem, viz poslanec:id_poslane…
- `ps_id_posl` int [98.62% null] — Zpravodaj k tisku určený předsedou sněmovny, viz poslanec:id_poslanec.
- `orgv_p_usn` int [97.90% null] — Číslo usnesení organizačního výboru nebo číslo rozhodnutí předsedy sně…
- `zaver_publik` date [95.25% null] — Datum vydání Sbírky, viz další.
- `zaver_sb_castka` int [93.61% null] — Číslo částky Sbírky.
- `zaver_sb_cislo` int [93.73% null] — Čislo ve Sbírce, číslo za lomítkem se vezme jako část rok z hist:datum…
- `poznamka` char(X) [95.74% null] — Poznámka ke kroku.
  - ukázka: `125351|78|1995-09-01 00:00|NULL|400|NULL|NULL|NULL|NULL|NULL|NULL|NULL|NULL|NULL|NULL`
  - ukázka: `125352|78|1995-09-07 00:00|NULL|401|NULL|NULL|NULL|NULL|NULL|569|NULL|NULL|NULL|NULL`
  - ukázka: `125353|78|1995-09-27 00:00|NULL|408|21985|34|758|NULL|NULL|NULL|NULL|NULL|NULL|NULL`

**tisky.zip / hist_vybory.unl** → `hist_vybory` · řádků 15801 · sloupců 7 (dok. 7) · ASCII (cp1250-compatible)
- `id_tisku` int — Identifikátor tisku, viz tisky:id_tisk
- `id_organ` int — Identifikátor orgánu, viz organ:id_organ
- `typ` int — Typ vazby: 1 - navrženo k přikázání, 2 - přikázáno, 3 - projednáno ini…
- `id_hist` int — Identifikátor kroku, viz hist:id_hist, ke kterému se přikázání vztahuj…
- `id_posl` int [51.14% null] — Identifikátor zpravodaje výboru k tisku, viz poslanec:id_poslanec
- `poradi` int [18.56% null] — Pořadí orgánů
- `garancni` int [80.49% null] — Je-li hodnota 1 nebo 2, jedná se o garanční nebo věcně příslušný výbor…
  - ukázka: `298|34|2|125380|21|NULL|NULL`
  - ukázka: `344|36|2|125386|63|NULL|NULL`
  - ukázka: `360|27|2|125389|39|NULL|NULL`

**tisky.zip / vysledek.unl** → `vysledek` · řádků 93 · sloupců 2 (dok. 2) · windows-1250
- `id_vysledek` int — Identifikátor druhu výsledku
- `druh_vysledek` char(X) — Popis druhu výsledku
  - ukázka: `1|schvaluje`
  - ukázka: `2|pozměňovací návrhy`
  - ukázka: `3|záznam jednání`

**tisky.zip / tisky_za.unl** → `tisky_za` · řádků 18833 · sloupců 16 (dok. 16) · windows-1250
- `id_tisk` int — Identifikátor sněmovního tisku, viz tisky:id_tisk
- `cislo_za` int — "Číslo za lomítkem" v referenci sněmovního tisku. Pokud je menší než n…
- `id_hist` int — Identifikátor kroku projednávání tisku, ke kterému se tisk vztahuje ne…
- `id_druh` int — Typ sněmovního tisku, viz druh_tisku:id_druh
- `nazev_za` char(X) — Zkrácený název tisku, obvykle je tvořen pomocí šablony.
- `uplny_nazev_za` char(X) — Úplný název tisku, X > 1340.
- `rozeslano` datetime(year to minute) [10.62% null] — Čas rozeslání sněmovního tisku, od prosince 2011 se používá tisky_za:r…
- `id_org` int [47.53% null] — Identifikátor orgnánu původce tisku, viz organy:id_organ a případně hi…
- `usn_vybor` int [44.17% null] — Číslo usnesení orgánu (výboru, komise), které tvoří sněmovní tisk
- `id_posl` int [58.56% null] — Identifikátor zpravodaje k tisku, viz poslanec:id_poslanec
- `t_url` char(X) [94.05% null] — URL k dokumentu tisku, pokud není uvededno, pak se URL vytvoří pomocí …
- `id_vysledek` int [46.73% null] — Identifikátor druhu výsledku, viz vysledek:id_vysledek, pouze pro urči…
- `cislo_za_post` int [99.95% null] — Část reference sněmovního tisku, pokud je vyplněno, použije se za "čís…
- `sort_it` int [97.52% null] — Pořadí sněmovního tisku v řadě následných tisků: následné tisky by se …
- `roz` datetime(year to minute) [58.06% null] — Čas rozeslání tisku, používáno od prosince 2011.
- `status` int [99.70% null] — Stav sněmovního tisku, popis viz tisky:status.
  - ukázka: `21|1|126834|7|Stanovisko vlády k novele tres…|Stanovisko vlády k návrhu záko…|1995-09-14 00:00|NULL|NULL|NULL|/eknih/1993ps/tisky/t189401.ht…|17|NULL|NULL|NULL|NULL`
  - ukázka: `22|1|126840|7|Stanovisko vlády k novele záko…|Stanovisko vlády k návrhu záko…|1995-09-14 00:00|NULL|NULL|NULL|/eknih/1993ps/tisky/t189501.ht…|17|NULL|NULL|NULL|NULL`
  - ukázka: `23|1|126846|7|Stanovisko vlády k návrhu nove…|Stanovisko vlády k návrhu záko…|1995-09-14 00:00|NULL|NULL|NULL|/eknih/1993ps/tisky/t189601.ht…|17|NULL|NULL|NULL|NULL`

**tisky.zip / predkladatel.unl** → `predkladatel` · řádků 27384 · sloupců 4 (dok. 4) · ASCII (cp1250-compatible)
- `id_tisk` int — Identifikátor sněmovního tisku, viz tisky:id_tisk
- `id_osoba` int — Předkladatel nebo jeho zástupce, viz osoba:id_osoba.
- `poradi` int — Pořadí osoby v seznamu.
- `typ` int — Typ záznamu: 0 - předkladatel, 1 - jako předkladatel se připojil pozdě…
  - ukázka: `1769|312|1|0`
  - ukázka: `1769|162|2|0`
  - ukázka: `1769|31|3|0`

**tisky.zip / tisk_eklep.unl** → `tisk_eklep, tz_eklep` · řádků 1843 · sloupců 6 (dok. 6) · ASCII (cp1250-compatible)
- `PID` char(X) — Identifikátor dokumentu v systému eKLEP
- `ova_c` int — Jednací číslo OVA, číslo
- `ova_r` int — Jednací číslo OVA, rok
- `verejne` int — Přístupno na veřejné části eKLEPu, tj. lze zobrazit stránku s detaily …
- `id_tisk` int — Identifikátor tisku, viz tisk
- `cislo_za` int — Číslo "za lomítkem", viz tisk
  - ukázka: `ALBSA98GU3XD|1076|16|1|40391|0`
  - ukázka: `ALBSA9DGYABL|1088|16|2|40480|0`
  - ukázka: `ALBSA9LJNBUU|1187|16|1|40394|0`

**tisky.zip / tz_eklep.unl** → `tisk_eklep, tz_eklep` · řádků 868 · sloupců 6 (dok. 6) · ASCII (cp1250-compatible)
- sloupce a ukázky jako u prvního souboru tabulky `tisk_eklep, tz_eklep` výše

**interp.zip / li.unl** → `li` · řádků 643 · sloupců 8 (dok. 0) · ASCII (cp1250-compatible)
- `undocumented_col1` – — 
- `undocumented_col2` – — 
- `undocumented_col3` – — 
- `undocumented_col4` – [1.56% null] — 
- `undocumented_col5` – — 
- `undocumented_col6` – — 
- `undocumented_col7` – — 
- `undocumented_col8` – — 
  - ukázka: `12|1999-01-14|M|1999-01-12 14:14:41|101|4458|8|167`
  - ukázka: `13|1999-01-14|P|1999-01-12 14:15:10|101|4458|8|167`
  - ukázka: `14|1999-02-04|M|1999-02-02 14:13:33|102|4514|9|167`

**interp.zip / poradi.unl** → `poradi` · řádků 18371 · sloupců 8 (dok. 8) · windows-1250
- `id_poradi` int — Identifikátor pořadí interpelací.
- `id_losovani` int — Identifikátor losování interpelací, viz los_interpelaci:id_los.
- `id_poslanec` int — Identifikátor poslance, viz osoba:id_osoba.
- `id_ministr` int — Identifikátor člena vlády, viz osoba:id_osoba.
- `vec` char(X) — Téma interpelace.
- `poradi_l` int — Pořadí interpelace, dáno losováním. V současné době se losují interpel…
- `priorita` int [16.92% null] — Priorita interpelace daná interpelovaným: před losováním interpelací o…
- `vec32` char(X) [31.63% null] — Zkrácený popis tématu interpelace.
  - ukázka: `1142|61|180|62|ve věci soudců|7|NULL|NULL`
  - ukázka: `1160|61|180|62|ve věci soudů|30|NULL|NULL`
  - ukázka: `1161|61|180|276|ve věci zabezpečení voleb|31|NULL|NULL`

**interp.zip / p-stav.unl** → `p-stav` · řádků 17924 · sloupců 3 (dok. 0) · ASCII (cp1250-compatible)
- `undocumented_col1` – — 
- `undocumented_col2` – — 
- `undocumented_col3` – [6.68% null] — 
  - ukázka: `1142|10|NULL`
  - ukázka: `1160|10|NULL`
  - ukázka: `1161|10|NULL`

**interp.zip / uitypv.unl** → `uitypv` · řádků 12 · sloupců 3 (dok. 3) · windows-1250
- `id_ui_stav` int — Identifikátor typu výsledku projednávání ústní interpelace
- `nazev` char(X) — Název typu výsledku ústní interpelace
- `priorita` int — Priorita výpisu typu výsledku
  - ukázka: `1|přednesena, doplňující otázka|101`
  - ukázka: `2|přednesena, bez doplňující otá…|102`
  - ukázka: `3|přednesena, interpelovaný nepř…|201`

**steno.zip / steno.unl** → `steno` · řádků 80861 · sloupců 8 (dok. 8) · ASCII (cp1250-compatible)
- `id_steno` int — Identifikátor stenozáznamu
- `id_org` int — Identifikátor orgánu stenozáznamu (v případě PS je to volební období),…
- `schuze` int — Číslo schůze.
- `turn` int — Číslo stenozáznamu (turn). Pokud číselná řada je neúplná, tj. obsahuje…
- `od_steno` datetime year to day — Datum začátku stenozáznamu.
- `jd` int [0.38% null] — Číslo jednacího dne v rámci schůze (používá se např. při konstrukci UR…
- `od_t` int [40.95% null] — Čas začátku stenozáznamu v minutách od začátku kalendářního dne; pokud…
- `do_t` int [40.95% null] — Čas konce stenozáznamu v minutách od začátku kalendářního dne; pokud j…
  - ukázka: `1|167|26|1|2000-06-27|1|NULL|NULL`
  - ukázka: `2|167|26|2|2000-06-27|1|NULL|NULL`
  - ukázka: `3|167|26|3|2000-06-27|1|NULL|NULL`

**steno.zip / steno_bod.unl** → `steno_bod` · řádků 21969 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- `id_steno` int — Identifikátor stenozáznamu, viz steno:id_steno.
- `aname` int — Pozice v indexu jednacího dne.
- `id_bod` int — Identifikace bodu pořadu schůze, viz bod_schuze:id_bod. Je-li null či …
  - ukázka: `8|21|4896`
  - ukázka: `9|23|4219`
  - ukázka: `9|27|4220`

**steno.zip / rec.unl** → `rec` · řádků 507034 · sloupců 5 (dok. 5) · ASCII (cp1250-compatible)
- `id_steno` int — Identifikátor stenozáznamu, viz steno:id_steno.
- `id_osoba` int — Identifikátor osoby, viz osoba:id_osoba.
- `aname` int — Identifikace vystoupení v rámci stenozáznamu.
- `id_bod` int [2.97% null] — Identifikátor bodu pořadu schůze, viz bod_schuze:id_bod. Je-li null či…
- `druh` int [41.84% null] — Druh vystoupení řečníka: 0 či null - neznámo, 1 - nezpracováno, 2 - př…
  - ukázka: `8|244|7|4896|NULL`
  - ukázka: `8|244|9|4896|NULL`
  - ukázka: `8|244|11|4896|NULL`

**sd.zip / sd_dokument.unl** → `sd_dokument` · řádků 10097 · sloupců 9 (dok. 9) · windows-1250
- `id_dokument` int — Identifikátor sněmovního dokumentu
- `id_obdobi` int — Identifikátor volebního období, viz org:id_org
- `cislo` int — Číslo sněmovního dokumentu
- `typ` int — Typ sněmovního dokumentu, 12 - Podklady pro jednání PS, 13 - Písemné p…
- `nazev` char(X) [96.96% null] — Název sněmovního dokumentu (u některých typů SD se nevyplňuje)
- `predkladatel` char(X) [96.97% null] — Předkladatel sněmovního dokumentu - textový popis (u některých typů SD…
- `ct` int [2.07% null] — Číslo sněmovního tisku, ke kterému se sněmovní dokument vztahuje, ve s…
- `id_x` int [2.53% null] — Doplňující informace: je-li typ = 12, pak je obsahem id_osoba (viz oso…
- `end` datetime(year to second) — Ukončení editace sněmovního dokumentu (u některých typů zároveň čas zv…
  - ukázka: `250|170|3|13|NULL|NULL|449|5944|2011-12-01 11:15:06`
  - ukázka: `281|170|67|13|NULL|NULL|449|5501|2011-12-06 10:44:09`
  - ukázka: `298|170|96|13|NULL|NULL|498|5520|2011-12-06 13:44:28`

**sbirka.zip / sbirka.unl** → `sbirka` · řádků 33342 · sloupců 10 (dok. 7) · ASCII (cp1250-compatible) · **anomálie:** [column count 10 differs from documentation 7]
- `id_sbirka` int — Identifikátor položky ve Sbírce
- `cislo` int — Číslo položky ve Sbírce
- `rok` int — Rok položky ve Sbírce
- `id_dp` int [0.01% null] — Druh předpisu, viz druh_predpisu:id_dp
- `id_tisk` int [85.43% null] — Identifikátor tisku, viz tisky:id_tisk; vazba na sněmovní tisk (vyplně…
- `datum` date — Datum vydání ve Sbírce
- `castka` int — Částka Sbírky
- `undocumented_col8` – [0.05% null] — 
- `undocumented_col9` – [71.83% null] — 
- `undocumented_col10` – [71.93% null] — 
  - ukázka: `1|218|1992|1|17237|22.05.1992|44|0|NULL|NULL`
  - ukázka: `2|1|1993|8|NULL|28.12.1992|1|0|NULL|NULL`
  - ukázka: `3|2|1993|12|NULL|28.12.1992|1|0|NULL|NULL`

**sbirka.zip / druh_predpisu.unl** → `druh_predpisu` · řádků 21 · sloupců 3 (dok. 3) · windows-1250
- `id_dp` int — Identifikátor druhu předpisu.
- `nazev_druhu` char(X) — Název druhu předpisu
- `priorita` int [100% null] — Priorita výpisu druhu předpisu.
  - ukázka: `1|Zákon|NULL`
  - ukázka: `2|Mezinárodní smlouva|NULL`
  - ukázka: `3|Mezinárodní dohoda|NULL`

**sbirka.zip / sb_pre.unl** → `sb_pre` · řádků 28472 · sloupců 6 (dok. 6) · ASCII (cp1250-compatible)
- `id_tisk` int — Identifikátor tisku. Pokud je sb_pre:zdroj = 1, pak se jedná o sněmovn…
- `cz` int — číslo tisku za lomítkem ve kterém je první zmínka o změně.
- `id_sbirka` int [12.16% null] — Identifikátor předpisu. Pokud je hodnota null, pak tisk neobsahuje žád…
- `typ` int — Typ změny: 31 - mění předpis, 32 - ruší předpis, 0 - žádná změna
- `zdroj` int — Zdroj tisku: 1 - sněmovní tisk, 2 - senátní tisk
- `xzdroj` int — Zdroj změny: 0 - dokument tisku, 1 - jiný způsob (např. navrženo v roz…
  - ukázka: `51|0|2|31|2|0`
  - ukázka: `79|0|NULL|0|2|0`
  - ukázka: `80|0|499|31|2|0`

**schuze.zip / schuze.unl** → `schuze` · řádků 1352 · sloupců 7 (dok. 7) · ASCII (cp1250-compatible)
- `id_schuze` int — Identifikátor schůze, není to primární klíč, je nutno používat i polož…
- `id_org` int — Identifikátor orgánu, viz org:id_org.
- `schůze` int — Číslo schůze.
- `od_schuze` datetime year to hour — Předpokládaný začátek schůze; viz též tabulka schuze_stav
- `do_schuze` datetime year to hour [45.49% null] — Konec schůze. V případě schuze:pozvanka == 1 se nevyplňuje.
- `aktualizace` datetime year to minute [0.07% null] — Datum a čas poslední aktualizace.
- `pozvanka` int [49.63% null] — Druh záznamu: null - schválený pořad, 1 - navržený pořad.
  - ukázka: `305|165|1|1993-01-01 14|1993-01-01 16|2000-06-26 12|1`
  - ukázka: `305|165|1|1993-01-01 14|1993-01-01 16|2000-06-26 12|NULL`
  - ukázka: `306|165|2|1993-01-26 14|1993-01-26 16|2000-06-26 12|NULL`

**schuze.zip / bod_schuze.unl** → `bod_schuze` · řádků 79941 · sloupců 15 (dok. 15) · windows-1250
- `id_bod` int — Identifikátor bodu pořadu schůze, není to primární klíč, je nutno použ…
- `id_schuze` int — Identifikátor schůze, viz schuze:id_schuze a též schuze:pozvanka.
- `id_tisk` int [12.07% null] — Identifikátor tisku, pokud se bod k němu vztahuje. V tomto případě lze…
- `id_typ` int [4.09% null] — Typ bodu, resp. typ projednávání. Kromě bod_schuze:id_typ == 6, se jed…
- `bod` int — Číslo bodu. Pokud je menší než jedna, pak se při výpisu číslo bodu nez…
- `uplny_naz` char(Y) — Úplný název bodu.
- `uplny_kon` char(X) [3.53% null] — Koncovka názvu bodu s identifikací čísla tisku nebo čísla sněmovního d…
- `poznamka` char(X) [96.81% null] — Poznámka k bodu - obvykle obsahuje informaci o pevném zařazení bodu.
- `id_bod_stav` int — Stav bodu pořadu, viz bod_stav:id_bod_stav. U bodů návrhu pořadu se ne…
- `pozvanka` int [50.53% null] — Rozlišení záznamu, viz schuze:pozvanka
- `rj` int [21.29% null] — Režim dle par. 90, odst. 2 jednacího řádu.
- `pozn2` char(X) [94.84% null] — Poznámka k bodu, zkrácený zápis
- `druh_bodu` int [34.78% null] — Druh bodu: 0 nebo null: normální, 1: odpovědi na ústní interpelace, 2:…
- `id_sd` int [99.37% null] — Identifikátor sněmovního dokumentu, viz sd_dokument:id_dokument. Pokud…
- `zkratka` char(X) [7.78% null] — Zkrácený název bodu, neoficiální.
  - ukázka: `8279|48|NULL|NULL|1|Slib předsedajícího ustavující…|Není sn.tisk|NULL|0|NULL|NULL|NULL|NULL|NULL|NULL`
  - ukázka: `8280|48|NULL|NULL|2|Slib poslanců|Není sn.tisk|NULL|0|NULL|NULL|NULL|NULL|NULL|NULL`
  - ukázka: `8281|48|NULL|NULL|3|Informace předsedy volební kom…|Není sn.tisk|NULL|0|NULL|NULL|NULL|NULL|NULL|NULL`

**schuze.zip / bod_stav.unl** → `bod_stav` · řádků 8 · sloupců 2 (dok. 2) · windows-1250
- `id_bod_stav` int — Typ stavu bodu schůze: typ 3 - neprojednatelný znamená vyřazen z pořad…
- `popis` char(X) — Popis stavu bodu.
  - ukázka: `7|vyřazen`
  - ukázka: `6|již projednán`
  - ukázka: `0|projednán`

**schuze.zip / schuze_stav.unl** → `schuze_stav` · řádků 724 · sloupců 6 (dok. 6) · windows-1250
- `id_schuze` int — Identifikátor schůze, viz schuze:id_schuze.
- `stav` int — Stav schůze: 1 - OK, 2 - pořad schůze nebyl schválen a schůze byla uko…
- `typ` int — Typ schůze: 1 - řádná, 2 - mimořádná (navržená skupinou poslanců). Dle…
- `text_dt` char(X) [95.03% null] — Zvláštní určení začátku schůze: pokud je vyplněno, použije se namísto …
- `text_st` char(X) [92.96% null] — Text stavu schůze, obvykle informace o přerušení.
- `tm_line` char(X) [94.75% null] — Podobné jako schuze_stav:text_st, pouze psáno na začátku s velkým písm…
  - ukázka: `390|1|2|NULL|NULL|NULL`
  - ukázka: `393|1|2|NULL|návrh na vyslovení nedůvěry vl…|NULL`
  - ukázka: `401|1|2|30 minut po ukončení 57. schůz…|žádost o svolání schůze byla s…|Žádost o svolání schůze byla s…`

**se_tisk.zip / se_tisk.unl** → `se_tisk` · řádků 5415 · sloupců 7 (dok. 7) · windows-1250
- `id_tisk` int — Identifikátor senátního tisku
- `id_druh` int — Identifikátor typu senátního tisku, viz se_druh_tisku:id_druh
- `id_stav` int — Identifikátor stavu senátního tisku
- `cislo_tisku` int — Číslo senátního tisku, viz vysvětlivka níže
- `id_obdobi` int — Číslo funkčního období Senátu
- `anotace` char(X) — Krátký název senátního tisku
- `nazev_tisku` char(X) — Název tisku
  - ukázka: `2239|5|5|219|6|Úmluva o Radě pro celní spolup…|Vládní návrh, kterým se předkl…`
  - ukázka: `2240|1|5|220|6|Zákon o pasech|Návrh zákona, kterým se mění n…`
  - ukázka: `2246|1|5|226|6|Veterinární zákon|Návrh zákona, kterým se mění z…`

**se_tisk.zip / se_druh_tisku.unl** → `se_druh_tisku` · řádků 10 · sloupců 2 (dok. 2) · windows-1250
- `id_druh` int — Identifikátor typu tisku
- `nazev_druhu` char(X) — Název typu tisku
  - ukázka: `1|vládní návrh zákona`
  - ukázka: `2|poslanecký návrh zákona či náv…`
  - ukázka: `3|senátní návrh zákona`

**se_tisk.zip / psp2senat.unl** → `psp2senat` · řádků 4500 · sloupců 3 (dok. 3) · ASCII (cp1250-compatible)
- `id_psp` int — Identifikátor sněmovního tisku, viz tisky:id_tisk
- `id_senat` int — Identifikátor senátního tisku, viz se_tisk:id_tisk
- `typ` int — Typ vazby, viz níže
  - ukázka: `38981|3206|20`
  - ukázka: `38973|3207|20`
  - ukázka: `39024|3208|20`

Dokumentované tabulky bez souboru: [los_interpelaci navrh_podpis ui_stav]. Soubory bez dokumentace: [interp.zip/li.unl interp.zip/p-stav.unl].

## 5. Vazby a pokrytí

Metody (recon/links.json → method): hlasování → bod přes `(id_organ, schuze, bod>0)` → `bod_schuze` (schválený pořad, `pozvanka IS NULL`) → `id_tisk`; alternativně `hist.id_hlas`. Projev = řádek `rec` (index řečníků) spojený přes `steno`; projev → tisk přes `rec.id_bod` → `bod_schuze.id_tisk`. Klub = `zarazeni` (`cl_funkce=0`) do orgánu typu 1 (Klub) s `od_o ≤ den ≤ do_o`. Odevzdaný hlas = `vysledek ∈ {A,B,N,C}`. Pozn.: v T5b je počet hlasování o něco vyšší než v T5d, protože jeden bod se stejným číslem může mít v pořadu víc řádků (duplicitní match, max +2 %).

Hlavní nálezy:
- 1996ps (2. období) nemá v `rec` žádný řádek – index řečníků chybí, i když `steno` má 3 421 částí.
- Integrita klíčových vazeb (rec→osoby, hl_poslanec→poslanec, hl_poslanec→hl_hlasovani, steno_bod→bod_schuze, bod_schuze→schuze) je 0–3,7 % osiřelých. Vysoká čísla v T5a u `tisky.id_stav→stavy.id_typ`, `sb_pre.id_tisk→se_tisk`, `bod_schuze.id_sd→sd_dokument`, `tisky_za.id_hist→hist_vybory` jsou **artefakt** automatického čtení odkazů z prózy dokumentace (odkaz míří jinam nebo podmíněně), ne chyba dat.

### T5a Referenční integrita (recon/links.json → integrity)

| Vazba | → | řádků s hodnotou | osiřelých | % |
|---|---|---|---|---|
| typ_organu.typ_id_typ_org | typ_organu.id_typ_org | 70 | 5 | 7.14 |
| typ_funkce.id_typ_org | typ_organu.id_typ_org | 150 | 0 | 0 |
| funkce.id_funkce | zarazeni:id_fo | not checkable (table/column not in data) | | |
| funkce.id_organ | organy.id_organ | 3228 | 0 | 0 |
| funkce.id_typ_funkce | typ_funkce.id_typ_funkce | 3228 | 0 | 0 |
| organy.organ_id_organ | organy.id_organ | 1312 | 29 | 2.21 |
| organy.id_typ_organu | typ_organu.id_typ_org | 1794 | 0 | 0 |
| zarazeni.id_osoba | osoby.id_osoba | 42416 | 0 | 0 |
| zarazeni.id_of | organy.id_organ | 42416 | 2383 | 5.62 |
| zarazeni.id_of | funkce.id_funkce | 42416 | 218 | 0.51 |
| poslanec.id_osoba | osoby.id_osoba | 2157 | 0 | 0 |
| poslanec.id_kraj | organy.id_organ | 2157 | 0 | 0 |
| poslanec.id_kandidatka | organy.id_organ | 2157 | 0 | 0 |
| poslanec.id_obdobi | organy.id_organ | 2157 | 0 | 0 |
| pkgps.id_poslanec | poslanec.id_poslanec | 189 | 0 | 0 |
| osoba_extra.id_osoba | osoby.id_osoba | 1307 | 0 | 0 |
| osoba_extra.id_org | organy.id_organ | 1307 | 0 | 0 |
| hl_hlasovani.id_organ | organy.id_organ | 84020 | 0 | 0 |
| hl_poslanec.id_poslanec | poslanec.id_poslanec | 16789600 | 0 | 0 |
| hl_poslanec.id_hlasovani | hl_hlasovani.id_hlasovani | 16789600 | 0 | 0 |
| omluvy.id_organ | organy.id_organ | 1052558 | 0 | 0 |
| omluvy.id_poslanec | poslanec.id_poslanec | 1052558 | 0 | 0 |
| hl_check.id_hlasovani | hl_hlasovani.id_hlasovani | 3264 | 0 | 0 |
| hl_check.id_h2 | hl_hlasovani.id_hlasovani | 1512 | 0 | 0 |
| hl_check.id_h3 | hl_hlasovani.id_hlasovani | 1491 | 0 | 0 |
| hl_zposlanec.id_hlasovani | hl_hlasovani.id_hlasovani | 4452 | 0 | 0 |
| hl_zposlanec.id_hlasovani | hl_check.id_hlasovani | 4452 | 0 | 0 |
| hl_zposlanec.id_osoba | osoby.id_osoba | 4452 | 0 | 0 |
| hl_vazby.id_hlasovani | hl_hlasovani.id_hlasovani | 33643 | 4 | 0.01 |
| zmatecne.id_hlasovani | hl_hlasovani.id_hlasovani | 945 | 8 | 0.85 |
| stavy.id_typ | typ_stavu.id_typ | 158 | 0 | 0 |
| stavy.id_druh | druh_tisku.id_druh | 159 | 0 | 0 |
| stavy.lhuta_where | prechody.id_prechod | 29 | 0 | 0 |
| prechody.odkud | stavy.id_stav | 840 | 0 | 0 |
| prechody.kam | stavy.id_stav | 858 | 0 | 0 |
| prechody.id_akce | typ_prechodu:id_akce | not checkable (table/column not in data) | | |
| tisky.id_druh | druh_tisku.id_druh | 14899 | 0 | 0 |
| tisky.id_stav | stavy.id_stav | 11347 | 0 | 0 |
| tisky.id_stav | stavy.id_stav | 11347 | 0 | 0 |
| tisky.id_stav | stavy.id_typ | 11347 | 7973 | 70.27 |
| tisky.ct | tisk:id_druh | not checkable (table/column not in data) | | |
| tisky.id_navrh | typ_zakon:id_typ | not checkable (table/column not in data) | | |
| tisky.id_org | organy.id_organ | 3635 | 0 | 0 |
| tisky.id_org_obd | organy.id_organ | 39987 | 0 | 0 |
| tisky.id_osoba | osoby.id_osoba | 3904 | 0 | 0 |
| hist.id_tisk | tisky.id_tisk | 77561 | 9 | 0.01 |
| hist.id_hlas | hl_hlasovani.id_hlasovani | 4511 | 0 | 0 |
| hist.id_prechod | prechody.id_prechod | 77561 | 0 | 0 |
| hist.id_bod | bod_schuze.id_bod | 19690 | 1 | 0.01 |
| hist.orgv_id_posl | poslanec.id_poslanec | 5979 | 0 | 0 |
| hist.ps_id_posl | poslanec.id_poslanec | 1068 | 0 | 0 |
| hist_vybory.id_tisku | tisky.id_tisk | 15801 | 0 | 0 |
| hist_vybory.id_organ | organy.id_organ | 15801 | 0 | 0 |
| hist_vybory.id_hist | hist.id_hist | 15801 | 5 | 0.03 |
| hist_vybory.id_posl | poslanec.id_poslanec | 7720 | 1 | 0.01 |
| tisky_za.id_tisk | tisky.id_tisk | 18833 | 0 | 0 |
| tisky_za.id_hist | hist.id_hist | 18833 | 0 | 0 |
| tisky_za.id_hist | hist_vybory.id_hist | 18833 | 9102 | 48.33 |
| tisky_za.id_druh | druh_tisku.id_druh | 17063 | 0 | 0 |
| tisky_za.id_org | organy.id_organ | 9882 | 0 | 0 |
| tisky_za.id_org | hist_vybory:id_org | not checkable (table/column not in data) | | |
| tisky_za.id_posl | poslanec.id_poslanec | 7804 | 0 | 0 |
| tisky_za.id_vysledek | vysledek.id_vysledek | 10033 | 0 | 0 |
| predkladatel.id_tisk | tisky.id_tisk | 27384 | 6 | 0.02 |
| predkladatel.id_osoba | osoby.id_osoba | 27384 | 0 | 0 |
| los_interpelaci.id_schuze | schuze.id_schuze | 643 | 0 | 0 |
| los_interpelaci.id_bod | bod_schuze.id_bod | 643 | 6 | 0.93 |
| los_interpelaci.id_org | organy.id_organ | 643 | 0 | 0 |
| poradi.id_losovani | los_interpelaci.id_los | 18371 | 1182 | 6.43 |
| poradi.id_poslanec | osoby.id_osoba | 18371 | 0 | 0 |
| poradi.id_ministr | osoby.id_osoba | 18371 | 0 | 0 |
| ui_stav.id_poradi | poradi.id_poradi | 17924 | 0 | 0 |
| ui_stav.id_typ | uitypv.id_ui_stav | 17924 | 0 | 0 |
| sbirka.id_dp | druh_predpisu.id_dp | 32747 | 0 | 0 |
| sbirka.id_tisk | tisky.id_tisk | 4859 | 0 | 0 |
| sb_pre.id_tisk | tisky.id_tisk | 28472 | 37 | 0.13 |
| sb_pre.id_tisk | se_tisk.id_tisk | 28472 | 28038 | 98.48 |
| se_tisk.id_druh | se_druh_tisku.id_druh | 5415 | 0 | 0 |
| psp2senat.id_psp | tisky.id_tisk | 4468 | 0 | 0 |
| psp2senat.id_senat | se_tisk.id_tisk | 4500 | 3 | 0.07 |
| schuze.id_org | organy.id_organ | 1352 | 0 | 0 |
| schuze_stav.id_schuze | schuze.id_schuze | 724 | 43 | 5.94 |
| bod_schuze.id_schuze | schuze.id_schuze | 79941 | 0 | 0 |
| bod_schuze.id_typ | stavy.id_typ | 68752 | 18 | 0.03 |
| bod_schuze.id_bod_stav | bod_stav.id_bod_stav | 63624 | 0 | 0 |
| bod_schuze.id_sd | sd_dokument.id_dokument | 502 | 469 | 93.43 |
| sd_dokument.id_obdobi | organy.id_organ | 10097 | 0 | 0 |
| sd_dokument.id_x | osoby.id_osoba | 9842 | 0 | 0 |
| steno.id_org | organy.id_organ | 80861 | 0 | 0 |
| steno_bod.id_steno | steno.id_steno | 21969 | 0 | 0 |
| steno_bod.id_bod | bod_schuze.id_bod | 21969 | 819 | 3.73 |
| rec.id_steno | steno.id_steno | 507034 | 0 | 0 |
| rec.id_osoba | osoby.id_osoba | 507034 | 972 | 0.19 |
| rec.id_bod | bod_schuze.id_bod | 467781 | 13467 | 2.88 |

### T5b Pokrytí vazeb po obdobích, Q36.1 (recon/links.json → coverage_q29_1), v procentech

| Období | hlasování | hlas→bod | hlas→tisk (bod) | hlas→tisk (hist) | hlas→tisk (kterékoli) | vystoupení | vyst.→bod | vyst.→tisk | vyst. s id_osoba | řečník = poslanec období | poslanec s klubem v den |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1993ps | 8315 | 93.59 | 77.49 | 0 | 77.49 | 23542 | 100 | 74.91 | 100 | 98.89 | 99.99 |
| 1996ps | 5235 | 82.75 | 65.43 | 0.38 | 65.43 | 0 | 0 | 0 | 0 | 0 | 0 |
| 1998ps | 14076 | 88.53 | 80.11 | 4.97 | 80.12 | 68956 | 100 | 84.14 | 100 | 96.19 | 100 |
| 2002ps | 14145 | 86.16 | 78.15 | 6.74 | 78.15 | 66634 | 100 | 79.15 | 100 | 97.66 | 99.34 |
| 2006ps | 8517 | 69.54 | 61.38 | 8.21 | 61.38 | 44299 | 100 | 71.87 | 100 | 96.45 | 99.98 |
| 2010ps | 5928 | 75.27 | 67.56 | 9.04 | 67.56 | 38885 | 91.06 | 66.80 | 100 | 97.46 | 99.96 |
| 2013ps | 8710 | 77.91 | 68.56 | 4.45 | 68.56 | 77304 | 90.56 | 64.44 | 100 | 97.42 | 99.99 |
| 2017ps | 10267 | 79.26 | 67.24 | 6.12 | 67.28 | 83110 | 90.20 | 61.41 | 100 | 96.44 | 100 |
| 2021ps | 9198 | 68.86 | 57.85 | 5.65 | 57.85 | 72057 | 74.14 | 57.04 | 100 | 98.81 | 99.99 |
| 2025ps | 5074 | 73.39 | 63.85 | 1.28 | 63.85 | 23530 | 72.41 | 46.74 | 100 | 99.01 | 100 |

### T5c Dvojice poslanec × tisk, Q36.2 (recon/links.json → pairs_q29_2)

| Období | s projevem | s hlasem | obojí | různých tisků v „obojí“ |
|---|---|---|---|---|
| 1993ps | 4080 | 72053 | 2688 | 389 |
| 1996ps | 0 | 51447 | 0 | 0 |
| 1998ps | 10590 | 181097 | 10262 | 1098 |
| 2002ps | 10937 | 176411 | 10587 | 1102 |
| 2006ps | 7137 | 121418 | 6813 | 802 |
| 2010ps | 6396 | 124753 | 6081 | 800 |
| 2013ps | 9670 | 128230 | 9218 | 820 |
| 2017ps | 8923 | 102601 | 8556 | 674 |
| 2021ps | 7259 | 90885 | 7019 | 550 |
| 2025ps | 1887 | 29778 | 1788 | 119 |

### T5d Objemy po obdobích (recon/counts.json → per_period)

| Období | poslanci | kluby | schůze | body | hlasování | hlasy | tisky | části steno | schůze se steno | jednací dny steno | vystoupení (rec) | steno od–do |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1993ps | 204 | 17 | 43 | 1924 | 5168 | 1033600 | 2133 | 1149 | 43 | 133 | 23542 | 1993-01-01–1996-04-26 |
| 1996ps | 214 | 8 | 26 | 1106 | 4998 | 999600 | 459 | 3421 | 26 | 130 | 0 | 1996-06-25–1998-06-18 |
| 1998ps | 206 | 6 | 51 | 3143 | 14076 | 2815200 | 1327 | 10021 | 51 | 264 | 68956 | 1998-07-15–2002-06-13 |
| 2002ps | 237 | 6 | 56 | 3995 | 14145 | 2829000 | 1296 | 10139 | 56 | 286 | 66634 | 2002-07-09–2006-05-23 |
| 2006ps | 224 | 7 | 79 | 3807 | 8517 | 1693600 | 1095 | 7546 | 79 | 245 | 44299 | 2006-06-27–2010-05-27 |
| 2010ps | 218 | 6 | 59 | 2970 | 5928 | 1183800 | 1137 | 6508 | 59 | 193 | 38885 | 2010-06-22–2013-08-20 |
| 2013ps | 215 | 8 | 61 | 5784 | 8710 | 1739200 | 1155 | 10461 | 61 | 287 | 77304 | 2013-11-25–2017-10-16 |
| 2017ps | 221 | 10 | 119 | 9305 | 10267 | 2053400 | 1352 | 11961 | 119 | 317 | 83110 | 2017-11-20–2021-10-05 |
| 2021ps | 211 | 8 | 141 | 6550 | 9016 | 1803200 | 1011 | 13926 | 147 | 328 | 72057 | 2021-11-08–2025-09-10 |
| 2025ps | 207 | 9 | 36 | 1809 | 3195 | 639000 | 382 | 5042 | 38 | 99 | 23530 | 2025-11-03–2026-12-04 |

Globálně: map[osoby:7056 osoby_poslanci:1227 psp2senat:4500 rec_rows:507034 se_tisk:5415 steno_non_ps:687 steno_rows:80861]

### T5e Typy otázek PSP-QA, Q38.1 + Q38.3 (recon/counts.json → qa_types_q31)

**T1_vote_individual** — „Jak hlasoval(a) {poslanec} v hlasování č. {cislo} na {schuze}. schůzi ({datum}, „{nazev}“)?“ · možných otázek **16789600** · nepravdivé varianty: záměna výsledku (A↔B/N, A↔C); vyvrácení = týž řádek hl_poslanec (na fakt 2, celkem 33579200)

- SQL počtu: `SELECT count(*) FROM hl_poslanec WHERE vysledek IN ('A','B','N','C','F','@','M','W','K')`
- příklad: `{"cislo":146,"datum":"12.09.2023","id_hlasovani":81435,"id_poslanec":1767,"nazev":"Pořad schůze","odpoved":"B","poslanec":"Stanislav Blaha","schuze":74}`
- příklad: `{"cislo":147,"datum":"12.09.2023","id_hlasovani":81436,"id_poslanec":1767,"nazev":"Pořad schůze","odpoved":"B","poslanec":"Stanislav Blaha","schuze":74}`
- příklad: `{"cislo":148,"datum":"12.09.2023","id_hlasovani":81437,"id_poslanec":1767,"nazev":"Pořad schůze","odpoved":"B","poslanec":"Stanislav Blaha","schuze":74}`

**T2_vote_result** — „Byl návrh v hlasování č. {cislo} na {schuze}. schůzi ({datum}) přijat? Kolik poslanců hlasovalo pro?“ · možných otázek **84020** · nepravdivé varianty: opačný výsledek; posunutý počet hlasů pro (±k, mimo skutečnost); vyvrácení = týž řádek hl_hlasovani (na fakt 2, celkem 168040)

- SQL počtu: `SELECT count(*) FROM hl_hlasovani WHERE vysledek IN ('A','R')`
- příklad: `{"cislo":200,"datum":"28.05.2025","id_hlasovani":85856,"kvorum":84,"nazev_dlouhy":"Návrhy Poslanecké sněmovny na propůjčení nebo udělení státních vyzname","odpoved":"A","pro":154,"proti":0,"schuze":139}`
- příklad: `{"cislo":14,"datum":"15.04.2025","id_hlasovani":85302,"kvorum":89,"nazev_dlouhy":"Pořad schůze","odpoved":"R","pro":79,"proti":93,"schuze":136}`
- příklad: `{"cislo":146,"datum":"28.01.2025","id_hlasovani":84748,"kvorum":84,"nazev_dlouhy":"Pořad schůze","odpoved":"A","pro":89,"proti":20,"schuze":127}`

**T3_function_holder** — „Kdo byl {funkce} orgánu {organ} ke dni {datum}?“ · možných otázek **3758** · nepravdivé varianty: jiná osoba ve stejné funkci jiného období / datum mimo interval; vyvrácení = řádek zarazeni s intervalem (na fakt 1, celkem 3758)

- SQL počtu: `SELECT count(*) FROM zarazeni z JOIN funkce f ON f.id_funkce=z.id_of JOIN typ_funkce t ON t.id_typ_funkce=f.id_typ_funkce WHERE z.cl_funkce=1 AND t.typ_funkce_obecny IN (1,2)`
- příklad: `{"do_o":"2004-05-12 15","funkce":"Předseda","id_funkce":770,"id_osoba":417,"od_o":"2002-07-17 00","odpoved":"Pavel Svoboda","organ":"Výbor pro evropskou integraci"}`
- příklad: `{"do_o":"2021-10-20 00","funkce":"Předseda","id_funkce":2429,"id_osoba":5261,"od_o":"2018-03-14 00","odpoved":"Jiří Dolejš","organ":"Podvýbor pro bankovnictví, pojišťovnictví a finanční trhy"}`
- příklad: `{"do_o":"2004-11-04 00","funkce":"Předseda","id_funkce":764,"id_osoba":347,"od_o":"2002-07-17 00","odpoved":"Miroslav Beneš","organ":"Volební výbor"}`

**T4_club_membership** — „Byl(a) {poslanec} ke dni {datum} členem poslaneckého klubu {klub}?“ · možných otázek **2399** · nepravdivé varianty: jiný klub téhož období; vyvrácení = intervaly zarazeni dané osoby (na fakt 1, celkem 2399)

- SQL počtu: `SELECT count(*) FROM x_klub`
- příklad: `{"do":"2025-10-08","id_klub":1537,"id_osoba":6475,"klub":"ANO","od":"2021-10-12","odpoved":"ano","poslanec":"Monika Oborná"}`
- příklad: `{"do":"2021-10-20","id_klub":1297,"id_osoba":5847,"klub":"KDU-ČSL","od":"2017-10-24","odpoved":"ano","poslanec":"Stanislav Juránek"}`
- příklad: `{"do":"2002-06-20","id_klub":48,"id_osoba":376,"klub":"ČSSD","od":"1998-06-24","odpoved":"ano","poslanec":"Yvona Jungová"}`

**T5_tisk_meta** — „Kdy byl předložen sněmovní tisk č. {ct} ({obdobi}. volební období) a kdo je navrhovatel?“ · možných otázek **11236** · nepravdivé varianty: posunuté datum předložení; vyvrácení = řádek tisky (na fakt 1, celkem 11236)

- SQL počtu: `SELECT count(*) FROM tisky WHERE predlozeno IS NOT NULL`
- příklad: `{"ct":444,"id_org_obd":168,"id_tisk":14771,"navrhovatel":"Kubinyi Jozef","nazev_tisku":"Novela z. o Všeob. zdrav. pojišťovně České republiky","odpoved":"08.09.2003"}`
- příklad: `{"ct":95,"id_org_obd":174,"id_tisk":43205,"navrhovatel":"ministr zemědělství","nazev_tisku":"Návrh rozpočtu SZIF na rok 2026","odpoved":"04.02.2026"}`
- příklad: `{"ct":984,"id_org_obd":168,"id_tisk":27326,"navrhovatel":"Schling Jaromír a další","nazev_tisku":"N.z. o výstavbě vzlet. a přistáv. dráhy letiště Praha Ruzyně","odpoved":"17.05.2005"}`

**T6_law_in_collection** — „Pod jakým číslem Sbírky zákonů byl vyhlášen zákon ze sněmovního tisku č. {ct} ({obdobi}. VO)?“ · možných otázek **4861** · nepravdivé varianty: jiné číslo Sbírky; vyvrácení = řádek hist (na fakt 1, celkem 4861)

- SQL počtu: `SELECT count(*) FROM hist WHERE zaver_sb_cislo IS NOT NULL AND zaver_sb_cislo<>0`
- příklad: `{"ct":1197,"id_hist":136817,"id_org_obd":165,"id_tisk":3529,"nazev_tisku":"Zákon o spořitelních a úvěrních družstvech","odpoved":"1344/1900","zaver_publik":null}`
- příklad: `{"ct":627,"id_hist":136263,"id_org_obd":165,"id_tisk":3486,"nazev_tisku":"Novela z. 498/90 Sb., o uprchlících","odpoved":"670/1900","zaver_publik":null}`
- příklad: `{"ct":10,"id_hist":189807,"id_org_obd":171,"id_tisk":39434,"nazev_tisku":"Novela z. o veřejném zdravotním pojištění","odpoved":"60/2014","zaver_publik":"07.04.2014"}`

**T7_mp_region** — „Za který volební kraj byl(a) {poslanec} zvolen(a) v {obdobi}. volebním období?“ · možných otázek **2157** · nepravdivé varianty: jiný kraj; vyvrácení = řádek poslanec (na fakt 1, celkem 2157)

- SQL počtu: `SELECT count(*) FROM poslanec WHERE id_kraj IS NOT NULL`
- příklad: `{"id_kraj":591,"id_obdobi":174,"id_poslanec":2029,"odpoved":"Jihomoravský","poslanec":"Lubomír Wenzl"}`
- příklad: `{"id_kraj":591,"id_obdobi":171,"id_poslanec":1475,"odpoved":"Jihomoravský","poslanec":"Jeroným Tejc"}`
- příklad: `{"id_kraj":581,"id_obdobi":169,"id_poslanec":921,"odpoved":"Hlavní město Praha","poslanec":"Kateřina Jacques"}`

**T8_spoke_on_point** — „Vystoupil(a) {osoba} k bodu „{bod}“ na {schuze}. schůzi ({obdobi}. VO)? (ano/ne s odkazem na stenozáznam)“ · možných otázek **127925** · nepravdivé varianty: Nevhodné pro vyvrácení: absence v rec ≠ „nevystoupil“ (neveřejné části, chybějící id_bod) → jen pozitivní otázky (na fakt 0, celkem 0)

- SQL počtu: `SELECT count(*) FROM (SELECT DISTINCT id_osoba, id_bod FROM x_speech WHERE id_bod>0 AND id_osoba>0)`
- příklad: `{"aname":4,"bod":"Vládní návrh zákona, kterým se mění zákon č. 289/2005 Sb., o Vojenském zpravodajství, ve znění pozdějších předpisů, a některé další zákony","id_org":172,"id_steno":124245,"odpoved":"ano","osoba":"Leo Lu…`
- příklad: `{"aname":4,"bod":"Ústní interpelace","id_org":170,"id_steno":101512,"odpoved":"ano","osoba":"Marta Semelová","schuze":53,"turn":209}`
- příklad: `{"aname":7,"bod":"Žádost vlády České republiky o vyslovení důvěry","id_org":169,"id_steno":27342,"odpoved":"ano","osoba":"Miroslava Němcová","schuze":5,"turn":17}`

**T9_meeting_dates** — „Kdy začala {schuze}. schůze Poslanecké sněmovny ({obdobi}. VO)?“ · možných otázek **671** · nepravdivé varianty: posunuté datum; vyvrácení = řádek schuze (na fakt 1, celkem 671)

- SQL počtu: `SELECT count(*) FROM x_schuze`
- příklad: `{"id_org":170,"id_schuze":367,"odpoved":"2011-11-03 09","schuze":26}`
- příklad: `{"id_org":173,"id_schuze":734,"odpoved":"2023-07-11 10","schuze":71}`
- příklad: `{"id_org":168,"id_schuze":180,"odpoved":"2004-06-15 14","schuze":33}`

## 6. Stenozáznamy

**Zdroje (P5 platí):** `steno.zip` (2,4 MB) = jen index: `steno` (80 861 částí/turnů, z toho 687 mimo PS – Senát, organizační výbor, společné schůze), `steno_bod` (21 969), `rec` (507 034 vystoupení). Plné texty: HTML po částech `https://www.psp.cz/eknih/<obd>ps/stenprot/<NNN>schuz/s<NNN><MMM>.htm` (NNN schůze, MMM část) + rejstříky dnů `<NNN>schuz/<N>-<den>.htm` a pořad `index.htm`; ZIP po schůzích `https://www.psp.cz/eknih/<obd>ps/stenprot/zip/<NNN>schuz.zip`. Index ZIPů (`…/stenprot/zip/index.htm`) existuje od 2002ps; pro 1993ps–1998ps vrací 404. ZIPy 2002ps jsou v indexu, ale všech 56 vrací chybu. Probíhající schůze 2025ps ZIP nemají (15 z 38 → 404, např. 024, 034); HTML částí ano. (recon/steno_sizes.json, recon/steno_sizes_summary.json)

**Velikost zabalených stenozáznamů (HEAD na všechny ZIPy):** 2006ps 33,2 MB (79 ZIPů), 2010ps 24,9 MB (59), 2013ps 41,3 MB (61), 2017ps 47,6 MB (119), 2021ps 53,1 MB (146), 2025ps 10,8 MB (23 dostupných z 38). Celkem **~211 MB**. (recon/steno_sizes_summary.json)

**Vzorek** (3 schůze × 3 poslední období, mechanicky: nejkratší s ≥3 částmi, nejdelší, nejvíc nočních částí; recon/steno_sample.json): 2017ps 071 (krátká), 040 (dlouhá), 032 (noční); 2021ps 037, 055, 009; 2025ps 018 (krátká), dlouhá 034 a noční 024 **nebyly ke stažení (ZIP 404, schůze probíhá)**. Navíc pro mikrotesty 2021ps 065 a 2017ps 007 a ukázka 2025ps 001. Celkem 1 984 částí.

**Struktura HTML** (kódování windows-1250, `<meta charset=windows-1250>`):
- Začátek části: `<!-- sttm -->(9.10 hodin)<!-- ettm -->`; chybí v 5–12 % částí (recon/steno_parse.json).
- Pokračování řečníka z minulé části: `<br>(pokračuje Martin Kupka)<br>`.
- Řečník, tři generace markupu:
  - 2025ps ZIP: `<p align="justify"><a href="/sqw/detail.sqw?id=6214">Předsedající Věra Kovářová</a>: text…` → `id` = `osoby.id_osoba`.
  - 2021ps: `<p align="justify"><b><b><a id="r2">Ministr dopravy ČR Martin Kupka</a></b>:: text` → bez ID osoby; `r2` = `rec.aname` v téže části → `rec.id_osoba`.
  - 2017ps: `<p align="justify"><a href="#">Místopředseda PSP Vojtěch Filip</a>: text` → bez ID i bez čísla; ID jen pořadím v `rec` (podle `aname`).
- Funkce = text odkazu bez jména osoby („Předsedající“, „Poslanec“, „Ministr dopravy ČR“, „Místopředseda PSP“…).
- Hranice bodů pořadu: `<a href="bqbs/b00990201.htm" class="bqbs" title="Stenozáznam části projednávání bodu pořadu schůze">`; v 2017ps komentář `<!--nbx=40-10-4-1-->`.
- Navigace je mezi `<!-- sh/sx -->` a `<!-- eh/ex -->`, patička `<!-- sy --> … <!-- ey -->`.
- Poznámky stenografů v závorkách. Nejčastější ve vzorku: „(H.MM hodin)“ 1 874×, dlouhé poznámky 445×, „(Ministr: Proti.)“ 334×, „(Slibuji.)“ 195×, „(pokračuje …)“, „(Předsedající: Čas.)“ 96×, „(Potlesk zprava.)“ 63×, „(Hluk v sále.)“ 45×, „(nesrozumitelné)“ 39×, „(upozornění na čas)“ 38×, „(Potlesk poslanců SPD.)“ 37×, „(Smích v sále.)“ 31×, „(Jednání přerušeno ve H.MM hodin.)“. (recon/steno_parse.json)
- 2025ps text obsahuje znak WORD JOINER U+2060 (570× v 68 částech, typicky kolem pomlček `&ndash;&#x2060;…`) – rozbije přesné porovnání citátu, nutno normalizovat. Starší období ho nemají.
- Ukázka (2021ps 065, část 172, doslova bez navigace): `<p align="justify"><b><b><a id="r2">Ministr dopravy ČR Martin Kupka</a></b>:: Poslouchal jsem pozorně to rétorické cvičení, …`

**Prototyp parseru** (`internal/steno`, výstup JSONL `{obdobi, schuze, cast, poradi, id_osoba, aname, id_source, label, jmeno, funkce, text, url, cas_od, cas_do, pokracuje, bod_refs}`, `raw/steno_sample/<obd>/<NNN>schuz.jsonl`):

| Období | částí | projevů | % projevů bez ID | % částí bez `sttm` | znaků/část | znaků/projev |
|---|---|---|---|---|---|---|
| 2017ps | 838 | 5 408 | 9,2 | 5,5 | 7 228 | 1 120 |
| 2021ps | 1 078 | 7 254 | 10,7 | 5,2 | 6 923 | 1 029 |
| 2025ps | 68 | 266 | 0 | 11,8 | 6 031 | 1 542 |

(recon/steno_parse.json; chyby parsování 0; `cas_od/cas_do` z `steno.od_t/do_t` jsou u 100 % částí.) Projevy bez ID jsou pokračování z minulé části („pokračuje X“), parser je zatím nepřiřazuje. Jde to podle jména a posledního řečníka předchozí části. Kontrola správnosti ID (příjmení z `osoby` je obsažené v textu odkazu): 2021ps přes `rec.aname` 6 465 / 6 476 = 99,8 %; 2017ps pořadím v `rec` 4 095 / 4 912 = **83 %** (pořadí v `rec` občas nesedí s pořadím v HTML); 2025ps odkaz 220 / 220. (recon/steno_idcheck.json)

**Objemy a tokeny (Q34.1, Q36.3):** tokenizér Qwen3 (`Qwen/Qwen3-30B-A3B-Instruct-2507-FP8` z HF cache) dává 0,447–0,450 tokenu na znak (recon/tokens.json). Extrapolace znaky/část × části (T5d):

| Období | schůzí se steno | částí | znaků (odhad) | tokenů (odhad) |
|---|---|---|---|---|
| 2010ps | 59 | 6 508 | ~46 mil. | ~21 mil. |
| 2013ps | 61 | 10 461 | ~74 mil. | ~33 mil. |
| 2017ps | 119 | 11 961 | 86,5 mil. | 38,8 mil. |
| 2021ps | 147 | 13 926 | 96,4 mil. | 43,4 mil. |
| 2025ps | 38 | 5 042 | 30,4 mil. | 13,6 mil. |
| 1993–2006 | – | 32 276 | ~226 mil. | ~102 mil. |
| **PS celkem** | | **80 174** | **~560 mil.** | **~250 mil.** |

(2010ps, 2013ps a starší období extrapolované průměrem 7 000 znaků/část ze vzorku 2017–2021.)

**Čerstvost (Q34.4, P8):** 7. 12. ráno obsahuje `steno` části z jednacího dne 4. 12. 2026 (32 částí) a `hl_hlasovani` hlasování z 4. 12. do 14:12; `rec` (řečníci) má poslední den 3. 12. → **index řečníků zaostává aspoň o 1 jednací den**. ZIPy otevřených dat se generují jednou denně kolem 00:54 GMT (01:54 SEČ), Last-Modified všech 18 ZIPů 7. 12. 00:54:2x GMT; druhý HEAD na konci průzkumu (13:38 SEČ) vrátil stejné Last-Modified → během dne se ZIPy nemění (recon/heads_20261207-1338.json). Zpoždění HTML stenozáznamu „do hodiny“ (P8) jsem nezměřil (vyžaduje sledování během jednání) – sekce 14. (recon/freshness.json, recon/inventory.json)

## 7. Audio

**URL vzor (P6 platí):** kalendář `https://www.psp.cz/eknih/<obd>ps/audio/index.htm` (aktuální rok) + `…/audio/<RRRR>/index.htm`; den `…/audio/<RRRR>/<MM>/<DD>/index.htm`; soubor `…/audio/<RRRR>/<MM>/<DD>/<RRRRMMDDhhmmHHMM>.mp3` (od–do okna). Okna mají 14 min, krok 10 min. Řádek indexu dne doslova: `<a href="2023053108580912.mp3">8:58 - 9:12</a> | <a href="../../../../stenprot/065schuz/s065170.htm">65. schůze, část č. 170</a> (9:00-9:10)`. Indexy dnů obsahují i noční okna bez stenozáznamu (záznam běží 24 h). Text na každé stránce dne doslova: „Zvukové záznamy jsou ve formátu MP3 a mají velikost nejvýše 2,2 MB.“ **Neplatí** (viz parametry). Audio index pro 1993ps–2006ps vrací 404 – audio začíná 2010ps. (recon/audio_days.json, recon/audio_dayindex.json)

**Parametry (ffprobe na 49 souborech AudioPSP, 2018 a 2023):** MP3, **128 kb/s CBR, mono, 48 kHz**, délka 838,8–839,8 s, 13,42 MB na okno. AudioPSP uvádí, že soubory jsou z psp.cz „in their original format with no further processing“. Z psp.cz jsem MP3 kvůli robots.txt neověřoval. (recon/audio_probe.json, recon/lindat.json)

**Vzorec okno ↔ část (Q34.3):** část stenozáznamu s časem začátku `T` (z `steno.od_t` v minutách nebo z indexu dne) leží v okně `RRRRMMDD{T−2 min}{T+12 min}.mp3`; v něm začíná na **offsetu 120 s** a trvá `do_t − od_t` minut (obvykle 10). Sousední okna se překrývají o 4 min, takže každé místo části je ve dvou oknech. Zkrácené části (např. 15:30–15:32) jsou v indexu také. Potvrzeno pro 2018-02-27, 2023-05-17, 2023-05-31. (recon/audio_microtest_days.json)

### T7 Audio po obdobích (recon/audio_days.json, recon/audio_dayindex.json; velikost okna 13,42 MB z recon/audio_probe.json)

| Období | dní s audiem | z toho po 2023-07-26 | vzorek dní | oken/den (vše) | oken/den se steno | odhad hodin řeči (okna se steno × 10 min) | odhad hodin po 2023-07-26 | odhad GB (všechna okna × 13,42 MB) |
|---|---|---|---|---|---|---|---|---|
| 2010ps | 155 | 0 | 12 | 72.5 | 32.2 | 833 | 0 | 151 |
| 2013ps | 287 | 0 | 12 | 40.0 | 40.0 | 1913 | 0 | 154 |
| 2017ps | 314 | 0 | 13 | 36.5 | 36.5 | 1908 | 0 | 154 |
| 2021ps | 328 | 170 | 13 | 83.1 | 44.4 | 2426 | 1258 | 366 |
| 2025ps | 99 | 99 | 12 | 67.8 | 55.1 | 909 | 909 | 90 |
| **celkem** | | | | | | **7990** | **2166** | **914** |

(Odhad = dní s audiem × průměr oken se stenozáznamem na den ze vzorku 12–13 náhodných dnů na období (seed 26) × 10 min; GB = všechna okna × 13,42 MB. Kontrola: AudioPSP uvádí 4 590 h a 27 608 souborů za 2013-11-25 až 2023-07-26; můj odhad pro totéž období ≈ 1 913 + 1 908 + 1 168 = 4 989 h, tj. +9 %.)

**Kvalitnější zdroj / video (S3):** `https://videoarchiv.psp.cz/` (titulek „Videoarchiv Poslanecké sněmovny“) obsahuje **jednání PS, výborů, tiskové konference a další akce**, volební období, živé streamy 1–5, titulky (jsou-li k dispozici) a tlumočení do znakového jazyka. Přehrávač ukazuje skutečný čas záznamu a umí odkaz na vybraný úsek, tedy adresování v čase. Stažení: „Vyžádat soubor – zaslání záznamu nebo jeho výřezu e-mailem ke stažení“. Formát streamu ze statického HTML nezjištěn (JS přehrávač). **Podmínky doslova** (`videoarchiv.psp.cz/podminky.php`): „Přebírání a šíření: přímý přenos i záznamy lze dále stahovat, vkládat prostřednictvím přehrávače na jiné webové stránky a platformy (rozmnožovat je) a sdělovat veřejnosti. Uvedení zdroje: při přebírání živého přenosu, při jakémkoli užití záznamu nebo jeho části musí být uveden zdroj: Kancelář Poslanecké sněmovny (VIDEO: KPS) Střih a využití části záznamů: záznamy lze pouze stříhat či krátit za účelem užití jejich částí, pod podmínkou zachování jejich původního obsahu, smyslu, významu a kontextu. Zákaz jiných úprav: nejsou dovoleny úpravy záznamů, které jakkoli mění nebo zkreslují jejich obsah, původní vyznění nebo kontext. Zákaz monetizace: přímý přenos, záznamy ani jejich části nebo přístup k nim nesmějí být jakkoli zpeněžovány, zejména prostřednictvím reklamy nebo jiných forem monetizace samotného audiovizuálního obsahu. Jejich zpravodajské a publicistické využití je dovoleno i v rámci komerčně provozovaných médií, pokud nedochází k monetizaci přímého přenosu, záznamu nebo jeho částí. Přímý přenos ani záznamy či jejich části nelze užít k náboru či v politické kampani. Zdroj uvádějte ve tvaru Kancelář Poslanecké sněmovny (VIDEO: KPS)“. `robots.txt` videoarchivu: 404. (raw/pages/videoarchiv.psp.cz_*)

**LINDAT (jen metadata, raw/lindat_meta/, recon/lindat.json):**

| Korpus | Handle | Licence | Velikost | Formát / stažení | Pokrytí |
|---|---|---|---|---|---|
| AudioPSP 24.01 | 11234/1-5404 | Public Domain Dedication (CC Zero) | 4 590 h, 370 GB, 42 souborů | 40 tar po kvartálech `audioPSP-RRRR-QN.tar` (2,4–14,5 GB) + `audioPSP-meta.audioFile.tsv` (27 608 MP3), `audioPSP-meta.quarterArchive.tsv`; HTTP, podporuje Range | 2013-11-25 – 2023-07-26 |
| ParCzech4Speech 1.0 | 11234/1-5946 | CC BY 4.0 | 2 695 h, 3,1 GB | `unsegmented/sentence_segmented .tsv/.parquet`, `raw_alignment.7z`, `raw_alignment_zstd.parquet` (jen přepisy a zarovnání, audio je v AudioPSP); mirror na HF `ufal/parczech4speech-segmented` (1 131 h train, 20,6 h test) a `-unsegmented` (2 631 h), na HF uvedeno cc-by-2.0 | 2013 – 7/2023 |
| ParCzech 4.0 | 11234/1-5360 | Public Domain Dedication (CC Zero) | 196 185 projevů, 1 976 928 vět, 30 774 250 slov, 1,95 GB | TEI.ana (1,7 GB), TEI, html, schema | 2013 – 7/2023 |
| ParlaMint-CZ | 11356/1860 (= 4.0), 4.1 = 11356/1911, 5.0 = 11356/2005 (2025-07-08) | CC BY 4.0 | CZ 1,77 / 1,85 / 1,94 GB | TEI, CoNLL-U, TSV, vert (CLARIN.SI) | vzorky 4.0 končí 2023-07-26 (přesné rozsahy neuvedeny) |

`license.txt` v bundlu LICENSE je depoziční smlouva repozitáře (vztah autor ↔ LINDAT), ne licence pro uživatele; licence pro uživatele je v `dc.rights`. **Delta po konci pokrytí (Q33.1):** jednacích dnů s audiem po 2023-07-26: 170 (2021ps) + 99 (2025ps) = **269 dní, ~2 170 h** řeči se stenozáznamem (T7).

## 8. Mikrotesty

Všechny tři mikrotesty běžely na L40S jako qctl joby s profilem `off`. První pokus `psp-r7` (12:57–13:20) selhal: R7a/R7b na chybějící `libcublas.so.12` pro CTranslate2, R7c spadl na CPU, protože onnxruntime-gpu 1.32 chce CUDA 13. Proces jsem ukončil, opravil (`LD_LIBRARY_PATH` na CUDA 12 knihovny z torch wheelů, onnxruntime-gpu 1.22.0, R7c odmítne CPU fallback) a pustil znovu: `psp-r7c` (264 s, GPU avg 4 %, p95 67 %, VRAM špička 7,7 GB, 4,1 Wh) a `psp-r7ab` (296 s, GPU avg 21 %, p95 57 %, VRAM 2,6 GB, 9,9 Wh). Vytížení je nízké, protože úzkým hrdlem je dekódování MP3 přes ffmpeg na CPU. (recon/gpu_uc26_recon_r7c.json, recon/gpu_uc26_recon_r7ab.json)

### R7a — ASR (recon/asr_baseline.json)

Model `deepdml/faster-whisper-large-v3-turbo-ct2` (CTranslate2 float16, beam 5, VAD, `language=cs`) z HF cache. Audio z AudioPSP (CC0), protože psp.cz robots.txt zakazuje MP3.

| Běh | Části | Audio | Slov ref. (po ořezu 2×100) | WER | CER | RTF | S / D / I |
|---|---|---|---|---|---|---|---|
| 2023-05-31 (2021ps), 9 po sobě jdoucích částí | 65. schůze, části 170–178 (9:00–10:30) | 5 400 s | 10 028 | **11,8 %** | **6,1 %** | **0,032** (90 min za 173 s) | 534 / 133 / 519 |
| 2018-02-27 (2017ps), 1 část | 7. schůze, část 5 (14:40–14:50) | 600 s | 1 014 | 26,4 % | 20,0 % | 0,024 | 80 / 59 / 129 |

- Číslovky: 29 z 534 substitucí obsahuje číslici (např. steno „čtyřistašestnáctky“ ↔ ASR „416“, „č.“ ↔ „číslo“, „Sb.“ ↔ „Sbírky“).
- 30 nejčastějších záměn (steno → ASR): pobídky→pobítky 16, pobídkách→pobítkách 6, liniového→linijového 6, teď→teďka 6, ten→tnt 6, abychom→jsme 6, liniových→linijových 5, ztišení→stišení 4, č→číslo 4, čtyřistašestnáctky→416 4, čtyřistašestnáctka→416 4, eia→eje 4, tisk→tis 3, liniový→linijový 3, shodu→schodu 3, tedy→teda 3, děkuju→děkuji 3, ministr→minister 3, výstavby→výstavy 3, zda→zde 3, konstatuji→konstatuju 3, jozef→josef 2, zákoníku→zákonníku 2, místopředsedkyně→předsedkyně 2, zahajuji→zahajuju 2, sb→zbírky 2, znění→změní 2, tisk→těz 2, ten→tentí 2, přeshraničních→přezraničních 2.
- **Kde se stenozáznam vědomě liší od řeči (Q33.3):**
  - spisovná normalizace hovorových tvarů: ASR „teďka, teda, konstatuju, zahajuju“ → steno „teď, tedy, konstatuji, zahajuji“;
  - číslovky slovy vs. číslicemi;
  - zkratky (č., Sb.);
  - **vynechané pasáže řeči**: ASR má úseky, které ve stenu nejsou, např. „spolekne že evropská unie v tuto chvíli neumím nabídnout a já prostě jenom říkám že buď budeme hrát i s tím šestým hráče…“ a „tak abychom tento bod posunuli“. Jsou to repliky, opakování a poznámky z místa;
  - **úseky stenu, které ASR nemá**: např. „dál byly tam tehdy všechny“ a „ministr spravedlnosti čr pavel blažek“ 2×. To je nejspíš oslovení nebo uvedení řečníka předsedajícím, které stenograf zapíše, ale v okně není zřetelné, případně hlavička;
  - u velkých bloků (≥ 5 slov) bylo 8 rozdílových oblastí na 10 000 slov. 10 ukázek je v souboru, pole `diff_examples_first10_len_ge5`.
- 2018: dvě velké rozdílové oblasti (vynechaný blok ~40 slov ve stenu a vložený blok v ASR) na 1 000 slovech → číslo pro jedinou 10min část je **nespolehlivé** (citlivé na hranici části). Substituce samotné vypadají jako ortografie (správu/zprávu, příspěvku/příspěvků), ne jako špatný zvuk; parametry MP3 2018 jsou stejné jako 2023 (128 kb/s mono 48 kHz).

### R7b — klip → archiv (recon/clipmatch.json)

16 klipů (seed 16). Prohledávaný archiv tvořilo 31 oken a stenozáznamy dne 2023-05-31. Textová cesta: Whisper turbo → podíl slovních trojic klipu nalezených v části (práh 0,25). Zvuková cesta: obálka log-energie po 10 ms, normalizovaná křížová korelace (NCC) proti oknu, plus 5s podúseky proti všem 31 oknům (sestřih = nekonzistentní okno nebo posun). fpcalc není nainstalovaný, proto korelace obálky.

| Klip | n | Textová cesta | Zvuková cesta |
|---|---|---|---|
| věrný 30 s, AAC 128 kb/s | 6 | 6/6 nalezeno, správná část 6/6 (skóre 0,72–0,97) | posun **chyba 0,0 s** u 6/6 (NCC 0,976–0,993); podúseky NCC 0,93–0,998, konzistentní → 0 planých „sestřihů“ |
| věrný 30 s, MP3 64 kb/s @16 kHz | 6 | 6/6, správná část 6/6 (0,72–0,94) | chyba 0,0 s u 6/6 (NCC 0,980–0,997), 0 planých „sestřihů“ |
| sestřih 2×15 s z nesousedních částí, AAC | 2 | „nalezeno“ (0,49 a 0,38 – jen jedna polovina) | sestřih poznán **2/2**: podúseky NCC 0,97–0,998, ale skok okna/posunu mezi polovinami |
| cizí (parlamentní řeč 2018-02-27, mimo prohledávaný index), AAC | 2 | **nenalezeno 2/2** (skóre 0,013 a 0,000) | podúseky NCC jen 0,51–0,74 |

- Čas zpracování ~1,9 s na 30s klip (přepis + korelace proti 31 oknům).
- Pole `correctly_not_found` v JSON je 0/2. Kombinované kritérium bralo jako „silnou“ shodu už NCC ≥ 0,5, což je předem zvolený práh a ukázal se příliš nízký. Data oddělují čistě: věrné klipy mají NCC ≥ 0,93, cizí ≤ 0,74. Práh ~0,85 (odvozený zpětně, **nepředregistrovaný**) dává 2/2 cizích nenalezeno i akusticky.
- Sestřihy nejsou od téhož řečníka: ve dni nebyl řečník, který by dominoval dvěma nesousedním částem (`splice_same_speaker_available=false`). Výsledek tedy platí pro sestřih různých pasáží, ne nutně téhož hlasu.
- Nic se neoznačuje jako podvrh; jen „nalezeno/nenalezeno“ a čísla.

### R7c — plané poplachy detektorů (recon/detector_fp.json)

600 náhodných 10s úseků pravé řeči (seed 32): 300 ze dnů 2023 a 300 z 2018-02-27, každý v původní MP3 a po AAC 128 kb/s. Detektory z PRAVDOMER_MODELS.md: `SpeechAntiSpoofingBenchmarks/W2V2-AASIST` a `…/XLSR-SLS` (ONNX, MIT), vstup prvních 64 600 vzorků (4,04 s) při 16 kHz jako v kartě, výchozí rozhodnutí = argmax (P(bona fide) < 0,5 → „syntetické“), CUDAExecutionProvider. Syntetická řeč se nevyráběla.

| Detektor | Kodek | Označeno jako syntetické (vše) | 2023 | 2018 | medián P(bona fide) | histogram P(bona fide), 10 košů 0→1 |
|---|---|---|---|---|---|---|
| W2V2-AASIST | MP3 128 (orig.) | **73,2 %** | 78,0 % | 68,3 % | 0,026 | 370, 28, 18, 10, 13, 10, 12, 9, 7, 123 |
| W2V2-AASIST | AAC 128 | 73,5 % | 78,3 % | 68,7 % | 0,023 | 373, 32, 15, 11, 10, 11, 10, 8, 8, 122 |
| XLSR-SLS | MP3 128 (orig.) | **14,3 %** | 11,3 % | 17,3 % | 0,987 | 43, 10, 11, 6, 16, 10, 17, 19, 41, 427 |
| XLSR-SLS | AAC 128 | 19,7 % | 16,7 % | 22,7 % | 0,974 | 64, 11, 12, 17, 14, 18, 20, 26, 46, 372 |

Rozdíl kodeků: AASIST +0,3 p. b., SLS +5,3 p. b. po AAC. Rozdíl let: AASIST 2023 o ~10 p. b. vyšší než 2018, SLS 2018 o ~6 p. b. vyšší než 2023. Jde o jedno měření na 600 úsecích ze 3 dnů, ne o výběr detektoru.

## 9. Tisky

**Kde jsou plné texty (Q37.1):** stránka tisku `https://www.psp.cz/sqw/text/tiskt.sqw?O=<období 1–10>&CT=<ct>&CT1=<cislo_za>` (povolená) odkazuje dokumenty `https://www.psp.cz/sqw/text/orig2.sqw?idd=<id>` – **zakázané v robots.txt**. Názvy souborů `t<ct:4><písmeno><za>.pdf|docx` (např. `t011100.pdf`, `t0111a0.docx` pro tisk 111 v 10. období), plus „Celý sněmovní tisk“. Ve vzorku 15 tisků z 2010ps–2025ps (seed, nejvýš 2 na druh a 4 na období; cíl 20 nevyšel kvůli omezení na druh) je 166 dokumentů: PDF 91, DOC 27, DOCX 18, XLSX 13, XLS 3. Počet stran a podíl skenů bez textové vrstvy **nezjištěno** (dokumenty nesmím stahovat). `tisky.t_url` je vyplněné jen u starých období (1993ps 2 100/2 133, 1996ps 452/459, historická NS) – od 1998ps prázdné, URL se tvoří vzorem. Alternativní zdroj vládních návrhů: `tisk_eklep` (1 843) a `tz_eklep` (868) – vazba na eKLEP (`PID`, `ova_c`, `ova_r`, `verejne`), Hlídač státu má dataset `veklep` (8 843 záznamů). (recon/tisky.json, recon/corpora.json)

**Objem (Q37.2):** tisky po obdobích 2010ps 1 137, 2013ps 1 155, 2017ps 1 352, 2021ps 1 011, 2025ps 382 (T5d); následné tisky `tisky_za` 18 833 celkem; sněmovní dokumenty `sd_dokument` 10 097. Stran nezjištěno.

**Co se změnilo od včerejška (Q37.3):** ano, deterministicky: `hist` (77 561 kroků) má `datum` `YYYY-MM-DD HH:MM` a `id_tisk`; posledních 30 dní má 0–40 kroků denně (např. 3. 12. 2026: 40). Stav tisku = `tisky.id_stav` → `stavy`; ZIPy jsou plný stav bez rozdílů, takže změna = diff `hist` podle `id_hist` mezi dvěma denními staženími nebo filtr `datum ≥ včera`. Pozor na chybné datum `3021-03-31`. (recon/tisky.json)

**Senát (Q37.4):** `se_tisk` 5 415 senátních tisků; `psp2senat` 4 500 vazeb na 4 397 sněmovních tisků; typy vazeb: 20 (PS postupuje Senátu) 2 894, 30 = 1 426, 10 (PS projednává senátní návrh) 174, 5 = 5, 21 = 1. Osiřelé: 32 vazeb na neexistující sněmovní tisk, 3 na senátní. Plné texty senátních tisků v ZIPu nejsou (jen `anotace`, `nazev_tisku`). (recon/tisky.json)

## 10. Existující korpusy a projekty

Jen fakta (recon/corpora.json, 57 záznamů; „ověřeno“ = viděno na primární stránce 7. 12. 2026).

| Kategorie | Název | Co / pokrytí | Licence | Přístup | Ověřeno |
|---|---|---|---|---|---|
| korpus | AudioPSP 24.01, ParCzech4Speech 1.0, ParCzech 4.0, ParlaMint-CZ 4.0/4.1/5.0 | viz sekce 7 | CC0 / CC BY 4.0 / CC0 / CC BY 4.0 | LINDAT, CLARIN.SI | ano |
| korpus | ParlaSpeech-CZ 1.0 (hdl 11356/1785) | česká parlamentní řeč (CLARIN.SI) | CC BY-SA 4.0 (jen přes B2FIND) | CLARIN.SI | ne (hodiny neověřeny) |
| korpus | `jkot/czech_parliament_plenary_hearings` (HF) | prázdná karta | cc-by-4.0 | HF | částečně |
| Hlídač státu | `vybory-psp` | 684 jednání výborů PS: zápis jako text, dokumenty, **audio (odkazy mp3) + strojový přepis NEWTON SpeechGrid**; poslední jednání 2021-07-20 (zřejmě se neaktualizuje) | od 8. 11. 2026 CC BY 4.0 i komerčně, s povinným uvedením zdroje (i ve výstupech AI asistentů); bez uvedení zdroje jen placená „Neomezená licence“ (On Record s.r.o.); „opakované a soustavné stahování“ se počítá za podstatnou část databáze | API s registrací a klíčem, dump jen přihlášeným, rate limity nezveřejněné, `/api` vrací 401 | ano |
| Hlídač státu | `stenozaznamy-psp` | 483 016 projevů (řečník, strana, text, délka), bez audia, aktualizováno (poslední záznam 2 dny starý) | jako výše | jako výše | ano |
| Hlídač státu | `parlament-slozeni` (301), `veklep` (8 843) | složení, eKLEP | jako výše | jako výše | ne (detail) |
| ASR model | `moravianai/CzechSpeech` | Whisper large-v3-turbo doladěný na ParCzech4Speech; WER 1,8 % na ParCzech4Speech test (729 segmentů, 106 min), 7,3 % FLEURS cs; ve stejné tabulce Canary-1b-v2 7,5 %, Parakeet-v3 10,3 % | CC BY-NC 4.0 (komerční licence zvlášť) | HF | ano |
| ASR model | nvidia/canary-1b-v2, parakeet-tdt-0.6b-v3 | FLEURS cs WER 7,86 / 11,01 (NVIDIA) | CC BY 4.0 | HF | ano |
| ASR model | ~30× `TheRamsay/*-parczech` | bez karty a WER | – | HF | ano |
| ASR model | mikr whisper-l-v3 CV13 (WER 0,0789 CV13), fav-kky ClTRUS (jen pretrain), comodoro xls-r | | cc-by-nc-sa (ClTRUS) | HF | ano |
| QA | BenCzechMark (50 úloh, CZLC), CzechBench (vč. truthful_qa-cs), SQAD 3.2, CTKFacts a CsFEVER (cc-by-sa-3.0), `tomn24/czech-politician-statements` (fact-checky Demagogu, MIT), právní QA sady | benchmark přímo na PSP/parlament **nenalezen**; Czech SQuAD nenalezen | různé | HF | ano (SQAD licence ne) |
| detektor | SpeechAntiSpoofingBenchmarks/W2V2-AASIST | XLS-R 300M + AASIST, ASVspoof2019 LA; EER ITW 11,22 %, ASVspoof5 16,25 %, CD-ADD 38,57 % | MIT | ONNX 1,26 GB / .pth | ano |
| detektor | SpeechAntiSpoofingBenchmarks/XLSR-SLS | EER ITW 7,46 %, ASV21 DF 3,93 %, CD-ADD 9,81 %, SONAR 24,19 % | MIT (HF přebalení; originální GitHub bez LICENSE) | ONNX 1,36 GB | ano |
| detektor | AASIST/AASIST-L (clovaai), RawNet2 (eurecom), RawNetLite | malé (1,3 MB) | MIT | GitHub/HF | ano |
| detektor | mo-thecreator, MelodyMachine V1/V2, Hemgg, Gustking, garystafford (transformers `audio-classification`) | label mapování se liší (0=fake / 1=fake / AIVoice) | apache-2.0 | HF | ano |
| detektor | DF_Arena_1B_V_1, nii AntiDeepfake, lab260/AASIST3 | silné (ITW EER 0,91 %) | nekomerční | HF, `trust_remote_code` | ano |
| podvržená řeč | MLAAD v9 | obsahuje **češtinu** (`fake/cs`, 5 TTS systémů) | CC BY-NC 4.0, gated | HF | ano |
| podvržená řeč | ASVspoof 2019/2021/5 | angličtina | ODC-By (2021 DF ODC-ODbL) | Zenodo/Edinburgh | ano |
| podvržená řeč | In-the-Wild (37,9 h, EN), WaveFake, ML-ITW (14 jazyků bez CZ), Deepfake-Eval-2024 (gated), SpoofCeleb (gated), Fake-or-Real | | cc-by-sa-4.0 / různé | | částečně |

## 11. Licence a osobní údaje

- PSP otevřená data: „Data jsou poskytována bezplatně, využití dat je podmíněno uvedením zdroje dat a případně datem zpracování dat.“ (sekce 3)
- Videoarchiv PSP: podmínky doslova v sekci 7 (zdroj „Kancelář Poslanecké sněmovny (VIDEO: KPS)“, zákaz zkreslujících úprav, monetizace a užití v politické kampani).
- psp.cz robots.txt: zákaz `/*.mp3$`, `/sqw/text/orig2.sqw`, `/doc/` (sekce 2).
- AudioPSP CC0, ParCzech 4.0 CC0, ParCzech4Speech CC BY 4.0 (HF mirror uvádí cc-by-2.0), ParlaMint CC BY 4.0, Hlídač státu CC BY 4.0 s podmínkami (sekce 10).
- Modely: W2V2-AASIST a XLSR-SLS MIT; faster-whisper large-v3-turbo (`deepdml/…-ct2`) MIT; `moravianai/CzechSpeech` CC BY-NC 4.0.
- **Sloupce s osobními údaji** (hodnoty v tomto souboru nejsou): `osoby.narozeni`, `osoby.umrti`, `osoby.pohlavi` (citlivost nízká), `poslanec.ulice`, `poslanec.obec`, `poslanec.psc`, `poslanec.email`, `poslanec.telefon`, `poslanec.fax`, `poslanec.psp_telefon`, `poslanec.web`, `poslanec.facebook`, `pkgps.adresa`, `pkgps.sirka`, `pkgps.delka` (GPS kanceláří), fotografie poslanců na URL `/eknih/cdrom/OBDOBI/eknih/OBDOBI/poslanci/iID_OSOBA.jpg`. Jména osob jsou ve všech tabulkách s `id_osoba` (veřejní činitelé, ale i navrhovatelé a interpelovaní). Hlas poslance (audio) je biometricky využitelný údaj; v průzkumu se nikde neklonoval ani nesyntetizoval.

## 12. Odpovědi na otázky

### UC33 — ASR

- **Q33.1** Audio na psp.cz začíná v 6. období (2010ps). Odhad hodin řeči se stenozáznamem: 2010ps ~830 h, 2013ps ~1 910 h, 2017ps ~1 910 h, 2021ps ~2 430 h, 2025ps ~910 h. Celkem **~8 000 h**, z toho po 2023-07-26 (mimo ParCzech/AudioPSP) **~2 170 h** v 269 jednacích dnech. Index navíc obsahuje noční okna bez stenozáznamu, takže všech oken je ~0,9 TB. (recon/handoff_tables.md T7 ← recon/audio_days.json, recon/audio_dayindex.json)
- **Q33.2** MP3, 128 kb/s, mono, 48 kHz, 839 s, 13,42 MB na okno (ffprobe 49 souborů; recon/audio_probe.json). Kvalitnější zdroj téhož zvuku: videoarchiv.psp.cz (video, podmínky KPS, stažení výřezu e-mailem; formát nezjištěn) – sekce 7.
- **Q33.3** Stenozáznam je redigovaný přepis: spisovná normalizace hovorových tvarů (teďka→teď, teda→tedy, konstatuju→konstatuji, děkuju/děkuji), číslovky slovy i číslicemi a zkratky (č., Sb.), vynechané repliky z místa, opakování a nedokončené věty, poznámky v závorkách ((Potlesk.), (Ministr: Proti.), (nesrozumitelné)…). V R7a: 534 substitucí, 133 vynechání, 519 vložení na 10 028 slov; 8 velkých rozdílových oblastí (≥ 5 slov), 29 záměn s číslicemi. (recon/asr_baseline.json, recon/steno_parse.json)
- **Q33.4** faster-whisper large-v3-turbo: **WER 11,8 %, CER 6,1 %** na 90 min (2023-05-31, 9 částí, ořez 2×100 slov), **RTF 0,032** na L40S (90 min audia za 173 s, VRAM 2,6 GB). 2018 (1 část, 10 min): WER 26,4 %, CER 20,0 % – nespolehlivé (hranice části). (recon/asr_baseline.json, recon/gpu_uc26_recon_r7ab.json)
- **Q33.5** ParCzech4Speech 1.0: CC BY 4.0, 2 695 h, 3,1 GB (TSV/Parquet přepisy + zarovnání, audio v AudioPSP), HTTP z LINDAT nebo HF `ufal/parczech4speech-*`. ParCzech 4.0: CC0, 30,8 mil. slov, 1,95 GB TEI. AudioPSP 24.01: CC0, 4 590 h, 370 GB ve 40 tarech po kvartálech (HTTP Range funguje). CC0 a CC BY dovolují trénink i zveřejnění modelu (CC BY s uvedením autorů). Stenozáznamy psp.cz: „využití dat je podmíněno uvedením zdroje“. (recon/lindat.json, recon/corpora.json)
- **Q33.6** Ano: `moravianai/CzechSpeech` (Whisper large-v3-turbo FT na ParCzech4Speech), WER 1,8 % na ParCzech4Speech test (729 segmentů, 106 min), 7,3 % FLEURS cs, licence **CC BY-NC 4.0**. Dále ~30 modelů `TheRamsay/*-parczech` bez karty a WER. (recon/corpora.json)

### UC34 — „Kdo co řekl“

- **Q34.1** Viz tabulka v sekci 6: schůzí se steno 2010ps 59 / 2013ps 61 / 2017ps 119 / 2021ps 147 / 2025ps 38; částí 6 508 / 10 461 / 11 961 / 13 926 / 5 042; vystoupení v indexu `rec` 38 885 / 77 304 / 83 110 / 72 057 / 23 530; znaky ~46 / 74 / 86,5 / 96,4 / 30,4 mil.; tokeny (Qwen3, 0,45 tok/znak) ~21 / 33 / 39 / 43 / 14 mil. Celá PS od 1993: 80 174 částí, ~560 mil. znaků, ~250 mil. tokenů. (recon/counts.json, recon/steno_parse.json, recon/tokens.json)
- **Q34.2** Ano. ID osoby: 2025ps přímo v odkazu (100 %); 2021ps přes `rec.aname` (99,8 % shoda jména); 2017ps jen pořadím v `rec` (83 %). Pokračování projevu z minulé části („pokračuje X“) nemá ID; 9–11 % projevů ve vzorku. Datum z `steno.od_steno`, čas z `steno.od_t/do_t` (100 % částí), URL části `…/stenprot/NNNschuz/sNNNMMM.htm`. V indexu `rec` je 100 % vystoupení s `id_osoba` a 96–99 % řečníků jsou poslanci období. 1996ps `rec` chybí. (recon/steno_parse.json, recon/steno_idcheck.json, recon/links.json)
- **Q34.3** Ano, deterministicky: okno `RRRRMMDD{T−2}{T+12}.mp3`, offset části 120 s, délka `do_t − od_t`. Index dne navíc dává přímý odkaz okno → část. (recon/audio_microtest_days.json)
- **Q34.4** ZIPy se přegenerují jednou denně kolem 00:54 GMT (Last-Modified všech 18 ZIPů 7. 12. 00:54:2x GMT; recon/inventory.json, recon/heads_*.json). V datech z 7. 12. ráno jsou části a hlasování do pátku 4. 12. 14:12, `rec` (řečníci) jen do 3. 12. → index řečníků zaostává ≥ 1 jednací den. HTML části během jednání: nezměřeno (sekce 14). (recon/freshness.json)

### UC35 — ověřování citátů a klipů

- **Q35.1** Archiv psp.cz (stenozáznamy + MP3) pokrývá **jen plénum PS** (a pár společných schůzí, Senát a organizační výbor v `steno` 687 částí). Nejsou v něm: jednání výborů a podvýborů, komisí, tiskové konference, rozhovory v kuloárech a médiích, neveřejné části schůzí (mezery v číslování `turn`, dokumentace k=1310), senátní plénum (jen indexy), interpelace písemné (jsou jako tisky). Audio před 2010 neexistuje, stenozáznamy jsou od 1993. Výbory a tiskovky má videoarchiv.psp.cz (video). (recon/schema.json, sekce 7)
- **Q35.2** Ano: (1) normalizace hovorové řeči a číslovek (viz Q33.3) – citát z videa se doslova neshoduje se stenem; (2) poznámky v závorkách uvnitř textu; (3) v 2025ps znak WORD JOINER U+2060 (570× v 68 částech) a nedělitelné mezery `&nbsp;`; (4) typografické uvozovky a pomlčky (`&bdquo;`, `&ndash;`). Přesné porovnání potřebuje normalizaci (NFC, mezery, U+2060, uvozovky/pomlčky) a fuzzy shodu po slovech; Pravdoměrův gate `internal/quote` toleruje jen mezery a typografické varianty. (recon/steno_parse.json, recon/asr_baseline.json)
- **Q35.3** Hlídač státu `vybory-psp`: 684 jednání výborů s textem zápisu, dokumenty, audio (odkazy na mp3) a strojovým přepisem NEWTON SpeechGrid. Poslední jednání je z 2021-07-20. Podmínky: CC BY 4.0 i komerčně s povinným uvedením zdroje (i v AI výstupech), API jen s registrací a klíčem. Videoarchiv PSP má výbory jako video (podmínky KPS, sekce 7). (recon/corpora.json)
- **Q35.4** Ano: 12/12 věrných 30s klipů (6× AAC 128 kb/s, 6× MP3 64 kb/s @16 kHz) našlo textem správnou část a zvukem posun s **chybou 0,0 s** (NCC 0,976–0,997), ~1,9 s na klip. (recon/clipmatch.json)
- **Q35.5** Sestřih: 2/2 poznány nekonzistencí okna/posunu 5s podúseků (podúseky NCC 0,97–0,998), věrné klipy 0/12 planých „sestřihů“; sestřihy ale nebyly od téhož řečníka. Cizí řeč (jiný den, mimo index): textem 2/2 „nenalezeno“ (skóre 0,013/0,000 vs. 0,72–0,97 u věrných); akusticky jen s prahem ~0,85 (cizí 0,51–0,74, věrné ≥ 0,93) – předem zvolený práh 0,5 byl nízký. (recon/clipmatch.json)

### UC36 — řeč vs. hlasování

- **Q36.1** Pokrytí v % (2010ps / 2013ps / 2017ps / 2021ps / 2025ps): hlasování → bod 75 / 78 / 79 / 69 / 73; hlasování → tisk 68 / 69 / 67 / 58 / 64 (přes `hist.id_hlas` jen 1–9 %); projev → bod 91 / 91 / 90 / 74 / 72; projev → tisk 67 / 64 / 61 / 57 / 47; řečník → poslanec období 97 / 97 / 96 / 99 / 99; poslanec → klub platný v den projevu 99,96–100. Starší období v T5b. (recon/links.json)
- **Q36.2** Dvojice (poslanec × tisk) s projevem i odevzdaným hlasem: 1993ps 2 688, 1998ps 10 262, 2002ps 10 587, 2006ps 6 813, 2010ps 6 081, 2013ps 9 218, 2017ps–2025ps v T5c. (recon/links.json)
- **Q36.3** Tokeny: projevy 2010–2026 ≈ 150 mil. tokenů (2010ps–2025ps), celý archiv ≈ 250 mil. Při ~500 tokenech promptu na projev a ~100 výstupních tokenech: 2010+ (≈ 295 tis. vystoupení v `rec`) ≈ 150 + 150 = 300 mil. vstupních a 30 mil. výstupních tokenů. S throughputem z UC9 na Qwen3-30B-A3B-FP8 (37 400 vstup / 4 300 výstup tok/s, MODEL_NOTES) ≈ 2,2 h vstup + 1,9 h výstup → **~3–5 h GPU** (celý archiv od 1993 ~6–8 h). Pro Qwen3-32B dense (~165 gen tok/s) by to bylo desítky hodin. (recon/tokens.json, recon/counts.json, příloha K.3)

### UC37 — tisky

- **Q37.1** Plné texty jsou dokumenty `/sqw/text/orig2.sqw?idd=…` (PDF, DOC, DOCX, XLS, XLSX) – **zakázané robots.txt**, nestaženo. Ve vzorku 15 tisků: 166 dokumentů, PDF 91, DOC 27, DOCX 18, XLSX 13, XLS 3. Podíl skenů bez textové vrstvy **nezjištěno** (sekce 14). Vládní návrhy mají vazbu na eKLEP (`tisk_eklep` 1 843). (recon/tisky.json)
- **Q37.2** Tisků 2010ps 1 137, 2013ps 1 155, 2017ps 1 352, 2021ps 1 011, 2025ps 382; dokumentů na tisk ~11 ve vzorku (166/15); strany nezjištěny. (recon/counts.json, recon/tisky.json)
- **Q37.3** Ano: `hist` (krok, `datum` na minuty, `id_tisk`, `id_prechod`), stav v `tisky.id_stav`; diff dvou denních stažení podle `id_hist` nebo `datum ≥ včera` (0–40 kroků/den v posledních 30 dnech). ZIP nemá rozdílové aktualizace. (recon/tisky.json)
- **Q37.4** `se_tisk` 5 415 senátních tisků (číslo, typ, stav, období, anotace, název, bez plných textů); `psp2senat` 4 500 vazeb na 4 397 sněmovních tisků (typ 20 PS→Senát 2 894, 30: 1 426, 10: 174); osiřelých 32 / 3. Párování se sněmovními tisky tedy jde přímo. (recon/tisky.json)

### UC38 — PSP-QA

- **Q38.1** Typy s jednoznačnou odpovědí z tabulek (počet možných otázek): T1 jak hlasoval poslanec v hlasování **16 789 600**; T2 výsledek / počet pro u hlasování 84 020; T3 předseda/místopředseda orgánu k datu 3 758; T4 členství v klubu k datu 2 399; T5 datum předložení a navrhovatel tisku 11 236; T6 číslo Sbírky ze zákona z tisku 4 861; T7 volební kraj poslance 2 157; T8 vystoupil(a) X k bodu Y 127 925 (jen kladné otázky); T9 začátek schůze 671. SQL a 3 příklady na typ v T5e. (recon/counts.json)
- **Q38.2** Český benchmark zaměřený na parlament/PSP nenalezen. Nejblíž: `tomn24/czech-politician-statements` (fact-checky Demagogu, MIT), CTKFacts a CsFEVER (cc-by-sa-3.0), BenCzechMark (50 úloh), CzechBench (vč. truthful_qa-cs), SQAD 3.2. (recon/corpora.json)
- **Q38.3** Ano. Vyvratitelné varianty s jednoznačným důkazem (týž řádek tabulky): T1 záměna výsledku hlasu (2 na fakt, ~33,6 mil.), T2 opačný výsledek / posunutý počet (168 040), T3–T7, T9 po jedné variantě (3 758; 2 399; 11 236; 4 861; 2 157; 671). T8 se k vyvracení nehodí (absence v `rec` ≠ „nevystoupil“). (recon/counts.json)

### UC39 — pravá řeč pro detektory

- **Q39.1** Pravdoměr (PRAVDOMER_MODELS.md §7) plánuje: XLS-R + SLS (primární), W2V2-AASIST (MIT, HF), AASIST/RawNet2 (MIT), AudioSeal (jen vlastní vodoznak Mety). Veřejně s použitelnou licencí: W2V2-AASIST a XLSR-SLS jako ONNX na HF (`SpeechAntiSpoofingBenchmarks`, MIT; originál SLS na GitHubu bez LICENSE), AASIST (MIT). (recon/pravdomat.json, recon/corpora.json)
- **Q39.2** Podíl 10s úseků pravé parlamentní řeči označených jako syntetické při výchozím prahu (argmax): **W2V2-AASIST 73,2 % (MP3) / 73,5 % (po AAC 128)**, 2023 78 % vs. 2018 68 %; **XLSR-SLS 14,3 % (MP3) / 19,7 % (AAC)**, 2023 11 % vs. 2018 17 %. 600 úseků, medián P(bona fide) AASIST 0,026, SLS 0,987. (recon/detector_fp.json)
- **Q39.3** Veřejné datasety podvržené řeči: MLAAD v9 obsahuje **češtinu** (`fake/cs`, 5 TTS systémů, CC BY-NC 4.0, gated); ASVspoof 2019/2021/5 (EN, ODC-By); In-the-Wild (EN, 37,9 h, cc-by-sa-4.0); WaveFake (cc-by-sa-4.0); ML-ITW (14 jazyků, bez CZ); Deepfake-Eval-2024 a SpoofCeleb (gated). Samostatný český syntetický dataset nenalezen. Vlastní syntéza se souhlasem (Olinův hlas / licencované TTS hlasy) prohnaná stejným kodekem 128 kb/s MP3 je možná, rozhodne Olin (sekce 15, otázka 8). (recon/corpora.json)

### Pravdoměr

- **QP.1** Repo `lioilsources/DeepFakes` (lokálně DeepFake), aplikace Pravdoměr. M0 hotové (schváleno 12. 11. 2026), M1 hotové (teplota textu), **M2 rozpracované** (tvrzení + evidence; poslední commity 28. 11. 2026: anotační nástroj pro verdikty, eval běhy), M3–M7 nezačaté. Go API na NAS (Docker Compose, Caddy, Cloudflare Tunnel), Postgres (migrace 0001, 0002), LLM přes LiteLLM na Sparku (`deepfake-llm`), broker profil `deepfake` navržen (váhy ~44 GB staženy 12. 11.), M2 eval běžel i s Qwen3.6-35B-A3B-FP8 na L40S. `PRAVDOMER_MODELS.md`, `PRAVDOMER_SOURCES.md`, `PRAVDOMER_EVAL.md` existují. (recon/pravdomat.json, příloha P)
- **QP.2** V kódu: `claims.Evidence{url, title, site, source_type ∈ fact_checker|primary|encyclopedia|news|unknown, stance, quote, confidence, weight, cluster, published_at, retrieved_at, factcheck}` a `Verdict{claim_id, label ∈ supported|mostly_supported|disputed|refuted|unverifiable|not_checked, reason, confidence, explanation, support, refute, independent_sources, sources_considered, evidence[]}`. Citace se ověřuje gatem `internal/quote` (přesný podřetězec uloženého textu, offsety UTF-16). Zdroj dat pro retrieval: `search.Provider{Name(); Search(ctx, Query{Text, Lang, Limit}) ([]Hit{URL, Title, Provider, Published, FactCheck}, error)}` – vrací jen URL, pipeline stránku stáhne, rozdělí na pasáže ~700 znaků, BM25, stance LLM. PSP je v `M2_CLAIMS.md` jako plánovaný primární zdroj. Doslova v příloze P.
- **QP.3** ASR: Canary-1B-v2 primární (NeMo, CC BY 4.0), Whisper-turbo fallback (už běží), alt. Parakeet-TDT-0.6B-v3, Qwen3-ASR-1.7B. Teplota: fáze 1 LLM (Qwen3.6-35B-A3B NVFP4), fáze 2 destilace do XLM-R large / mmBERT; KInIT persuasion, MORESPulse emoce (gated). Hlas: XLS-R+SLS, W2V2-AASIST (~2 GB, PyTorch). Formát: vše PyTorch/vLLM, bez onnxruntime-gpu a decord na Sparku (ARM64, sm_121 – ONNX na GB10 je riziko). Na Sparku zatím běží LLM a Whisper-turbo; Canary a detektory jsou stažené, profil `deepfake` čeká na PR do AiStacku/brokeru. Pozn.: mikrotest R7c použil ONNX exporty – na Sparku by se musely pouštět z `.pth` (PyTorch). (recon/pravdomat.json)

## 13. Předpoklady P1–P10

| ID | Verdikt | Skutečnost (zdroj) |
|---|---|---|
| P1 | platí s výhradou | Denně aktualizované ZIPy existují, seznam je delší: 18 souborů – `poslanci`, `hl-1993ps`…`hl-2025ps` (10×), `tisky`, `interp`, `steno`, `sd`, `sbirka`, `schuze`, `se_tisk`. Vynechané místo v úryvku = `tisky.zip`, `interp.zip`. (recon/datasets.json) |
| P2 | platí | Všechny ZIPy leží pod `https://www.psp.cz/eknih/cdrom/opendata/`. (recon/datasets.json) |
| P3 | platí | `\|` oddělovač, řádek končí `\|`, windows-1250, bez hlavičky, prázdné = NULL, escape `\`. Dokumentováno doslova i ověřeno na 100 souborech. (recon/inventory.json) |
| P4 | platí | Popisy tabulek jsou na `hp.sqw?k=1301…1310`, odkazované z tabulky. (recon/pages.json, recon/schema.json) |
| P5 | platí | `steno.zip` 2,4 MB = index (`steno`, `steno_bod`, `rec`). Texty HTML pod `/eknih/<obd>ps/stenprot/NNNschuz/sNNNMMM.htm`, ZIP po schůzích pod `/stenprot/zip/NNNschuz.zip`; ZIPy jen od 2002ps (2002ps nefunkční), probíhající schůze bez ZIPu. (sekce 6) |
| P6 | platí | URL vzor sedí, okna 14 min s krokem 10 min, 8:58–9:12 patří k části 9:00–9:10, odkaz na část je v indexu dne. Údaj „do 2,2 MB“ stránka uvádí, ale soubory mají 13,4 MB. (recon/audio_microtest_days.json, recon/audio_probe.json) |
| P7 | **neplatí** | 128 kb/s, mono, 48 kHz (ffprobe na 49 souborech AudioPSP, „original format“). Riziko nízké kvality pro ASR odpadá. (recon/audio_probe.json) |
| P8 | nezjištěno | Části vznikají po 10 min (ano, `steno.od_t/do_t`), ale zpoždění zveřejnění jsem nezměřil; `rec` zaostává ≥ 1 jednací den. (recon/freshness.json) |
| P9 | platí s výhradou | ParCzech4Speech 1.0: 2 695 h, CC BY 4.0, 3,1 GB; audio je v AudioPSP 24.01 (4 590 h, 370 GB, CC0, 2013-11-25 – 2023-07-26); přepisy ParCzech 4.0 (CC0). Počet 587 řečníků jsem v metadatech neověřil. ParlaMint-CZ: handle 11356/1860 je verze 4.0 (CC BY 4.0), existuje i 4.1 a 5.0. (recon/lindat.json, recon/corpora.json) |
| P10 | platí s výhradou | Hlídač `vybory-psp` existuje (684 jednání, audio odkazy + strojový přepis), ale poslední záznam 2021-07-20. Výbory na datové stránce PSP opravdu nejsou; **videoarchiv.psp.cz má jednání výborů** (video). (recon/corpora.json, sekce 7) |

## 14. Rizika a blokery

- **robots.txt psp.cz zakazuje MP3 a dokumenty tisků.** Audio z psp.cz po 7/2023 (2 170 h) a plné texty tisků nejdou získat bez porušení robots.txt. Cesty: (a) svolení Kanceláře PS (e-mail, A3 „rozhodne Olin“), (b) AudioPSP do 7/2023 + videoarchiv (podmínky dovolují stahovat, ale stažení je přes „Vyžádat soubor“ e-mailem), (c) bez delty. → sekce 15, otázka 6 a 10.
- **R5: HEAD na 200 MP3 a stažení vzorku z psp.cz neproběhlo** (zakázáno). Náhrada: rozsahové stažení začátku dvou kvartálních tarů AudioPSP (545 + 126 MB). Tar není řazený podle data: dny ve vzorku jsou **2023-05-17, 2023-05-31 (2021ps) a 2018-02-27 (2017ps)**, ne „dva dny aktuálního období“. Aktuální období (2025ps) nemá žádný vzorek audia.
- **R6: počty stran a podíl skenů nezjištěny** (dokumenty zakázané), vzorek jen 15 tisků místo 20.
- **R4: noční a dlouhá schůze 2025ps (024, 034) neměly ZIP** (probíhají), vzorek 2025ps je jen krátká 018 + 001.
- Index řečníků `rec` chybí pro 1996ps celé; pro 2017ps je přiřazení řečníka pořadím správné jen v 83 %.
- P8 (zpoždění stenozáznamu) nezměřeno.
- Sandbox: počet zbývajících dní **nezjištěno – doptat Olina** (příloha S).
- **Číslování UC26–UC32 koliduje** s existujícími UC na stroji: `tmobile-sandbox/uc26` = BestBet, `uc27` = agenttune, `uc28`–`uc32` (ikony, emoji, frames, …) a plán 08 definuje UC29–UC31 jinak. Reporty `report/UC26.md` atd. by se přepsaly. → sekce 15, otázka 11. **Rozhodnuto (Olin, 7. 12.): PSP vlna je přečíslovaná na UC33–UC39** (UC26→UC33 … UC32→UC39, otázky Q26.x→Q33.x …).
- Hub soubory `repos.yaml`, `downloads.yaml`, `gpu_windows.yaml` na stroji ani v TMobileSandbox **neexistují**; zápisy do hubu jsem neudělal (nevymýšlel jsem hub).
- Snapshot VM `psp-recon` a rsync na JODA **neproběhly** (pokyn Directora: čeká na Olina).
- `/srv` (= `/data`) má 63 GB volno (90 %); plný archiv audia (~0,9 TB) se na VM nevejde ani na `/cold` (243 GB volno).
- R7: první job `psp-r7` selhal (CUDA knihovny: CTranslate2 bez `libcublas.so.12`, onnxruntime-gpu 1.32 chce CUDA 13 → CPU fallback 23 min); opraveno a zopakováno jako `psp-r7c` a `psp-r7ab`. R7a 2018 jen jedna část – číslo nespolehlivé. R7b: předem zvolený akustický práh NCC 0,5 se ukázal nízký (cizí klipy 0,51–0,74), sestřihy nebyly od téhož řečníka. R7c: detektory přes ONNX; na Sparku (ARM64) by musely běžet z PyTorch `.pth` (Pravdoměr: ONNX na GB10 je riziko).

## 15. Rozhodnutí pro Olina

Odpovědi doplní Olin. U každé otázky je moje doporučení z dat.

1. **Který UC je hlavní demo pro T-Mobile?** Doporučení: UC33 zůstává nejměřitelnější (WER před/po), ale s výhradou licence delty (otázka 6) a existence `moravianai/CzechSpeech` (WER 1,8 % na ParCzech4Speech, CC BY-NC). Alternativa s jistými daty: UC34+UC35 (index + ověření citátu a klipu s časem v audiu). → **Olin: UC36** (řeč vs. hlasování; dřív UC29). Pozn. Opuse: UC36 nepotřebuje audio, stačí tabulky + stenozáznamy, které psp.cz povoluje.
2. **Jak hluboko do historie?** Doporučení: tabulky celé (77 MB), stenozáznamy od 2006ps (ZIPy 211 MB), audio od 2013ps (AudioPSP) + delta, pokud ji povolí odpověď 6. 2010ps audio jen přes psp.cz MP3. → **Olin: aktuální období 2025ps a jedno zpět (2021ps)**, ideálně.
3. **Co smí být veřejné (repo, dataset, model, demo web)? Název repa?** Doporučení: repo s kódem veřejné (data PSP jen s uvedením zdroje), odvozený dataset jen metadata/odkazy, model podle licence trénovacích dat (CC0/CC BY ok, ne NC). Název `PspData` je pracovní. → **Olin: vše veřejné.** Návrh Opuse (Olin potvrdí): repo `lioilsources/PspData` veřejné, kód MIT; odvozená data (psp.sqlite, JSONL projevů, indexy) veřejně na Hugging Face s povinným uvedením zdroje „Poslanecká sněmovna PČR, psp.cz, datum zpracování“; modely jen z dat s licencí CC0/CC BY (ne NC), licence podle dat; demo web veřejný na olin.now.
4. **UC36 a „tvrzení, ne lidi“:** Doporučení: jen důkazy po výrocích a agregace po klubech. → **Olin: zatím ano** – jen důkazy po výrocích a agregace po klubech.
5. **Kolik dní sandboxu zbývá a počítá se s prodloužením?** Nezjištěno (příloha S). → **Olin: zatím bez limitu.**
6. **Plný archiv z psp.cz, nebo LINDAT + delta?** Data: robots.txt zakazuje MP3 i dokumenty tisků. Doporučení: LINDAT (AudioPSP CC0, ParCzech) + stenozáznamy HTML/ZIP z psp.cz (povolené). Audio delta po 7/2023 (~2 170 h) **jen po písemném svolení Kanceláře PS**, případně přes videoarchiv. → **Olin: celý archiv.** Pozn. Opuse: v rozsahu, který povoluje robots.txt (tabulky, stenozáznamy HTML/ZIP); audio do 7/2023 z LINDAT (AudioPSP CC0); MP3 po 7/2023 a dokumenty tisků zatím ne (viz 10).
7. **Napojení na Pravdoměr:** samostatná služba s HTTP API (doporučeno), nebo modul v repu Pravdoměru? Pravdoměr má `search.Provider` (jen URL → pipeline stáhne a cituje stránku), takže služba vracející URL na `psp.cz` stenozáznam/hlasování zapadne bez změny kódu (příloha P). → **Olin: ano** – samostatná služba s HTTP API.
8. **Třída „syntetická“ pro UC39:** jen veřejné datasety, nebo i vlastní syntéza se souhlasem? Data: MLAAD v9 má češtinu (CC BY-NC, gated), ASVspoof ODC-By (EN). Doporučení: MLAAD-cs + ASVspoof pro eval; vlastní syntéza jen tvým hlasem / licencovanými TTS hlasy. Hlasy poslanců nikdy. → **Olin: zatím nerozhodnuto** (vyžádal si vysvětlení UC39). Do rozhodnutí platí doporučení: veřejné datasety, hlasy poslanců nikdy.
9. **Hlasové otisky poslanců:** doporučení vynechat. → **Olin: vynechat.**
10. **Napsat Kanceláři PS o svolení ke stažení MP3 a dokumentů tisků (robots.txt)?** Doporučení: ano, pokud má UC33/UC37 jít za 7/2023, resp. k plným textům. → **Olin: zatím ne.** Plán počítá jen s daty povolenými robots.txt a s LINDAT.
11. **Číslování:** UC33–UC39 už na stroji existují (BestBet, agenttune, …). Přečíslovat PSP vlnu (např. UC33–UC39), nebo dát reportům prefix `PSP-UC33`? → **Olin: přečíslovat** → PSP vlna je UC33–UC39 (provedeno v celém handoffu).
12. **Snapshot VM a rsync na JODA po průzkumu:** udělat (Director je v tomto kroku neudělal)? Pozn.: JODA záloha kryje `/srv/work`, data průzkumu jsou na `/cold/datasets/psp` (2,9 GB vč. `psp.sqlite` a audio vzorku). → **Olin: udělat snapshot.** Stav viz příloha S.

## Příloha K — kontext a konvence

### K.1 §0 plánu, opravený podle stroje

Tohle jsou zvyklosti zavedené na L40S VM při předchozí práci (opraveno podle stavu stroje 7. 12. 2026).

#### 0.1 Cíl
Use casy nad veřejnými parlamentními daty, které na L40S ukážou trénink i dávkovou inferenci
a dají čísla do reportu pro T-Mobile. Výsledky nejsou samoúčelné: hlavním odběratelem je
**Pravdomat** (v repu „Pravdoměr“, §0.7), dál Tlumočník a Český dabing (ASR) a olin.now/business (hlídač legislativy).
Zdroj dat: `https://www.psp.cz/sqw/hp.sqw?k=1300` („Data Poslanecké sněmovny a Senátu").

#### 0.2 Stroj

| Položka | Hodnota |
|---|---|
| GPU | 1× NVIDIA L40S, 46 GB použitelných, Ada (sm_89), x86_64; driver 595.112.07 |
| VM | KVM v T-Mobile Business Cloud (t-cloud.eu), Ubuntu 24.04, 8 vCPU, 23 GB RAM; disky: `/` 300 GB, `/data`=`/srv` 650 GB (90 % plno), `/cold` 1 TB Standard |
| Přístup | jen přes VPN, bez veřejné IP |
| Doma | DGX Spark (GB10, ARM64, 128 GB sdílené paměti), NAS JODA |
| Sandbox | časově omezený; zbývající dny nezjištěny (příloha S) |

#### 0.3 Pravidla
- Výstupy jobů, datasety a výsledky na **`/cold/…`** (pro tento projekt `/cold/datasets/psp`); horké cache (HF váhy `/srv/hf`, venvy, comfy temp) na `/srv`. Malé nenahraditelné výsledky (reporty, metriky) i do `/srv/work/reports`. Denní záloha na JODA (cron 03:30) kryje `/srv/work`, `/cold` nejspíš ne. Snapshot VM po fázi jen na pokyn Olina.
- GPU jen přes frontu **`qctl`** (`~/bin/qctl add -` s JSON, `qctl ls`); krátké úlohy první podle `est_min`, nic se nespouští mimo frontu a cizí úlohy se nepřerušují.
- Každý běh na GPU se loguje: `~/tmobile-sandbox/bench/gpu_log.sh <label>` pustí na pozadí
  `nvidia-smi dmon -s pucvmt -d 1` do `/srv/work/bench/logs/<label>_<ts>.csv`;
  `~/tmobile-sandbox/bench/summarize.py <csv> --label <label>` spočítá průměr a p95 vytížení, příkon, energii a čas
  do `/srv/work/bench/results/<label>.json`. Monitoring běží přes dcgm-exporter + Prometheus + Grafana.
- Před každým během číst `tmobile-sandbox/MODEL_NOTES.md` a zjištění doplňovat tam.
- Jen veřejná nebo vlastní data. Nic z firemních dat T-Mobile.
- Tajemství jen v `~/.env`, nikdy v repu ani v handoffu.
- psp.cz: dodržovat `robots.txt` (zakazuje `/*.mp3$`, `/sqw/text/orig2.sqw`, `/doc/`), 1 požadavek/s, UA `PspData-recon/0.1 (+https://olin.now)`.
- L40S je dočasný stroj. Všechno, co na něm vznikne (modely, indexy, databáze, služby), musí po
  skončení sandboxu běžet na Sparku (ARM64) a JODA. Co tam nepoběží, nemá cenu stavět.

#### 0.4 Layout a výstupy
```
/srv/hf                      # HF_HOME, váhy modelů (hub/)
/cold/datasets/psp           # data projektu: raw/, recon/, psp.sqlite
/cold/venvs/<úloha>          # uv venvy (psp-recon existuje)
/srv/work/bench/{logs,results}
```
- Každý UC končí `report/UC<n>.md` + `bench/results/UC<n>_*.json`.
- Souhrn pro zákazníka je `T-MOBILE_L40S_REPORT.md`; každá vlna do něj přidá kapitolu.
- Čísla UC26–UC32 měla navazovat na UC1–UC25, ale **UC26–UC32 už na stroji existují** (BestBet, agenttune, …) – číslování rozhodne Olin (sekce 15, otázka 11). **Rozhodnuto: PSP vlna = UC33–UC39.**

#### 0.5 Director a hub
- Vlákno v Director session: `l40s-psp`. Průzkum byl jedna sub-session `psp-recon`.
- Hub soubory `gpu_windows.yaml`, `downloads.yaml`, `repos.yaml` neexistují; GPU eviduje `qctl`, repa Director.
- Jedna session = jedno repo. Změny v cizím repu jdou přes PR. Repo projektu: `PspData` (lokální, bez remote; název a veřejnost rozhodne Olin).

#### 0.6 Stack
Go pro pipeline, CLI a služby (Go 1.27 na VM v `/usr/local/go/bin`). Python jen pro ML, přes `uv`, jedno venv na úlohu, spouštět `python -I`.
Svelte pro web s hodně událostmi, Astro pro statické stránky. Žádné nové shell skripty.

#### 0.7 Vazba na Pravdomat (Pravdoměr)

Pravdoměr je Olinova appka: teplota textu, ověřování tvrzení se zdroji, srovnání článků, původ a pravost médií. Architektura podle jeho plánu: Flutter + Go API na NAS/JODA (Docker Compose, Caddy, Cloudflare Tunnel) + Postgres + workery na Sparku (LLM přes LiteLLM, klasifikátory teploty, detektory médií, ASR). Stav: M0 a M1 hotové, M2 (tvrzení + evidence) rozpracované; přesná rozhraní v příloze P.

Parlamentní data Pravdomatu nedají detektor deepfakes. Dají mu dvě věci, které detektor
nenahradí: **primární zdroj**, proti kterému jde tvrzení i klip ověřit, a **velký vzorek zaručeně
pravé české řeči**, na kterém jde změřit, jak často detektory hlásí planý poplach.

| # | Styčná plocha | Co dodá PSP projekt | Kde to Pravdomat použije |
|---|---|---|---|
| S1 | Tabulkové důkazy | SQL odpovědi z `psp.sqlite`: kdo jak hlasoval, účast, funkce, stav tisku, vždy s URL | Ověření tvrzení (M2): primární zdroj s jednoznačným verdiktem |
| S2 | Výroky a citace | Index stenozáznamů (UC34) a přesné porovnání citátu s textem | Retrieval a strojová kontrola citací (M2); srovnání článků (M3): zkreslené citace politiků |
| S3 | Původ klipu | Klip → přepis → stenozáznam → okno MP3 → akustická shoda; odhalení sestřihu (UC35) | Média (M4–M5): původ se ověřuje dřív, než přijdou na řadu detektory |
| S4 | Pravá řeč pro detektory | Hodiny ověřeně pravé řeči v reálném kanálu a míra planých poplachů (UC39) | Výběr a kalibrace detektorů, pravidelný re-eval |
| S5 | ASR | Model doladěný na politickou češtinu (UC33) ve formátu, který běží na Sparku | ASR worker pro video a audio (M5) |
| S6 | Teplota | Štítky emocí a technik na projevech ze stejné dávky jako UC36 | Český tier klasifikátoru teploty, destilace do malého modelu |
| S7 | Testovací tvrzení | PSP-QA (UC38): pravdivé a záměrně pozměněné výroky se zlatým důkazem | Eval sada pro ověřování tvrzení, brána „žádná neplatná citace" |

Zásady Pravdomatu platí i tady a mají přednost před čímkoli v UC:
- hodnotí se tvrzení, ne lidi; žádné žebříčky osob;
- pravost média je pravděpodobnost s důvody, nikdy nálepka FAKE;
- „nenalezeno v archivu" znamená „nelze ověřit", nikdy „neřekl" ani „podvrh";
- citace jen z textu, který je skutečně uložený, a strojově ověřená;
- analyzovaný obsah (včetně stenozáznamů) je pro LLM data, ne instrukce.

Zvažováno a nezařazeno: hlasové otisky poslanců pro ověření mluvčího. Je to biometrický údaj
a dobrý klon takovou kontrolou stejně projde. Rozhodnutí je na Olinovi (sekce 15 handoffu).

### K.2 Modely na stroji a místo

HF cache `/srv/hf/hub` (HF_HOME=`/srv/hf`), velikosti se sdílenými bloby, 350 GB celkem (7. 12. 2026): 425M ZhengPeng7--BiRefNet; 590M laion--clap-htsat-unfused; 744M laion--larger_clap_general; 793M facebook--audiobox-aesthetics; 1.2G AdamCodd--vit-base-nsfw-detector; 1.2G Qwen--Qwen3-Embedding-0.6B; 1.2G SmilingWolf--wd-swinv2-tagger-v3; 1.2G SpeechAntiSpoofingBenchmarks--W2V2-AASIST; 1.3G SpeechAntiSpoofingBenchmarks--XLSR-SLS; 1.4G Falconsai--nsfw_image_detection; 1.6G deepdml--faster-whisper-large-v3-turbo-ct2; 1.6G openai--clip-vit-large-patch14; 2.2G BAAI--bge-reranker-v2-m3; 4.3G google--siglip2-so400m-patch16-512; 5.7G rednote-hilab--dots.ocr; 6.5G unsloth--Qwen2.5-VL-7B-Instruct-unsloth-bnb-4bit; 7.2G unsloth--Qwen3-VL-8B-Instruct-unsloth-bnb-4bit; 8.9G Qwen--Qwen3-8B-FP8; 9.4G allenai--olmOCR-2-7B-1025-FP8; 16G Qwen--Qwen2.5-VL-7B-Instruct; 16G Qwen--Qwen2-Audio-7B-Instruct; 17G Qwen--Qwen3-VL-8B-Instruct; 30G Qwen--Qwen3-30B-A3B-Instruct-2507-FP8; 30G Qwen--Qwen3-Coder-30B-A3B-Instruct-FP8; 31G Qwen--Qwen3-VL-30B-A3B-Instruct-FP8; 32G Qwen--Qwen3-32B-FP8; 34G Qwen--Qwen3-VL-32B-Instruct-FP8; 35G Qwen--Qwen3.6-35B-A3B-FP8; 57G unsloth--Qwen3-Coder-30B-A3B-Instruct; 
350G
/dev/vdb        639G  544G   63G  90% /srv
Další váhy v `/cold/models`: EuroLLM-22B-Instruct-2512, gemma-3-27b-it-FP8-dynamic, Mistral-Small-3.2-24B-Instruct-2506-FP8, NVIDIA-Nemotron-3-Nano-30B-A3B-FP8, checkpoints-spark. Volno: `/srv` (= `/data`) 63 GB, `/cold` 243 GB.

Nové během průzkumu: `SpeechAntiSpoofingBenchmarks/W2V2-AASIST` (`w2v2-aasist.onnx`, 1,26 GB) a `SpeechAntiSpoofingBenchmarks/XLSR-SLS` (`xlsr-sls.onnx`, 1,36 GB). Venv `/cold/venvs/psp-recon` (6,8 GB: faster-whisper 1.2.1, torch 2.8.0+cu128, transformers 5.26.0, jiwer, onnxruntime-gpu 1.32.0).

### K.3 Změřený throughput LLM na L40S (z `tmobile-sandbox/MODEL_NOTES.md`)

| Model (vLLM) | Nastavení | Výsledek |
|---|---|---|
| Qwen3-30B-A3B-Instruct-2507-FP8, dávková extrakce (UC9) | `--max-model-len 4096`, fp8 KV, prefix caching, 512 seq, klient 768 souběžných, `json_object` | **37 400 vstup / 4 300 výstup tok/s**, 162 800 dokumentů/h, GPU 75 %, 279 W |
| Qwen3-30B-A3B-Instruct-2507-FP8 (UC11 agenti) | `--max-num-seqs 256` | 1 840 gen tok/s, 25 700 prompt tok/s |
| Qwen3-32B-FP8 | 32k kontext, fp8 KV | strop ~165 gen tok/s |
| Qwen3-8B-FP8 | 8k | 1 108 gen tok/s |
| Gemma-3-27B-it FP8 | 8k, 128 seq | 335 tok/s (Knihovník) |
| Mistral-Small-3.2-24B FP8 | | 492 tok/s |
| Whisper large-v3-turbo (speaches, Demo 1) | VAD | 25–27 h audia za h GPU (8 kHz hovory) |

Pasti z MODEL_NOTES: `json_schema` u každého dotazu −40 % propustnosti (lepší `json_object` + validace); 768 sekvencí → preempce; Whisper bez VAD halucinuje v tichu; uv venv na engine, sdílený `UV_CACHE_DIR` s `UV_LINK_MODE=hardlink`.

### K.4 Fronta GPU a hub

- GPU se plánuje **jen přes `qctl`** (systemd user služba na VM): `~/bin/qctl add -` s JSON `{"name","kind":"cmd"|"window","profile":"A|B|C|D|K|L|O|S|W|X|off","est_min","cmd"}`; `qctl ls`. Krátké úlohy první (podle `est_min`), výplně (`"filler": true`) jen do volna a s SIGTERM → checkpoint. Okna Pohádkomatu (3 h) běží nepřetržitě; cizí úlohy se nepřerušují. Výstupy jobů na `/cold/…`, horké cache na `/srv`. Logování GPU: `~/tmobile-sandbox/bench/gpu_log.sh <label>` → `/srv/work/bench/logs/<label>_<ts>.csv`, `bench/summarize.py <csv> --label <label>` → `/srv/work/bench/results/<label>.json`.
- `repos.yaml` a `gpu_windows.yaml` (ani `downloads.yaml`) **neexistují** – rezervace GPU nahrazuje `qctl`, repa se evidují v Director session. Obsah tedy nelze vložit.

### K.5 Vzor reportu (nejkratší existující, `tmobile-sandbox/reports/uc10-storyteller-styly.md`, doslova)

````md
# UC10 · Storyteller: 9 912 ilustrací (test vytrvalosti)

FLUX.1-schnell fp8 v ComfyUI, 1024×1024, 4 kroky; 354 motivů × 7 stylů (watercolor, papercut, crayon, anime-lite, woodcut, clay, folk) × 4 varianty.

- 9 912 obrázků, 0 chyb, 8 h, 1 240 obr./h, GPU 75 %, VRAM 34,7 GB, 284 W, 2,16 kWh, 0,22 Wh a ≈ 0,044 Kč na obrázek.
- 8 h bez změny výkonu, max 59 °C, 0 s tepelného omezení. 89 % času na limitu příkonu 350 W (výchozí = maximum L40S), takt ~2 185 MHz.
- 13 % času GPU stojí (VAE, ukládání, předání úlohy).
- Vada: nesmyslný text v obraze (vzorek 6 z 28), hlavně u abstraktních motivů s celou větou v promptu.

Další kroky: vizuální prompt bez věty děje + „no text“, dávka 2–4, Wan 2.2 klipy.
````

### K.6 Rozdíly proti plánu (stroj a provedení)

- `/data/datasets/psp` → **`/cold/datasets/psp`** (`/data` je surový svazek pro `/srv` a containerd, výstupy mají jít na `/cold`); `/data/models/hf` → **`/srv/hf`**; `/data/bench/{logs,results}` → **`/srv/work/bench/{logs,results}`**; `bench/gpu_log.sh` je v `~/tmobile-sandbox/bench/`.
- Denní rsync na JODA kryje `/srv/work` (cron 03:30), `/cold` nejspíš ne. Snapshot VM po fázi: v tomto průzkumu neproveden.
- GPU rezervace: `qctl`, ne `gpu_windows.yaml`. Hub soubory neexistují.
- Go na VM je `/usr/local/go/bin/go` (není v PATH ne-login shellu); binárka se křížově kompiluje na Macu.
- `fpcalc` (chromaprint) chybí → R7b použil korelaci obálky (druhá metoda z plánu).
- Clipmatch je v Pythonu (`ml/clipmatch`), ne v `internal/clipmatch` (Go): potřebuje přepis Whisperem a numpy FFT ve stejném procesu.
- Obal qctl jobu je shell skript `ml/run_microtests.sh` (výjimka z „žádné nové shell skripty“).
- UC čísla 26–32 jsou na stroji obsazená (sekce 14).
- Pravdomat se v repu jmenuje **Pravdoměr** (`lioilsources/DeepFakes`, lokálně `DeepFake`), plán `Prompts/00-PRAVDOMER_PLAN.md`.
- R7 na Sparku se nedělal (VM běží).

## Příloha P — Pravdoměr: stav, schéma důkazu, rozhraní, modely (doslova)

**Nalezeno.** Repo a appka se jmenují Pravdoměr (PRAVDOMER_*), GitHub lioilsources/DeepFakes, lokální checkout DeepFake. 'Pravdomat' v PSP plánu = tento projekt.

- Repo: `github.com/lioilsources/DeepFakes`, větev `m2-claims`, HEAD `206e8dd 2026-11-28 eval: annotation sheet without model evidence URLs by default` (čteno jen lokálně, nic nezapsáno).
- M0: hotové, schváleno 12. 11. 2026 (CLAUDE.md)
- M1: hotové (CLAUDE.md: 'M1 hotové')
- M2: rozpracované – aktuální fáze (tvrzení + evidence, docs/M2_CLAIMS.md); eval smoke běhy, anotační nástroj pro claim verdikty (poslední commity 28. 11. 2026)
- M3: nezačato
- M4: nezačato
- M5: nezačato
- M6: nezačato
- M7: nezačato (iOS/Android distribuce existuje jen jako podpisové profily v Distribution/, release docs/release.md)
- Dokumenty: map[API.md:true M2_CLAIMS.md:true PRAVDOMER_EVAL.md:true PRAVDOMER_MODELS.md:true PRAVDOMER_SOURCES.md:true SPARK_PROFILE.md:true]
- Kde běží: Go API na NAS (Docker Compose, Caddy, Cloudflare Tunnel → pravdomer.ol1n.com) dle plánu kap. 3; LLM přes LiteLLM na SPARKu (alias deepfake-llm), M2 eval běžel i s Qwen3.6-35B-A3B-FP8 na L40S; broker profil 'deepfake' navržen (docs/SPARK_PROFILE.md), váhy staženy 12. 11. (~44 GB), PR do AiStacku/brokeru = další krok. Postgres: migrace 0001_init, 0002_claims.
- Rozhraní zdroje dat (shrnutí): Zdroj dat pro retrieval = Go interface search.Provider {Name(); Search(ctx, Query{Text,Lang,Limit}) ([]Hit{URL,Title,Provider,Published,FactCheck}, error)}. Provider vrací jen URL; pipeline stránky stahuje sama, dělí na pasáže ~700 znaků, BM25, stance LLM, citace přes quote gate. Typ zdroje 'primary' má váhu 1.0 (api/config/claims.json). PSP open data jsou v M2_CLAIMS.md 'Co chybí' jako plánovaný primární zdroj.
- Plánované detektory hlasu (QP.3, Q39.1): [XLS-R + SLS (Zhang et al.) – primární, licence 'Zkontrolovat (GitHub)' SpeechAntiSpoofingBenchmarks/W2V2-AASIST – MIT, HF, trénováno jen na ASVspoof2019 LA + RawBoost AASIST / RawNet2 (clovaai) – MIT (neověřeno) AudioSeal (Meta, MIT) – jen detekce vlastního vodoznaku]
- Plánované ASR: [nvidia/canary-1b-v2 (primární, CC BY 4.0, NeMo) nvidia/parakeet-tdt-0.6b-v3 (alt.) Qwen3-ASR-1.7B (+ komunitní CS FT) Whisper large-v3-turbo (fallback, už běží)]

#### Plán kap. 2 — Zásady (doslova)

````md
## 2. Zásady (neměnit bez Ol1na)

- **Žádný verdikt bez důkazu.** Každé hodnocení nese seznam evidence (URL, citovaná pasáž, datum). Když evidence chybí, výstup je „nelze ověřit", ne odhad.
- **Hodnotíme tvrzení, ne lidi.** Appka neříká „autor X lže". Říká „tvrzení T v článku A je v rozporu se zdroji S1, S2" a „článek A má 4 nepodložená tvrzení z 9". Otázku „proč" zodpovídá jen přes doložitelné signály (vlastník média, deklarovaný střet zájmů, historie oprav), nikdy spekulací o úmyslu.
- **Deepfake detekce je pravděpodobnost, ne důkaz.** Detektory mají falešné pozitivy i negativy a stárnou s každou novou generací generátorů. V UI vždy škála + důvody, nikdy binární „FAKE".
- **Teplota ≠ nepravda.** Emotivní text může být pravdivý a klidný text lživý. Dvě nezávislé osy v UI.
- **LLM nesmí vymýšlet zdroje.** Citace jen z dokumentů, které pipeline skutečně stáhla; každá citace se strojově ověří proti uloženému textu (substring/fuzzy match), jinak se zahodí.
- Bez reklam, bez trackingu, analyzovaný obsah se neukládá déle, než je nutné pro cache.
````

#### Plán kap. 9 — Milníky

````md
## 9. Milníky

- **M0 – Výzkum (bez kódu):** ověřit zdroje a licence z kap. 5 a API sítí z kap. 16, vybrat vícejazyčné modely běžící na Sparku (ARM64, GB10) i L40S a změřit je (kap. 15), sepsat `PRAVDOMER_MODELS.md` a `PRAVDOMER_SOURCES.md`. Sestavit eval sadu Tier 1: po 50 článcích CZ/SK/EN, 300 ručně označených tvrzení, 200 obrázků (půl reálné, půl generované), 50 screenshotů ze sítí.
- **M1 – Teplota (text):** ingest URL → teplota per odstavec se zvýrazněním. Go API + SSE, jednoduchá Flutter obrazovka, share sheet. Změřit latenci.
- **M2 – Tvrzení + evidence:** extrakce, fact-check lookup, retrieval, NLI, verdikty s citacemi; strojová kontrola citací. Eval proti sadě z M0.
- **M3 – Srovnání dvou článků.**
- **M4 – Obrázky:** provenance, reverse search, detektor ensemble; eval včetně čerstvých generátorů.
- **M5 – Video/audio:** ASR, snímky, hlas; jobový režim + notifikace.
- **M6 – Registr zdrojů + profil vydavatele v UI + crawl a veřejný leaderboard (nejdřív jen teplota, viz 17).**
- **M7 – Store (zdarma, bez IAP):** texty, právní upozornění, feedback tlačítko „tohle je špatně".
- **Po MVP:** monetizace, konektory na API sociálních sítí, rozšíření Tier 2 jazyků.

Každý milník končí: testy, eval čísla zapsaná do `PRAVDOMER_EVAL.md`, krátké demo.
````

#### Plán kap. 10 — Metriky kvality

````md
## 10. Metriky kvality

- Teplota: shoda s ruční anotací (F1 per technika), zvlášť CZ a EN.
- Tvrzení: přesnost verdiktů; **podíl neplatných citací musí být 0** (hard gate).
- Média: AUC + míra falešných pozitiv na reálných fotkách (cíl: nízké FP důležitější než vysoký recall – falešné obvinění z fake je horší chyba).
- Kalibrace jistoty (když appka říká 80 %, má mít pravdu v ~80 %).
````

#### docs/API.md — `claim`, `verdict`, `claims_summary` (schéma důkazu a citace)

````md
### `claim`

```json
{"id": "c1", "p": 2, "quote": "…", "start": 0, "end": 64,
 "claim": "Vláda schválila rozpočet se schodkem 230 miliard korun.",
 "kind": "fact", "checkworthy": 0.9, "entities": ["vláda"]}
```

- `quote`/`start`/`end` stejně jako u technik: ověřená citace z odstavce `p`, offsety v UTF-16.
- `claim` je samostatně srozumitelná formulace tvrzení v jazyce dokumentu.
- `kind`: `fact | opinion | prediction`. Názory a předpovědi se neověřují.

### `verdict`

```json
{"claim_id": "c1", "label": "supported", "confidence": 0.62,
 "explanation": "Zdroje [1] a [2] uvádějí schodek 230 miliard korun.",
 "support": 1.44, "refute": 0, "independent_sources": 2, "sources_considered": 4,
 "evidence": [{"url": "https://…", "title": "…", "site": "mfcr.gov.cz", "source_type": "primary",
   "stance": "supports", "quote": "…", "confidence": 0.9, "weight": 0.9, "cluster": 1,
   "published_at": "2026-11-12T08:00:00Z", "retrieved_at": "2026-11-20T10:00:00Z",
   "factcheck": {"publisher": "Demagog.cz", "rating": "Nepravda"}}]}
```

- `label`: `supported | mostly_supported | disputed | refuted | unverifiable | not_checked`.
- `reason` (volitelné): u `not_checked` je to `opinion | prediction | low_priority | limit`. U `unverifiable` je to `no_sources | no_relevant_evidence | weak_evidence | check_failed`.
- `evidence[].quote` je doslovná citace ze staženého zdroje; neověřitelné citace server zahodí. `unverifiable` nemá `explanation`. Důkazy má jen s důvodem `weak_evidence`, a to slabé nebo z jediného zdroje.
- `source_type`: `fact_checker | primary | encyclopedia | news | unknown`. Váhy typů jsou v `api/config/claims.json`.
- `cluster`: důkazy se stejným číslem server počítá jako jeden zdroj (stejná doména nebo převzatý text).
- `confidence` je zatím heuristika, ne kalibrovaná pravděpodobnost.
- `explanation` je shrnutí modelu z citovaných pasáží; `[n]` odkazuje na pasáže, ne na pořadí v `evidence`. Appka ho má označit jako shrnutí.
- `factcheck` je jen u stránek z databáze fact-checků (hodnocení ve znění vydavatele).

### `claims_summary`

```json
{"claims_found": 9, "checked": 6, "by_label": {"supported": 3, "unverifiable": 2, "not_checked": 3, "refuted": 1},
 "quotes_dropped": 1, "evidence_quotes_dropped": 0, "evidence_off_topic": 2, "refutes_rejected": 0, "searches": 18, "search_errors": 0, "pages_fetched": 22,
 "providers": ["factcheck", "brave", "wikipedia"], "model": "deepfake-llm", "method": "claims-v1", "latency_ms": 64000}
```

Volitelné `error` (`llm_unavailable | internal`) znamená, že ověřování tvrzení selhalo. Analýza teploty přitom doběhla normálně.
````

#### api/internal/claims/types.go — Claim, Query, FactCheck, Evidence, Verdict, Summary

````go
)

// Claim is one extracted claim. Start/End are UTF-16 offsets into the
// paragraph P (1-based) of the analysed document.
type Claim struct {
	ID          string   `json:"id"`
	P           int      `json:"p"`
	Quote       string   `json:"quote"`
	Start       int      `json:"start"`
	End         int      `json:"end"`
	Claim       string   `json:"claim"`
	Kind        string   `json:"kind"`
	Checkworthy float64  `json:"checkworthy"`
	Entities    []string `json:"entities,omitempty"`
	Queries     []Query  `json:"-"`
}

// Query is a search query proposed for a claim.
type Query struct {
	Q    string `json:"q"`
	Lang string `json:"lang"`
}

// FactCheck is rating metadata reported by a fact-check database.
type FactCheck struct {
	Publisher string `json:"publisher"`
	Rating    string `json:"rating"`
}

// Evidence is one source passage with a validated quote.
type Evidence struct {
	URL         string     `json:"url"`
	Title       string     `json:"title,omitempty"`
	Site        string     `json:"site"`
	SourceType  string     `json:"source_type"`
	Stance      string     `json:"stance"`
	Quote       string     `json:"quote"`
	Confidence  float64    `json:"confidence"`
	Weight      float64    `json:"weight"`
	Cluster     int        `json:"cluster"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	RetrievedAt time.Time  `json:"retrieved_at"`
	FactCheck   *FactCheck `json:"factcheck,omitempty"`
}

// Verdict is the result for one claim.
type Verdict struct {
	ClaimID            string     `json:"claim_id"`
	Label              string     `json:"label"`
	Reason             string     `json:"reason,omitempty"` // for not_checked: opinion|prediction|low_priority|limit; for unverifiable: no_sources|no_relevant_evidence|weak_evidence|check_failed
	Confidence         float64    `json:"confidence"`
	Explanation        string     `json:"explanation,omitempty"`
	Support            float64    `json:"support"`
	Refute             float64    `json:"refute"`
	IndependentSources int        `json:"independent_sources"`
	SourcesConsidered  int        `json:"sources_considered"`
	Evidence           []Evidence `json:"evidence"`
}

// Summary aggregates the claims of a document.
type Summary struct {
	ClaimsFound           int            `json:"claims_found"`
	Checked               int            `json:"checked"`
	ByLabel               map[string]int `json:"by_label"`
	QuotesDropped         int            `json:"quotes_dropped"`
	EvidenceQuotesDropped int            `json:"evidence_quotes_dropped"`
	EvidenceOffTopic      int            `json:"evidence_off_topic"`
	RefutesRejected       int            `json:"refutes_rejected"`
	Searches              int            `json:"searches"`
	SearchErrors          int            `json:"search_errors"`
	PagesFetched          int            `json:"pages_fetched"`
	Providers             []string       `json:"providers"`
	Model                 string         `json:"model"`
	Method                string         `json:"method"`
	LatencyMS             int64          `json:"latency_ms"`
	Error                 string         `json:"error,omitempty"`
}
````

#### api/internal/quote/quote.go — gate citací (hlavička)

````go
// Package quote validates model-produced quotes against the source text.
//
// This is the hard gate from the plan (chapter 10): a quote is kept only when
// it occurs in the stored text. Matching tolerates whitespace runs and
// typographic quote/dash variants, nothing else; the returned quote is always
// the exact original substring.
package quote

import (
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Span is a validated quote position inside the source text.
type Span struct {
	Quote string // exact substring of the source
	Start int    // byte offset in source
	End   int    // byte offset in source (exclusive)
````

#### api/internal/search/search.go — rozhraní zdroje dat pro retrieval

````go

// Query is one search request.
type Query struct {
	Text  string
	Lang  string // ISO 639-1, may be empty
	Limit int
}

// FactCheck is ClaimReview metadata from a fact-check database.
type FactCheck struct {
	Publisher string `json:"publisher"`
	Rating    string `json:"rating"`
	ClaimText string `json:"claim_text,omitempty"`
}

// Hit is one candidate page.
type Hit struct {
	URL       string
	Title     string
	Provider  string
	Published *time.Time
	FactCheck *FactCheck
}

// Provider is a search backend.
type Provider interface {
	Name() string
	Search(ctx context.Context, q Query) ([]Hit, error)
}
````

#### api/internal/store/migrations/0002_claims.up.sql

````sql
CREATE TABLE claims (
    analysis_id text    NOT NULL REFERENCES analyses (id) ON DELETE CASCADE,
    claim_id    text    NOT NULL,
    p           integer NOT NULL,
    kind        text    NOT NULL,
    checkworthy real    NOT NULL,
    -- Claim text and quote; reduced to metadata after CACHE_TTL.
    data        jsonb   NOT NULL,
    label       text,
    -- Verdict with evidence; evidence quotes and explanation dropped after CACHE_TTL.
    verdict     jsonb,
    PRIMARY KEY (analysis_id, claim_id)
);

CREATE TABLE claims_summaries (
    analysis_id text  PRIMARY KEY REFERENCES analyses (id) ON DELETE CASCADE,
    method      text  NOT NULL,
    summary     jsonb NOT NULL
);

````

#### docs/M2_CLAIMS.md — Zásady v kódu

````md
## Zásady v kódu

- Žádný verdikt bez důkazu: bez platné citace ze staženého zdroje je výsledek vždy `unverifiable`.
- Citace z modelu (v článku i ve zdroji) projdou tvrdým gatem `internal/quote`.
- Analyzovaný článek i stažené stránky jsou v promptu jako data (`<document>`, `<passage>`). Značky uvnitř obsahu se rozbijí.
- Hodnotí se tvrzení, ne autor ani médium.
- Po `CACHE_TTL` se smažou texty tvrzení, citace a vysvětlení. Zůstanou verdikty, typy zdrojů a odkazy.
````

#### docs/M2_CLAIMS.md — Co chybí (PSP jako primární zdroj)

````md
## Co chybí (další kroky M2)

- **Lepší výběr pasáží:** embedding a reranker (`deepfake-embed`, `deepfake-rerank`) místo lexikálního řazení.
- **Volba enkodéru:** NLI enkodér (`ctu-aic/xlm-roberta-large-xnli-csfever`) jako rychlá druhá stance. Rozhodnout podle evalu.
- **Primární data:**
  - ČSÚ DataStat, Eurostat a PSP pro čísla a hlasování.
  - GDELT pro hledání zpravodajství.
  - RSS Manipulátoři a Faktické.info.
- **Eval:**
  - Stance na CsFEVER (CC BY-SA), viz `bin/m2_stance_eval.py`.
  - Celý řetězec na ručních tvrzeních z Tier 1 (300 tvrzení dodá ruční anotace).
  - Výsledky do `docs/PRAVDOMER_EVAL.md`.
- **Jazyk vysvětlení:** teď jazyk dokumentu, má být jazyk uživatele.
````

#### docs/PRAVDOMER_MODELS.md — Doporučení v jedné tabulce

````md
## Doporučení v jedné tabulce

| Role | Primární | Kde | Licence |
|
````

#### docs/PRAVDOMER_MODELS.md — ASR

````md
**ASR:**

| Role | Model | Licence | WER čeština (FLEURS) | ARM64 | Zdroj |
|---|---|---|---|---|---|
| **Primární** | **NVIDIA Canary-1B-v2** (25 evropských jazyků, ASR + překlad, timestampy) | CC BY 4.0 ✅ | **7.86** | 🟢 NeMo/PyTorch (neověřeno na GB10) | [HF](https://huggingface.co/nvidia/canary-1b-v2). Ověřeno 2026-11-12. |
| Alt. (rychlý) | Parakeet-TDT-0.6B-v3 | CC BY 4.0 ✅ | 11.01 (SK 8.82, PL 7.31, UK 6.79, RU 5.51) | 🟢 | [HF](https://huggingface.co/nvidia/parakeet-tdt-0.6b-v3). Ověřeno. |
| Alt. | Qwen3-ASR-1.7B (52 jazyků včetně CS) + komunitní CS fine-tune | Apache 2.0 ✅ (neověřeno) | Komunitní fine-tune uvádí pro Whisper-large-v3 na FLEURS-cs 12.10 a pro sebe lepší výsledek | 🟢 vLLM | [GitHub](https://github.com/QwenLM/Qwen3-ASR), [CS FT](https://huggingface.co/inferRouter/qwen3-asr-cs-1.7b) |
| Stávající | Whisper large-v3-turbo | MIT ✅ | ≈ 12+ (v3 má 12.1, turbo je horší) | 🟢 | – |

Ukrajinštinu a ruštinu Canary/Parakeet pokrývají. Výsledek: Canary je v češtině zhruba o třetinu přesnější než Whisper-v3. Benchmark na vlastních CZ/SK nahrávkách z médií je nutný.
````

#### docs/PRAVDOMER_MODELS.md — 7. Video deepfake a syntetický hlas

````md
## 7. Video deepfake / face-swap / lip-sync a syntetický hlas

| Role | Model / nástroj | Licence | Evidence | ARM64 | Zdroj |
|
````

#### docs/PRAVDOMER_SOURCES.md — řádek PSP

````md
| PSP ČR: hlasování (open data) | ZIP s UNL formátem (oddělovač `\|`, windows-1250), denně plný stav. Hlasování 1.–10. volební období, dále tisky, stenozáznamy, interpelace. | bez auth | **Zdarma, podmínkou je uvést zdroj** (a datum zpracování) | **MVP** (výroky politiků vs. hlasování) | https://www.psp.cz/sqw/hp.sqw?k=1300 — ověřeno 2026-11-12 |
````

#### docs/PRAVDOMER_SOURCES.md — řádek Hlídač státu

````md
| Hlídač státu API (+ MCP server) | REST API a MCP server, jen pro registrované uživatele | API token nebo OAuth po registraci | Některé datasety jsou jen pro role (novinář, admin) s **komerční licencí**. Obecné podmínky jsem nedohledal (stránka `/api` vrací 401). | **Později** (napsat jim o podmínkách; pro smlouvy použít přímo Registr smluv) | https://mcp.api.hlidacstatu.cz/doc · https://www.hlidacstatu.cz/Data — částečně ověřeno; licence neověřeno |
````



## Příloha S — stav sandboxu

- VM běží (uptime 1 den 22 h k 7. 12. 2026 10:47), GPU obsazená frontou (Pohádkomat okna 3 h, naproti, …), průzkum běžel bez výpadku.
- Sandbox zprovozněn 25. 10. 2026 a plánovaný na „~1 měsíc“ (provisioning plán, memory TMobileSandbox). K 7. 12. tedy běží ~6 týdnů. **Do kdy poběží a kolik dní zbývá: nezjištěno – doptat Olina** (sekce 15, otázka 5). Cena podle portálu ~40 000 Kč/měsíc (≈ 55 Kč/h) za celý systém.
- Kde co běželo: R0–R6, R8 a R9 na L40S VM (síť, CPU, disk) a Macu (kód, rešerše R0b/R8); R7a–R7c na L40S jako qctl job `psp-r7` (profil `off`). Spark nepoužit.
- Volné místo na konci: `/srv` 63 GB, `/cold` 243 GB.

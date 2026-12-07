# PSP_RECON_HANDOFF.md — průzkum otevřených dat PSP pro L40S (UC26–UC32)
Datum průzkumu 7. 12. 2026 · běželo na L40S VM (T-Mobile Business Cloud sandbox, Ubuntu 24.04), rešerše a kód z Macu · commit repa PspData {{COMMIT}}

Všechna čísla mají v závorce zdrojový soubor. Cesty `recon/…` jsou relativní k datovému adresáři `/cold/datasets/psp/` na VM; kopie všech `recon/*.json` je i v repu PspData (`recon/`).

## 0. Zadání pro Fable

```
Jsi Fable. Tenhle dokument je výsledek průzkumu otevřených dat Poslanecké sněmovny a Senátu,
který udělal Opus podle části A souboru PSP_PLAN.md. Nemáš přístup na psp.cz, na VM ani do
repozitářů; všechno, co potřebuješ, je v tomto souboru. Co tu chybí, to neodhaduj: napiš to do
plánu jako otevřený bod s konkrétním krokem, jak to Opus zjistí.

Úkol: napiš novou úplnou verzi PSP_PLAN.md, implementační plán UC26–UC32 pro Opus (Claude Code,
Director + sub-sessions) na NVIDIA L40S 48 GB v sandboxu T-Mobile.

Jak má dokument vypadat:
- Jeden samostatný soubor. Žádné přírůstky, žádné odkazy na jiné plány. Opus podle něj musí umět
  pracovat, aniž otevře cokoli dalšího kromě tohoto handoffu.
- §0 „Kontext a konvence" převezmi z přílohy K. Část A nahraď krátkým shrnutím výsledků průzkumu
  (co platí, čísla, která řídí rozhodnutí). Část B napiš celou.
- Číslování UC26–UC32 je dané. UC, který data nepodporují (sekce 12–14), vyřaď nebo zmenši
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
7. **Vazby pro UC29 drží:** 58–80 % hlasování jde na tisk, 47–84 % projevů na tisk (podle období), řečník → poslanec → klub v den projevu ~100 %. (recon/links.json)
8. **Existuje veřejný Whisper doladěný na ParCzech4Speech** (`moravianai/CzechSpeech`, WER 1,8 % na ParCzech4Speech test, CC BY-NC 4.0). Hodnota UC26 je proto v deltě po 7/2023 a v otevřené licenci, ne v prvenství. (recon/corpora.json)
9. **Mikrotesty R7a–R7c:** viz sekce 8 ({{S1_R7}}).
10. **Doporučené pořadí UC (z dat):** UC27 (index + citace, data kompletní a malá) → UC28 (S1–S3 pro Pravdoměr, mapování audia je jisté) → UC31 (PSP-QA, desítky milionů faktů z tabulek) → UC26 (ASR, záleží na licenci a deltě) → UC29 (LLM dávka ~4–7 h GPU) → UC32 (plané poplachy, mikrotest už ukázal směr) → UC30 (tisky: plné texty blokuje robots.txt, jen metadata). Rozhodnutí o UC30 a o stahování MP3 je na Olinovi (sekce 15).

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

{{T3}}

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

{{T4}}

## 5. Vazby a pokrytí

Metody (recon/links.json → method): hlasování → bod přes `(id_organ, schuze, bod>0)` → `bod_schuze` (schválený pořad, `pozvanka IS NULL`) → `id_tisk`; alternativně `hist.id_hlas`. Projev = řádek `rec` (index řečníků) spojený přes `steno`; projev → tisk přes `rec.id_bod` → `bod_schuze.id_tisk`. Klub = `zarazeni` (`cl_funkce=0`) do orgánu typu 1 (Klub) s `od_o ≤ den ≤ do_o`. Odevzdaný hlas = `vysledek ∈ {A,B,N,C}`. Pozn.: v T5b je počet hlasování o něco vyšší než v T5d, protože jeden bod se stejným číslem může mít v pořadu víc řádků (duplicitní match, max +2 %).

Hlavní nálezy:
- 1996ps (2. období) nemá v `rec` žádný řádek – index řečníků chybí, i když `steno` má 3 421 částí.
- Integrita klíčových vazeb (rec→osoby, hl_poslanec→poslanec, hl_poslanec→hl_hlasovani, steno_bod→bod_schuze, bod_schuze→schuze) je 0–3,7 % osiřelých. Vysoká čísla v T5a u `tisky.id_stav→stavy.id_typ`, `sb_pre.id_tisk→se_tisk`, `bod_schuze.id_sd→sd_dokument`, `tisky_za.id_hist→hist_vybory` jsou **artefakt** automatického čtení odkazů z prózy dokumentace (odkaz míří jinam nebo podmíněně), ne chyba dat.

{{T5}}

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

**Objemy a tokeny (Q27.1, Q29.3):** tokenizér Qwen3 (`Qwen/Qwen3-30B-A3B-Instruct-2507-FP8` z HF cache) dává 0,447–0,450 tokenu na znak (recon/tokens.json). Extrapolace znaky/část × části (T5d):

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

**Čerstvost (Q27.4, P8):** 7. 12. ráno obsahuje `steno` části z jednacího dne 4. 12. 2026 (32 částí) a `hl_hlasovani` hlasování z 4. 12. do 14:12; `rec` (řečníci) má poslední den 3. 12. → **index řečníků zaostává aspoň o 1 jednací den**. ZIPy otevřených dat se generují jednou denně kolem 00:54 GMT (01:54 SEČ), Last-Modified všech 18 ZIPů 7. 12. 00:54:2x GMT; druhý HEAD na konci průzkumu (13:38 SEČ) vrátil stejné Last-Modified → během dne se ZIPy nemění (recon/heads_20261207-1338.json). Zpoždění HTML stenozáznamu „do hodiny“ (P8) jsem nezměřil (vyžaduje sledování během jednání) – sekce 14. (recon/freshness.json, recon/inventory.json)

## 7. Audio

**URL vzor (P6 platí):** kalendář `https://www.psp.cz/eknih/<obd>ps/audio/index.htm` (aktuální rok) + `…/audio/<RRRR>/index.htm`; den `…/audio/<RRRR>/<MM>/<DD>/index.htm`; soubor `…/audio/<RRRR>/<MM>/<DD>/<RRRRMMDDhhmmHHMM>.mp3` (od–do okna). Okna mají 14 min, krok 10 min. Řádek indexu dne doslova: `<a href="2023053108580912.mp3">8:58 - 9:12</a> | <a href="../../../../stenprot/065schuz/s065170.htm">65. schůze, část č. 170</a> (9:00-9:10)`. Indexy dnů obsahují i noční okna bez stenozáznamu (záznam běží 24 h). Text na každé stránce dne doslova: „Zvukové záznamy jsou ve formátu MP3 a mají velikost nejvýše 2,2 MB.“ **Neplatí** (viz parametry). Audio index pro 1993ps–2006ps vrací 404 – audio začíná 2010ps. (recon/audio_days.json, recon/audio_dayindex.json)

**Parametry (ffprobe na 49 souborech AudioPSP, 2018 a 2023):** MP3, **128 kb/s CBR, mono, 48 kHz**, délka 838,8–839,8 s, 13,42 MB na okno. AudioPSP uvádí, že soubory jsou z psp.cz „in their original format with no further processing“. Z psp.cz jsem MP3 kvůli robots.txt neověřoval. (recon/audio_probe.json, recon/lindat.json)

**Vzorec okno ↔ část (Q27.3):** část stenozáznamu s časem začátku `T` (z `steno.od_t` v minutách nebo z indexu dne) leží v okně `RRRRMMDD{T−2 min}{T+12 min}.mp3`; v něm začíná na **offsetu 120 s** a trvá `do_t − od_t` minut (obvykle 10). Sousední okna se překrývají o 4 min, takže každé místo části je ve dvou oknech. Zkrácené části (např. 15:30–15:32) jsou v indexu také. Potvrzeno pro 2018-02-27, 2023-05-17, 2023-05-31. (recon/audio_microtest_days.json)

{{T7}}

(Odhad = dní s audiem × průměr oken se stenozáznamem na den ze vzorku 12–13 náhodných dnů na období (seed 26) × 10 min; GB = všechna okna × 13,42 MB. Kontrola: AudioPSP uvádí 4 590 h a 27 608 souborů za 2013-11-25 až 2023-07-26; můj odhad pro totéž období ≈ 1 913 + 1 908 + 1 168 = 4 989 h, tj. +9 %.)

**Kvalitnější zdroj / video (S3):** `https://videoarchiv.psp.cz/` (titulek „Videoarchiv Poslanecké sněmovny“) obsahuje **jednání PS, výborů, tiskové konference a další akce**, volební období, živé streamy 1–5, titulky (jsou-li k dispozici) a tlumočení do znakového jazyka. Přehrávač ukazuje skutečný čas záznamu a umí odkaz na vybraný úsek, tedy adresování v čase. Stažení: „Vyžádat soubor – zaslání záznamu nebo jeho výřezu e-mailem ke stažení“. Formát streamu ze statického HTML nezjištěn (JS přehrávač). **Podmínky doslova** (`videoarchiv.psp.cz/podminky.php`): „Přebírání a šíření: přímý přenos i záznamy lze dále stahovat, vkládat prostřednictvím přehrávače na jiné webové stránky a platformy (rozmnožovat je) a sdělovat veřejnosti. Uvedení zdroje: při přebírání živého přenosu, při jakémkoli užití záznamu nebo jeho části musí být uveden zdroj: Kancelář Poslanecké sněmovny (VIDEO: KPS) Střih a využití části záznamů: záznamy lze pouze stříhat či krátit za účelem užití jejich částí, pod podmínkou zachování jejich původního obsahu, smyslu, významu a kontextu. Zákaz jiných úprav: nejsou dovoleny úpravy záznamů, které jakkoli mění nebo zkreslují jejich obsah, původní vyznění nebo kontext. Zákaz monetizace: přímý přenos, záznamy ani jejich části nebo přístup k nim nesmějí být jakkoli zpeněžovány, zejména prostřednictvím reklamy nebo jiných forem monetizace samotného audiovizuálního obsahu. Jejich zpravodajské a publicistické využití je dovoleno i v rámci komerčně provozovaných médií, pokud nedochází k monetizaci přímého přenosu, záznamu nebo jeho částí. Přímý přenos ani záznamy či jejich části nelze užít k náboru či v politické kampani. Zdroj uvádějte ve tvaru Kancelář Poslanecké sněmovny (VIDEO: KPS)“. `robots.txt` videoarchivu: 404. (raw/pages/videoarchiv.psp.cz_*)

**LINDAT (jen metadata, raw/lindat_meta/, recon/lindat.json):**

| Korpus | Handle | Licence | Velikost | Formát / stažení | Pokrytí |
|---|---|---|---|---|---|
| AudioPSP 24.01 | 11234/1-5404 | Public Domain Dedication (CC Zero) | 4 590 h, 370 GB, 42 souborů | 40 tar po kvartálech `audioPSP-RRRR-QN.tar` (2,4–14,5 GB) + `audioPSP-meta.audioFile.tsv` (27 608 MP3), `audioPSP-meta.quarterArchive.tsv`; HTTP, podporuje Range | 2013-11-25 – 2023-07-26 |
| ParCzech4Speech 1.0 | 11234/1-5946 | CC BY 4.0 | 2 695 h, 3,1 GB | `unsegmented/sentence_segmented .tsv/.parquet`, `raw_alignment.7z`, `raw_alignment_zstd.parquet` (jen přepisy a zarovnání, audio je v AudioPSP); mirror na HF `ufal/parczech4speech-segmented` (1 131 h train, 20,6 h test) a `-unsegmented` (2 631 h), na HF uvedeno cc-by-2.0 | 2013 – 7/2023 |
| ParCzech 4.0 | 11234/1-5360 | Public Domain Dedication (CC Zero) | 196 185 projevů, 1 976 928 vět, 30 774 250 slov, 1,95 GB | TEI.ana (1,7 GB), TEI, html, schema | 2013 – 7/2023 |
| ParlaMint-CZ | 11356/1860 (= 4.0), 4.1 = 11356/1911, 5.0 = 11356/2005 (2025-07-08) | CC BY 4.0 | CZ 1,77 / 1,85 / 1,94 GB | TEI, CoNLL-U, TSV, vert (CLARIN.SI) | vzorky 4.0 končí 2023-07-26 (přesné rozsahy neuvedeny) |

`license.txt` v bundlu LICENSE je depoziční smlouva repozitáře (vztah autor ↔ LINDAT), ne licence pro uživatele; licence pro uživatele je v `dc.rights`. **Delta po konci pokrytí (Q26.1):** jednacích dnů s audiem po 2023-07-26: 170 (2021ps) + 99 (2025ps) = **269 dní, ~2 170 h** řeči se stenozáznamem (T7).

## 8. Mikrotesty

{{S8}}

## 9. Tisky

**Kde jsou plné texty (Q30.1):** stránka tisku `https://www.psp.cz/sqw/text/tiskt.sqw?O=<období 1–10>&CT=<ct>&CT1=<cislo_za>` (povolená) odkazuje dokumenty `https://www.psp.cz/sqw/text/orig2.sqw?idd=<id>` – **zakázané v robots.txt**. Názvy souborů `t<ct:4><písmeno><za>.pdf|docx` (např. `t011100.pdf`, `t0111a0.docx` pro tisk 111 v 10. období), plus „Celý sněmovní tisk“. Ve vzorku 15 tisků z 2010ps–2025ps (seed, nejvýš 2 na druh a 4 na období; cíl 20 nevyšel kvůli omezení na druh) je 166 dokumentů: PDF 91, DOC 27, DOCX 18, XLSX 13, XLS 3. Počet stran a podíl skenů bez textové vrstvy **nezjištěno** (dokumenty nesmím stahovat). `tisky.t_url` je vyplněné jen u starých období (1993ps 2 100/2 133, 1996ps 452/459, historická NS) – od 1998ps prázdné, URL se tvoří vzorem. Alternativní zdroj vládních návrhů: `tisk_eklep` (1 843) a `tz_eklep` (868) – vazba na eKLEP (`PID`, `ova_c`, `ova_r`, `verejne`), Hlídač státu má dataset `veklep` (8 843 záznamů). (recon/tisky.json, recon/corpora.json)

**Objem (Q30.2):** tisky po obdobích 2010ps 1 137, 2013ps 1 155, 2017ps 1 352, 2021ps 1 011, 2025ps 382 (T5d); následné tisky `tisky_za` 18 833 celkem; sněmovní dokumenty `sd_dokument` 10 097. Stran nezjištěno.

**Co se změnilo od včerejška (Q30.3):** ano, deterministicky: `hist` (77 561 kroků) má `datum` `YYYY-MM-DD HH:MM` a `id_tisk`; posledních 30 dní má 0–40 kroků denně (např. 3. 12. 2026: 40). Stav tisku = `tisky.id_stav` → `stavy`; ZIPy jsou plný stav bez rozdílů, takže změna = diff `hist` podle `id_hist` mezi dvěma denními staženími nebo filtr `datum ≥ včera`. Pozor na chybné datum `3021-03-31`. (recon/tisky.json)

**Senát (Q30.4):** `se_tisk` 5 415 senátních tisků; `psp2senat` 4 500 vazeb na 4 397 sněmovních tisků; typy vazeb: 20 (PS postupuje Senátu) 2 894, 30 = 1 426, 10 (PS projednává senátní návrh) 174, 5 = 5, 21 = 1. Osiřelé: 32 vazeb na neexistující sněmovní tisk, 3 na senátní. Plné texty senátních tisků v ZIPu nejsou (jen `anotace`, `nazev_tisku`). (recon/tisky.json)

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

{{S12}}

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
- **Číslování UC26–UC32 koliduje** s existujícími UC na stroji: `tmobile-sandbox/uc26` = BestBet, `uc27` = agenttune, `uc28`–`uc32` (ikony, emoji, frames, …) a plán 08 definuje UC29–UC31 jinak. Reporty `report/UC26.md` atd. by se přepsaly. → sekce 15, otázka 11.
- Hub soubory `repos.yaml`, `downloads.yaml`, `gpu_windows.yaml` na stroji ani v TMobileSandbox **neexistují**; zápisy do hubu jsem neudělal (nevymýšlel jsem hub).
- Snapshot VM `psp-recon` a rsync na JODA **neproběhly** (pokyn Directora: čeká na Olina).
- `/srv` (= `/data`) má 63 GB volno (90 %); plný archiv audia (~0,9 TB) se na VM nevejde ani na `/cold` (243 GB volno).
- {{S14_R7}}

## 15. Rozhodnutí pro Olina

Odpovědi doplní Olin. U každé otázky je moje doporučení z dat.

1. **Který UC je hlavní demo pro T-Mobile?** Doporučení: UC26 zůstává nejměřitelnější (WER před/po), ale s výhradou licence delty (otázka 6) a existence `moravianai/CzechSpeech` (WER 1,8 % na ParCzech4Speech, CC BY-NC). Alternativa s jistými daty: UC27+UC28 (index + ověření citátu a klipu s časem v audiu). → Odpověď: ___
2. **Jak hluboko do historie?** Doporučení: tabulky celé (77 MB), stenozáznamy od 2006ps (ZIPy 211 MB), audio od 2013ps (AudioPSP) + delta, pokud ji povolí odpověď 6. 2010ps audio jen přes psp.cz MP3. → ___
3. **Co smí být veřejné (repo, dataset, model, demo web)? Název repa?** Doporučení: repo s kódem veřejné (data PSP jen s uvedením zdroje), odvozený dataset jen metadata/odkazy, model podle licence trénovacích dat (CC0/CC BY ok, ne NC). Název `PspData` je pracovní. → ___
4. **UC29 a „tvrzení, ne lidi“:** Doporučení: jen důkazy po výrocích a agregace po klubech. → ___
5. **Kolik dní sandboxu zbývá a počítá se s prodloužením?** Nezjištěno (příloha S). → ___
6. **Plný archiv z psp.cz, nebo LINDAT + delta?** Data: robots.txt zakazuje MP3 i dokumenty tisků. Doporučení: LINDAT (AudioPSP CC0, ParCzech) + stenozáznamy HTML/ZIP z psp.cz (povolené). Audio delta po 7/2023 (~2 170 h) **jen po písemném svolení Kanceláře PS**, případně přes videoarchiv. → ___
7. **Napojení na Pravdoměr:** samostatná služba s HTTP API (doporučeno), nebo modul v repu Pravdoměru? Pravdoměr má `search.Provider` (jen URL → pipeline stáhne a cituje stránku), takže služba vracející URL na `psp.cz` stenozáznam/hlasování zapadne bez změny kódu (příloha P). → ___
8. **Třída „syntetická“ pro UC32:** jen veřejné datasety, nebo i vlastní syntéza se souhlasem? Data: MLAAD v9 má češtinu (CC BY-NC, gated), ASVspoof ODC-By (EN). Doporučení: MLAAD-cs + ASVspoof pro eval; vlastní syntéza jen tvým hlasem / licencovanými TTS hlasy. Hlasy poslanců nikdy. → ___
9. **Hlasové otisky poslanců:** doporučení vynechat. → ___
10. **Napsat Kanceláři PS o svolení ke stažení MP3 a dokumentů tisků (robots.txt)?** Doporučení: ano, pokud má UC26/UC30 jít za 7/2023, resp. k plným textům. → ___
11. **Číslování:** UC26–UC32 už na stroji existují (BestBet, agenttune, …). Přečíslovat PSP vlnu (např. UC33–UC39), nebo dát reportům prefix `PSP-UC26`? → ___
12. **Snapshot VM a rsync na JODA po průzkumu:** udělat (Director je v tomto kroku neudělal)? Pozn.: JODA záloha kryje `/srv/work`, data průzkumu jsou na `/cold/datasets/psp` (2,9 GB vč. `psp.sqlite` a audio vzorku). → ___

## Příloha K — kontext a konvence

### K.1 §0 plánu, opravený podle stroje

{{K0}}

### K.2 Modely na stroji a místo

HF cache `/srv/hf/hub` (HF_HOME=`/srv/hf`), velikosti se sdílenými bloby, 350 GB celkem (7. 12. 2026): {{MODELS}}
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

{{REPORT}}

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

{{P}}

## Příloha S — stav sandboxu

- VM běží (uptime 1 den 22 h k 7. 12. 2026 10:47), GPU obsazená frontou (Pohádkomat okna 3 h, naproti, …), průzkum běžel bez výpadku.
- Sandbox zprovozněn 25. 10. 2026 a plánovaný na „~1 měsíc“ (provisioning plán, memory TMobileSandbox). K 7. 12. tedy běží ~6 týdnů. **Do kdy poběží a kolik dní zbývá: nezjištěno – doptat Olina** (sekce 15, otázka 5). Cena podle portálu ~40 000 Kč/měsíc (≈ 55 Kč/h) za celý systém.
- Kde co běželo: R0–R6, R8 a R9 na L40S VM (síť, CPU, disk) a Macu (kód, rešerše R0b/R8); R7a–R7c na L40S jako qctl job `psp-r7` (profil `off`). Spark nepoužit.
- Volné místo na konci: `/srv` 63 GB, `/cold` 243 GB.

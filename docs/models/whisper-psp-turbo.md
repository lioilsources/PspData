# whisper-psp-turbo — MODEL_CARD (návrh)

Model se nezveřejňuje bez pokynu Olina (E6). Čísla doplní `report/UC33.md` po dokončení T1.

## Základ

- `openai/whisper-large-v3-turbo` (MIT), celý model doladěný, jazyk `cs`, úloha `transcribe`, bez časových značek.

## Data

| Sada | Licence | Použití |
|---|---|---|
| ParCzech4Speech 1.0, varianta `sentence-segmented` (ÚFAL MFF UK, LINDAT, handle 11234/1-5946; HF `ufal/parczech4speech-segmented`) | CC BY 4.0 (LINDAT; odznak na HF uvádí cc-by-2.0, viz U2) | trénink (shardy `train`, dva ze tří), dev, test |
| AudioPSP 24.01 (ÚFAL MFF UK, LINDAT, handle 11234/1-5404) | CC0 | zvuk, z něhož ParCzech4Speech vychází; dlouhé nahrávky pro sadu L |
| FLEURS `cs_cz` (Google, HF `google/fleurs`) | CC BY 4.0 | příměs do tréninku 3×, test F |
| Stenozáznamy Poslanecké sněmovny PČR, psp.cz | veřejné dílo | reference pro sadu L |

VoxPopuli cs se nepřimíchává (U5 není uzavřené). Řečníci dev a test jsou z tréninku vyřazeni.
Model nebyl trénován na `moravianai/CzechSpeech` ani na jeho datech (CC BY-NC, E3).

## Licence výsledku

CC BY 4.0. Uvádějte: „ParCzech4Speech 1.0, AudioPSP 24.01 (ÚFAL MFF UK, LINDAT), FLEURS (Google);
Poslanecká sněmovna PČR, psp.cz“.

## Měření

Viz `recon/uc33_bench.json` (WER, WER bez číslic, CER, RTF, VRAM; sady P, P-short, F, L) a `recon/uc33_ft.json`.

## Omezení

- Stenozáznam je redigovaný, takže WER proti němu (sada L) zahrnuje i redakci, nejen chyby modelu.
- Číslovky se nepřevádějí. WER se proto uvádí i bez segmentů s číslicemi.
- Krátké úseky (pod 4 s) jsou u Whisperu známá slabina (vymýšlení a opakování). Měří se zvlášť (P-short).
- Žádné klonování ani syntéza hlasu. Řečník slouží jen k dělení sad.

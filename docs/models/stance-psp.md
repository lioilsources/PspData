# stance-psp — MODEL_CARD (návrh)

Klasifikátor postoje řečníka k tisku v jednom vystoupení. Má šest tříd: `for | against | conditional | neutral | unclear | none`.
Nenasazuje se, dokud není změřen proti zlatému vzorku (E8). Nezveřejňuje se bez pokynu (E6).

## Základ

- `jhu-clsp/mmBERT-base` (MIT), vstup až 2 560 tokenů. Pro srovnání `FacebookAI/xlm-roberta-large` (MIT), 512 tokenů (začátek a konec projevu).

## Data

- Štítky učitele z dávky `extract-v1` (Qwen3-30B-A3B-Instruct-2507) nad stenozáznamy Poslanecké sněmovny PČR (psp.cz).
- Štítky `for` a `against` se do tréninku berou jen s confidence ≥ 0,8.
- Vstup: název bodu, název tisku a text projevu. **Bez jména a klubu řečníka.**
- Dělení po schůzích: test-A jsou jiné schůze téhož období, test-B je celé 2025ps (posun v čase). Zlatý vzorek se do tréninku nikdy nedostane.

## Měření

`recon/uc36_distill.json`: makro-F1 proti učiteli, přesnost for/against proti zlatu, rozptyl mezi kluby a ECE.
`recon/uc36_onnx.json`: shoda ONNX int8 s PyTorch a rychlost na CPU.

## Omezení

Model hodnotí výrok v projevu, ne člověka. Na zlatém vzorku se měří stejně pro všechny kluby a rozptyl mezi kluby se uvádí.
Učitel sám chybuje, takže shoda s učitelem neznamená správnost.

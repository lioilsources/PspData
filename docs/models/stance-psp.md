# stance-psp — MODEL_CARD (návrh)

Klasifikátor postoje řečníka k tisku v jednom vystoupení. Má šest tříd: `for | against | conditional | neutral | unclear | none`.
Nenasazuje se, dokud není změřen proti zlatému vzorku (E8). Nezveřejňuje se bez pokynu (E6).

## Základ

- Doporučený: `FacebookAI/xlm-roberta-large` (MIT), 512 tokenů (začátek a konec projevu). Na test-A má macro-F1 63,0 a ECE 0,087.
- Srovnání: `jhu-clsp/mmBERT-base` (MIT), vstup až 2 560 tokenů. Na test-A má macro-F1 61,8, ale int8 ho poškozuje.

## Data

- Štítky učitele z dávky `extract-v1` (Qwen3-30B-A3B-Instruct-2507) nad stenozáznamy Poslanecké sněmovny PČR (psp.cz).
- Štítky `for` a `against` se do tréninku berou jen s confidence ≥ 0,8.
- Vstup: název bodu, název tisku a text projevu. **Bez jména a klubu řečníka.**
- Dělení po schůzích: test-A jsou jiné schůze téhož období, test-B je celé 2025ps (posun v čase). Zlatý vzorek se do tréninku nikdy nedostane.

## Měření

`recon/uc36_distill.json`: makro-F1 proti učiteli, přesnost for/against proti zlatu, rozptyl mezi kluby a ECE.
`recon/uc36_onnx.json`: shoda ONNX int8 a float32 s PyTorch, přesnost proti učiteli, rychlost a paměť na 2 jádrech.
Zlatý vzorek zatím není, takže brány pro použití (pro/proti proti zlatu, třída V, rozptyl mezi kluby) nejsou změřené.

## Soubory

`$PSP_DATA/models/stance-psp/<žák>/`:
- `best/` — PyTorch a tokenizer;
- `model.onnx` + `model.onnx.data` — float32;
- `model.int8.onnx` — dynamická int8, po kanálech; u XLM-R stojí 2,3 bodu přesnosti, u mmBERT 12.

## Omezení

Model hodnotí výrok v projevu, ne člověka. Na zlatém vzorku se měří stejně pro všechny kluby a rozptyl mezi kluby se uvádí.
Učitel sám chybuje, takže shoda s učitelem neznamená správnost.

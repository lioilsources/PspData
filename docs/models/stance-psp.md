---
language: cs
license: mit
base_model: FacebookAI/xlm-roberta-large
library_name: transformers
pipeline_tag: text-classification
tags: [stance-detection, czech, parliament, onnx]
---

# stance-psp-xlmr

Postoj řečníka k projednávanému tisku v jednom vystoupení v Poslanecké sněmovně PČR. Šest tříd: `for | against | conditional | neutral | unclear | none`.

**Výzkumný model:** měřený je jen proti štítkům učitele (LLM), ne proti ručním štítkům. Nepoužívejte ho k hodnocení konkrétních lidí.

## Použití

Vstup má tvar `Bod: <název bodu>\nTisk: sněmovní tisk <číslo> – <název>\n\n<text projevu>`, bez jména a klubu řečníka. Model bere 512 tokenů. Delší vstup se při tréninku zkracoval na začátek a konec, takže běžné oříznutí konce dá horší výsledek:

```python
import torch
from transformers import AutoModelForSequenceClassification, AutoTokenizer
name = "Ol1n/stance-psp-xlmr"
tok = AutoTokenizer.from_pretrained(name)
model = AutoModelForSequenceClassification.from_pretrained(name).eval()

def encode(text, keep=510):
    x = tok(text, add_special_tokens=False)["input_ids"]
    if len(x) > keep:
        x = x[: keep // 2] + x[-(keep - keep // 2):]
    return torch.tensor([[tok.cls_token_id] + x + [tok.sep_token_id]])

ids = encode("Bod: …\nTisk: sněmovní tisk 1 – …\n\nVážené kolegyně, …")
with torch.no_grad():
    p = model(input_ids=ids, attention_mask=torch.ones_like(ids)).logits.softmax(-1)[0]
print({model.config.id2label[i]: round(v, 3) for i, v in enumerate(p.tolist())})
```

## Soubory

- `model.safetensors`: PyTorch.
- `onnx/model.onnx` a `onnx/model.onnx.data`: float32, štítky shodné s PyTorchem na 300 projevech.
- `onnx/model.int8.onnx`: dynamická int8. Se štítky PyTorchu se shoduje jen v 85 % a stojí 2,3 bodu přesnosti, na 2 jádrech CPU zvládne 2,2 projevu/s.

## Data

- 78 506 projevů 2006–2025 ze stenozáznamů (psp.cz), štítky učitele Qwen3-30B-A3B-Instruct-2507.
- Štítky `for` a `against` jen s jistotou učitele ≥ 0,8.
- Dělení po schůzích: test-A jsou jiné schůze týchž období, test-B je celé období od roku 2025.

## Měření proti učiteli

| Sada | n | Macro-F1 | Přesnost | ECE |
|---|---|---|---|---|
| test-A | 15 416 | 63,0 | 69,2 % | 0,087 |
| test-B | 5 498 | 61,9 | 66,1 % | 0,112 |

## Omezení

- Učitel sám chybuje: s nezávislým rozhodčím (Qwen3-32B) se u všech šesti tříd shoduje jen ve 45–53 % projevů. Shoda s učitelem tedy neznamená správnost.
- Proti ručním štítkům ani rozptyl mezi kluby zatím měřený není.
- Model hodnotí výrok v projevu, ne člověka.

## Licence a zdroje

MIT jako základní model. Zdroj textu: Poslanecká sněmovna PČR, psp.cz. Kód a měření: https://github.com/lioilsources/PspData

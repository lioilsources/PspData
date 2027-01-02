# Plán 2 — odpovědi na otevřené otázky U1–U15

Stav k 2026-12-09. Čísla jsou z `recon/*.json`.

| # | Odpověď | Zdroj |
|---|---|---|
| U1 | HF splity jsou proti kartě prohozené: HF `dev` má 11 434 segmentů a 20,65 h (karta: test 11 379 a 20,63 h), HF `test` 5 123 segmentů a 10,15 h (karta: dev 5 094 a 10,14 h). Zvuk je FLAC 48 kHz. `__key__` je pořadové číslo (`0000000000`). Sousedy pozná `start/end_token_id` (`ps2013-004-02-004-031.u2.p2.s2.w1`); v pořadí tarů sousedí 53 % dev segmentů. Naše sada „P“ (HF test) je tedy kartový dev. | `recon/pc4s_inspect.json` |
| U2 | Na HF má sada odznak CC BY 2.0, LINDAT uvádí CC BY 4.0 (handle 11234/1-5946). Obojí je v kartě modelu `docs/models/whisper-psp-turbo.md`. | HF API, karta |
| U3 | Práh `wav2vec_rec_edit_dist / znaky` = 0,00926 (95. percentil dev). Vyřadil 24 537 segmentů, dalších 27 419 vypadlo na délce (1–30 s). Vyřazené vzorky jsou hlavně krátké pozdravy a ukončené věty, kde wav2vec zkomolil slova („Dobrý den vám všem.“ → „dobrýdon vam šem“). | `recon/pc4s_inspect.json`, `recon/uc33_data.json` |
| U4 | Po vyřazení 59 testovacích řečníků a filtrech zbude 732,7 h ParCzech4Speech (2 ze 3 train shardů, 460 tis. segmentů na disku). Po sloučení na ≤ 28 s je to 272 975 položek, s FLEURS 3× celkem 281 408 položek a 758 h. | `recon/uc33_data.json` |
| U5 | FLEURS je CC BY 4.0, přimíchán 3×. VoxPopuli má na HF CC0-1.0 a „other“; nepřimíchán, zůstává otevřený. | HF API |
| U6 | Vlastní smyčka v PyTorch s transformers 4.57: bf16 autocast, gradient checkpointing (jen `use_reentrant=False`, jinak chyba druhého průchodu backwardem). Dávka 16 × akumulace 4 se vejde do 19,5 GB VRAM a dává 607 kroků/h, takže 3 epochy trvají ~21,7 h. | `recon/uc33_pilot.json` |
| U7 | Nezjištěno. Vyžaduje dotaz přes Directora; na SPARKu jsme nic nespouštěli. Export modelu je připravený jako safetensors a CTranslate2 float16 (formát faster-whisper). | — |
| U8 | LINDAT dává na jedno spojení 80–100 MB/s bez pozorovaných limitů. 40 kvartálních tarů (370 GB) se stáhlo za ~6 h; ze všech 27 608 MP3 se nepodařilo dekódovat 2. | `audio/done/*.json` |
| U9 | 2006ps: text leží v tabulkovém layoutu mezi `<!-- eh -->` a `<!-- sf -->` a kotvy `rN` se číslují jinak než `rec`. 2010ps a 2013ps: kotvy jako 2021ps; dvojitá příjmení (např. Pokorná Jermanová) má hlavička jen zčásti. 2017ps: anonymní kotvy, řečník se určuje podle příjmení v hlavičce. | `internal/steno`, `recon/base_quality_*.json` |
| U10 | Na VM mají profil jen Qwen3-32B (A), Qwen3-30B-A3B (L, K) a Qwen3-8B (S). Gemma, Mistral, EuroLLM, Nemotron ani Qwen3.6 profil nemají. Nespouštěli jsme je, nový profil bez Directora nezakládáme. | `qctl` |
| U11 | sentence-transformers 5.7: vlastní smyčka (MNRL s tvrdými negativy, Matryoshka 1024/512/256 jako součet ztrát). Dotazy mají prompt „Instruct: …\nQuery:“, dokumenty žádný. Tokenizér vrací i netensorová pole, ta se musí propustit. Základní recall@10 54,1 % jsme reprodukovali před doladěním. | `recon/uc34_emb.json` |
| U12 | Čeká na destilaci postoje (UC36): žák se trénuje až po extrakci 2021ps a 2025ps. | — |
| U13 | ASVspoof 2019 LA (ODC-By) a In-the-Wild (Apache-2.0) jsou stažené a změřené. MLAAD má složku `fake/cs`, ale licence je CC BY-NC 4.0 (nekomerční). Nestahovali jsme, čeká na E4. | HF API, `recon/detector_calibration.json` |
| U14 | NeMo se nainstalovalo napoprvé ve vlastním venv (torch 2.9.1+cu128). Canary-1b-v2 i Parakeet-tdt-0.6b-v3 běží. | `recon/uc33_bench.json` |
| U15 | Qwen3-8B má Apache-2.0 a na HF i nekvantizované bf16 váhy. Je to kandidát pro LoRA, pokud `struct-v2` nebude stačit. | HF API |

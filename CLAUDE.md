# PspData — pravidla repa

- Zadání: plán `09-PSP_PLAN.md` (repo sandboxu, `Prompts/`). Část A (průzkum) hotová → `PSP_RECON_HANDOFF.md`. Část B jen podle nové verze plánu od Fable.
- Stack: Go pro pipeline a CLI (`cmd/psp`), Python jen pro ML (`ml/`, uv venv, `python -I`). Žádné nové shell skripty (výjimka `ml/run_microtests.sh` jako qctl obal).
- Data mimo repo: `$PSP_DATA` (L40S: `/cold/datasets/psp`). Do gitu jen kód a `recon/*.json` bez osobních údajů.
- psp.cz: dodržovat robots.txt (žádné `*.mp3`, `orig2.sqw`, `/doc/`), 1 req/s, UA `PspData-recon/0.1 (+https://olin.now)`.
- GPU na L40S jen přes `~/bin/qctl add -`, nikdy mimo frontu.
- `$L40S_REPO` = kopie repa sandboxu na L40S VM (`bench/`, `MODEL_NOTES.md`, `50_vllm/`); proměnnou nastav před spuštěním skriptů a `psp gpulog`.
- Gate: `go vet ./... && go build ./...`.
- Repo je zatím jen lokální; název a veřejnost rozhodne Olin.

# PspData — pravidla repa

- Zadání: část A (průzkum, plán `09-PSP_PLAN.md` v TMobileSandbox/Prompts) hotová → `PSP_RECON_HANDOFF.md`. Část B (implementace) má dva plány v `Prompts/`: `01-PSP_PROJEKT_PLAN.md` (samostatný projekt, rozhodnutí D1–D5 v §21) a `02-PSP_UC_PLAN.md` (UC na L40S s dolaďováním a celou historií, rozhodnutí E1–E9 v §19). Rozhodnutí patří Olinovi.
- Stack: Go pro pipeline a CLI (`cmd/psp`), Python jen pro ML (`ml/`, uv venv, `python -I`). Žádné nové shell skripty (výjimka `ml/run_microtests.sh` jako qctl obal).
- Data mimo repo: `$PSP_DATA` (L40S: `/cold/datasets/psp`). Do gitu jen kód a `recon/*.json` bez osobních údajů.
- psp.cz: dodržovat robots.txt (žádné `*.mp3`, `orig2.sqw`, `/doc/`), 1 req/s, UA `PspData-recon/0.1 (+https://olin.now)`.
- GPU na L40S jen přes `~/bin/qctl add -`, nikdy mimo frontu.
- Gate: `go vet ./... && go build ./...`.
- Repo je zatím jen lokální; název a veřejnost rozhodne Olin.

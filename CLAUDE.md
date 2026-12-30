# PspData — pravidla repa

- Zadání: část A (průzkum, plán `09-PSP_PLAN.md` v `Prompts/` repa sandboxu) hotová → `PSP_RECON_HANDOFF.md`. Část B (implementace) má dva plány v `Prompts/`: `01-PSP_PROJEKT_PLAN.md` (samostatný projekt, rozhodnutí D1–D5 v §21) a `02-PSP_UC_PLAN.md` (UC na L40S s dolaďováním a celou historií, rozhodnutí E1–E9 v §19). Rozhodnutí patří Olinovi.
- Stack: Go pro pipeline a CLI (`cmd/psp`), Python jen pro ML (`ml/`, uv venv, `python -I`). Žádné nové shell skripty (výjimka `ml/run_microtests.sh` jako qctl obal).
- Data mimo repo: `$PSP_DATA` (L40S: `/cold/datasets/psp`). Do gitu jen kód a `recon/*.json` bez osobních údajů.
- psp.cz: dodržovat robots.txt (žádné `*.mp3`, `orig2.sqw`, `/doc/`, `hlasy.sqw`, `hlasovani.sqw`), 1 req/s, UA `PspData/1.0 (+https://olin.now)`, rozpočet na běh `PSP_FETCH_BUDGET_MB` (500).
- GPU na L40S jen přes `~/bin/qctl add -`, nikdy mimo frontu.
- `$L40S_REPO` = kopie repa sandboxu na L40S VM (`bench/`, `MODEL_NOTES.md`, `50_vllm/`); proměnnou nastav před spuštěním skriptů a `psp gpulog`.
- Gate: `go vet ./... && go build ./... && go test ./...`.
- Dvě databáze: `psp.sqlite` = zrcadlo PSP (staví se do `.new`, pak přejmenuje), `app.sqlite` = odvozená data s migracemi v `internal/store/migrations` (nasazenou migraci needitovat).
- Odchylka od lang.md: sloupce a klíče převzaté z PSP mají názvy z dokumentace PSP (`id_osoba`, `id_tisk`, `id_hlasovani`, `id_bod`, `id_steno`, `schuze`, `turn`), aby šly spojovat s `psp.sqlite`.
- Repo je veřejné (`lioilsources/PspData`): platí `public-repo.md`, žádné názvy disků, strojů ani interní adresy.

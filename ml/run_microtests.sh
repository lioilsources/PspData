#!/usr/bin/env bash
# qctl job psp-r7 (profile off): R7a, R7b, R7c in one GPU window, logged via bench/gpu_log.sh.
set -u
cd "$(dirname "$0")"
export HF_HOME=/srv/hf PSP_DATA=/cold/datasets/psp
read -r pid csv < <(~/tmobile-sandbox/bench/gpu_log.sh uc26_recon)
P=/cold/venvs/psp-recon/bin/python
$P -I asr_baseline/run.py; a=$?
$P -I clipmatch/run.py; b=$?
$P -I detector_fp/run.py; c=$?
kill "$pid"
python3 ~/tmobile-sandbox/bench/summarize.py "$csv" --label uc26_recon
cp /srv/work/bench/results/uc26_recon.json "$PSP_DATA/recon/gpu_uc26_recon.json" 2>/dev/null
echo "exit codes r7a=$a r7b=$b r7c=$c"
[ "$a$b$c" = "000" ]

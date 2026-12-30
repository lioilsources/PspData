#!/usr/bin/env bash
# qctl job (profile off): R7a, R7b, R7c in one GPU window, logged via bench/gpu_log.sh.
# STEPS selects microtests (default "a b c"); LABEL names the GPU log.
set -u
: "${L40S_REPO:?set to the sandbox repo with bench/gpu_log.sh}"
cd "$(dirname "$0")"
export HF_HOME=/srv/hf PSP_DATA=/cold/datasets/psp
SP=/cold/venvs/psp-recon/lib/python3.12/site-packages/nvidia
export LD_LIBRARY_PATH="$SP/cublas/lib:$SP/cudnn/lib:$SP/cuda_runtime/lib:$SP/cufft/lib:$SP/curand/lib:$SP/cuda_nvrtc/lib:${LD_LIBRARY_PATH:-}"  # CUDA 12 libs from the torch wheels (CTranslate2, onnxruntime-gpu 1.22)
STEPS=${STEPS:-"a b c"}
LABEL=${LABEL:-uc26_recon}
read -r pid csv < <("$L40S_REPO/bench/gpu_log.sh" "$LABEL")
P=/cold/venvs/psp-recon/bin/python
rc=0
for s in $STEPS; do
  case $s in
    a) $P -I asr_baseline/run.py || rc=1 ;;
    b) $P -I clipmatch/run.py || rc=1 ;;
    c) $P -I detector_fp/run.py || rc=1 ;;
  esac
done
kill "$pid"
python3 "$L40S_REPO/bench/summarize.py" "$csv" --label "$LABEL"
cp "/srv/work/bench/results/$LABEL.json" "$PSP_DATA/recon/gpu_$LABEL.json" 2>/dev/null
exit $rc

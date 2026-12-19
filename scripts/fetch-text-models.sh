#!/usr/bin/env bash
# Fetch the text-detection models used by the `text` package (build tag with_onnx) and verify
# their pinned SHA-256. Models are NOT committed; bundle the fetched files in the host
# application and give text.Config.Model the path of the one to run.
#
# Each is the ONNX file PaddlePaddle publishes on Hugging Face, tagged Apache-2.0, fetched at
# a pinned revision. docs/text-detection.md says what is and is not known of their training
# data. The package refuses a file whose SHA-256 is not one of these.
#
# Usage:  scripts/fetch-text-models.sh [DEST_DIR] [MODEL...]
# Default DEST_DIR: testdata/text_models  (gitignored)
# MODEL is PP-OCRv6_tiny_det, PP-OCRv6_small_det or PP-OCRv5_mobile_det; none means all three.
set -euo pipefail

DEST="${1:-testdata/text_models}"
shift || true
WANT=("$@")
mkdir -p "$DEST"

# verify <file> <sha256>  — exits non-zero on mismatch.
verify() {
    local f="$1" want="$2"
    local got
    # macOS ships shasum (perl); MSYS2/mingw and Git Bash ship sha256sum.
    if command -v sha256sum >/dev/null 2>&1; then
        got="$(sha256sum "$f" | awk '{print $1}')"
    else
        got="$(shasum -a 256 "$f" | awk '{print $1}')"
    fi
    if [[ "$got" != "$want" ]]; then
        echo "SHA-256 mismatch for $f:" >&2
        echo "  got  $got" >&2
        echo "  want $want" >&2
        return 1
    fi
    echo "verified $f"
}

# wanted <model>  — true when the model was asked for, or none was named.
wanted() {
    [[ ${#WANT[@]} -eq 0 ]] && return 0
    local m
    for m in "${WANT[@]}"; do
        [[ "$m" == "$1" ]] && return 0
    done
    return 1
}

# fetch <model> <revision> <sha256>  — the model's Hugging Face repository is <model>_onnx.
fetch() {
    local model="$1" rev="$2" sha="$3"
    local out="$DEST/$model.onnx"
    wanted "$model" || return 0
    if [[ -f "$out" ]] && verify "$out" "$sha" 2>/dev/null; then
        echo "already present: $out"
        return 0
    fi
    echo "downloading $model.onnx …"
    curl -fL --retry 3 --retry-delay 3 \
        "https://huggingface.co/PaddlePaddle/${model}_onnx/resolve/$rev/inference.onnx" -o "${out}.tmp"
    verify "${out}.tmp" "$sha"
    mv "${out}.tmp" "$out"
}

for m in ${WANT[@]+"${WANT[@]}"}; do
    case "$m" in
        PP-OCRv6_tiny_det | PP-OCRv6_small_det | PP-OCRv5_mobile_det) ;;
        *)
            echo "unknown model: $m" >&2
            exit 2
            ;;
    esac
done

# --- PP-OCRv6_tiny_det: the smallest and fastest, and the one to start with. 1.8 MB.
# Verified I/O: x[N,3,H,W] → fetch_name_0[N,1,H,W], H and W multiples of 32.
fetch PP-OCRv6_tiny_det 2ba1506c0380b8f0b03dd142459aac66d4421f6c \
    193bab7a04fca699a6c82e6abb5b81bdb28177f0abd4062552b04908dafb19f8

# --- PP-OCRv6_small_det: the publisher's more accurate model, at over twice the time. 9.9 MB.
fetch PP-OCRv6_small_det 28fe5895c24fd108c19eb3e8479f4ab385fbfc62 \
    d73e0058b7a8086bbd57f3d10b8bcd4ff95363f67e06e2762b5e814fe9c9410e

# --- PP-OCRv5_mobile_det: the generation before. 4.8 MB.
fetch PP-OCRv5_mobile_det e6f4fa85f00e168c862bc462aebca69eef9b3d3d \
    a431985659dc921974177a95adcfbb90fd9e51989a5e04d70d0b75f597b6e61d

echo "Done. Give text.Config.Model the path of a model in $DEST."

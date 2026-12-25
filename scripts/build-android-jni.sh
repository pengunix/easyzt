#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
JNI_DIR="${REPO_ROOT}/EasyTier/easytier-contrib/easytier-android-jni"
OUT_BASE="${SCRIPT_DIR}/../android/app/src/main/jniLibs"

if [[ ! -d "${JNI_DIR}" ]]; then
    echo "Error: EasyTier Android JNI source not found at ${JNI_DIR}" >&2
    exit 1
fi

if [[ -z "${ANDROID_NDK_ROOT:-}" && -z "${ANDROID_NDK_HOME:-}" ]]; then
    echo "Error: Please set ANDROID_NDK_ROOT (or ANDROID_NDK_HOME) to your Android NDK path." >&2
    exit 1
fi

export ANDROID_NDK_ROOT="${ANDROID_NDK_ROOT:-${ANDROID_NDK_HOME}}"

TARGETS=("arm64-v8a:aarch64-linux-android" "armeabi-v7a:armv7-linux-androideabi" "x86_64:x86_64-linux-android")

echo "Building libeasytier_android_jni.so from ${JNI_DIR}"
echo "Using ANDROID_NDK_ROOT=${ANDROID_NDK_ROOT}"

for entry in "${TARGETS[@]}"; do
    ABI="${entry%%:*}"
    RUST_TARGET="${entry##*:}"
    rustup target add "${RUST_TARGET}"
done

if [[ -x "${JNI_DIR}/build.sh" ]]; then
    (cd "${JNI_DIR}" && ./build.sh)
else
    if ! command -v cargo-ndk >/dev/null 2>&1; then
        echo "Error: cargo-ndk is required when build.sh is unavailable (cargo install cargo-ndk)." >&2
        exit 1
    fi
    (cd "${JNI_DIR}" && cargo ndk -t arm64-v8a -t armeabi-v7a -t x86_64 -o "${OUT_BASE}" build --release)
    echo "Copied .so libraries to ${OUT_BASE}"
    exit 0
fi

for entry in "${TARGETS[@]}"; do
    ABI="${entry%%:*}"
    SRC_SO="${JNI_DIR}/target/android/${ABI}/libeasytier_android_jni.so"
    DEST_DIR="${OUT_BASE}/${ABI}"
    if [[ -f "${SRC_SO}" ]]; then
        mkdir -p "${DEST_DIR}"
        cp "${SRC_SO}" "${DEST_DIR}/libeasytier_android_jni.so"
        echo "Installed ${DEST_DIR}/libeasytier_android_jni.so"
    else
        echo "Warning: ${SRC_SO} not produced" >&2
    fi
done

echo "Done. Native libraries are ready under ${OUT_BASE}"

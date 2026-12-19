#!/usr/bin/env bash
# ─── Domus OS - Build Runner ──────────────────────────────────────────────────
# Automates Buildroot cross-compilation for Raspberry Pi 4 ARM64.
# Usage:
#   ./os/scripts/build.sh [--validate-only] [--docker] [--clean] [--defconfig]
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
OS_DIR="${REPO_ROOT}/os"
BUILDROOT_VERSION="2024.02.5"
BUILDROOT_TAR="buildroot-${BUILDROOT_VERSION}.tar.xz"
BUILDROOT_URL="https://buildroot.org/downloads/${BUILDROOT_TAR}"
BUILD_WORK_DIR="${REPO_ROOT}/build/buildroot"
DOCKER_IMAGE="domus-os-builder:latest"

MODE="build"
USE_DOCKER=false

usage() {
    cat << EOF
Domus OS Build Automation Tool

Usage:
  $(basename "$0") [options]

Options:
  --validate-only   Verify BSP files, configurations, and syntax without building
  --docker          Execute the build inside the Docker build container (not hermetic/reproducible)
  --clean           Remove all previous build artifacts and temporary files
  --help            Show this help message

Examples:
  $(basename "$0") --validate-only
  $(basename "$0") --docker
  $(basename "$0")
EOF
}

# Parse command line options
while [[ $# -gt 0 ]]; do
    case "$1" in
        --validate-only)
            MODE="validate"
            shift
            ;;
        --docker)
            USE_DOCKER=true
            shift
            ;;
        --clean)
            MODE="clean"
            shift
            ;;
        --help|-h)
            usage
            exit 0
            ;;
        *)
            echo "Unknown option: $1"
            usage
            exit 1
            ;;
    esac
done

# Validation mode: check file presence and integrity
validate_bsp() {
    echo "=== Validating Domus OS BSP Configuration ==="

    local required_files=(
        "${OS_DIR}/configs/domus_rpi4_defconfig"
        "${OS_DIR}/board/raspberrypi4-64/genimage.cfg"
        "${OS_DIR}/board/raspberrypi4-64/config.txt"
        "${OS_DIR}/board/raspberrypi4-64/cmdline.txt"
        "${OS_DIR}/board/raspberrypi4-64/boot.cmd"
        "${OS_DIR}/board/raspberrypi4-64/uboot.env.txt"
        "${OS_DIR}/board/raspberrypi4-64/fw_env.config"
        "${OS_DIR}/board/raspberrypi4-64/post-build.sh"
        "${OS_DIR}/board/raspberrypi4-64/post-image.sh"
        "${OS_DIR}/systemd/data.mount"
        "${OS_DIR}/systemd/domus-storage-init.service"
        "${OS_DIR}/systemd/journald.conf"
        "${OS_DIR}/systemd/tmp.mount"
        "${OS_DIR}/rauc/system.conf"
        "${OS_DIR}/rauc/domus-os.raucm"
        "${OS_DIR}/configs/containerd-config.toml"
        "${OS_DIR}/systemd/containerd.service"
        "${OS_DIR}/systemd/domus-supervisor.service"
        "${OS_DIR}/build-container/Dockerfile"
        "${OS_DIR}/scripts/domus-storage-init.sh"
        "${OS_DIR}/scripts/domus-factory-reset.sh"
        "${OS_DIR}/scripts/domus-update-agent.sh"
        "${OS_DIR}/scripts/build-rauc-bundle.sh"
        "${OS_DIR}/scripts/generate-rauc-keys.sh"
        "${REPO_ROOT}/cmd/domus-supervisor/main.go"
    )

    for f in "${required_files[@]}"; do
        if [ ! -f "$f" ]; then
            echo "ERROR: Missing required BSP/OS file: $f"
            return 1
        fi
        echo "  [OK] $(basename "$f")"
    done

    # Verify bash scripts have execute permissions or valid syntax
    bash -n "${OS_DIR}/board/raspberrypi4-64/post-build.sh"
    bash -n "${OS_DIR}/board/raspberrypi4-64/post-image.sh"
    bash -n "${OS_DIR}/scripts/build.sh"
    bash -n "${OS_DIR}/scripts/domus-storage-init.sh"
    bash -n "${OS_DIR}/scripts/domus-factory-reset.sh"
    bash -n "${OS_DIR}/scripts/domus-update-agent.sh"
    bash -n "${OS_DIR}/scripts/build-rauc-bundle.sh"
    bash -n "${OS_DIR}/scripts/generate-rauc-keys.sh"
    echo "  [OK] Shell scripts syntax validated successfully."

    # Validate defconfig critical flags
    local defconfig="${OS_DIR}/configs/domus_rpi4_defconfig"
    grep -q "BR2_aarch64=y" "$defconfig" || { echo "ERROR: BR2_aarch64=y missing"; return 1; }
    grep -q "BR2_cortex_a72=y" "$defconfig" || { echo "ERROR: BR2_cortex_a72=y missing"; return 1; }
    grep -q "BR2_INIT_SYSTEMD=y" "$defconfig" || { echo "ERROR: BR2_INIT_SYSTEMD=y missing"; return 1; }
    grep -q "BR2_TARGET_ROOTFS_SQUASHFS=y" "$defconfig" || { echo "ERROR: SquashFS missing"; return 1; }
    grep -q "BR2_PACKAGE_CONTAINERD=y" "$defconfig" || { echo "ERROR: containerd package missing (unit would have no binary)"; return 1; }
    grep -q "BR2_PACKAGE_RUNC=y" "$defconfig" || { echo "ERROR: runc package missing"; return 1; }
    grep -q "domus-supervisor" "${OS_DIR}/board/raspberrypi4-64/post-build.sh" || { echo "ERROR: post-build does not install domus-supervisor"; return 1; }
    echo "  [OK] Defconfig parameters verified."
    # The RAUC CA is operator-provisioned: no project CA ships in the repo,
    # so validation must pass on a clean clone and say so plainly.
    local ca_cert="${DOMUS_RAUC_CA_CERT:-${OS_DIR}/rauc/certs/ca.cert.pem}"
    if [ -f "$ca_cert" ]; then
        echo "  [OK] RAUC CA certificate present: $ca_cert"
    else
        echo "  [WARN] No RAUC CA certificate at $ca_cert (expected on a clean clone)."
        echo "         A real build requires DOMUS_RAUC_CA_CERT=/path/to/ca.cert.pem"
        echo "         (your own release CA; see generate-rauc-keys.sh for development only)."
    fi

    # Validate genimage.cfg GPT table and partition names
    local genimage="${OS_DIR}/board/raspberrypi4-64/genimage.cfg"
    grep -q 'partition-table-type = "gpt"' "$genimage" || { echo "ERROR: GPT missing in genimage"; return 1; }
    grep -q 'partition domus-boot' "$genimage" || { echo "ERROR: domus-boot partition missing"; return 1; }
    grep -q 'partition domus-root-a' "$genimage" || { echo "ERROR: domus-root-a partition missing"; return 1; }
    grep -q 'partition domus-root-b' "$genimage" || { echo "ERROR: domus-root-b partition missing"; return 1; }
    grep -q 'partition domus-data' "$genimage" || { echo "ERROR: domus-data partition missing"; return 1; }
    echo "  [OK] Genimage GPT partition layout verified."

    echo "=== Domus OS BSP Validation PASSED ==="
    return 0
}

# Clean mode
clean_build() {
    echo "Cleaning build artifacts in ${BUILD_WORK_DIR}..."
    rm -rf "${BUILD_WORK_DIR}"
    echo "Clean completed."
}

# Run build inside Docker
run_in_docker() {
    echo "=== Preparing Docker Build Environment for Domus OS ==="
    docker build -t "${DOCKER_IMAGE}" "${OS_DIR}/build-container"
    
    echo "=== Launching Buildroot Build inside Docker ==="
    docker run --rm -it \
        -v "${REPO_ROOT}:/workspace" \
        -w "/workspace" \
        "${DOCKER_IMAGE}" \
        ./os/scripts/build.sh
}

# Native build execution
run_build() {
    validate_bsp

    # Fail closed before a long build: an image without a RAUC CA or without
    # the supervisor binary would boot into broken units.
    local ca_cert="${DOMUS_RAUC_CA_CERT:-${OS_DIR}/rauc/certs/ca.cert.pem}"
    if [ ! -f "$ca_cert" ]; then
        echo "ERROR: RAUC CA certificate not found: $ca_cert" >&2
        echo "Set DOMUS_RAUC_CA_CERT to your release CA certificate." >&2
        echo "There is no project CA in the repo; generate-rauc-keys.sh is development-only." >&2
        return 1
    fi
    export DOMUS_RAUC_CA_CERT="$ca_cert"
    if ! command -v go >/dev/null 2>&1; then
        echo "ERROR: Go toolchain required to cross-compile domus-supervisor" >&2
        return 1
    fi
    export DOMUS_BIN_DIR="${REPO_ROOT}/build/domus-bin"
    mkdir -p "${DOMUS_BIN_DIR}"
    echo "Cross-compiling domus-supervisor (linux/arm64)..."
    (cd "${REPO_ROOT}" && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "${DOMUS_BIN_DIR}/domus-supervisor" ./cmd/domus-supervisor)

    mkdir -p "${BUILD_WORK_DIR}"
    cd "${BUILD_WORK_DIR}"

    # Download Buildroot tarball if not present
    if [ ! -d "buildroot-${BUILDROOT_VERSION}" ]; then
        if [ ! -f "${BUILDROOT_TAR}" ]; then
            echo "Downloading Buildroot ${BUILDROOT_VERSION}..."
            wget -q --show-progress -c "${BUILDROOT_URL}"
        fi
        if [ -n "${BUILDROOT_SHA256:-}" ]; then
            echo "${BUILDROOT_SHA256}  ${BUILDROOT_TAR}" | sha256sum -c -
        else
            echo "WARNING: BUILDROOT_SHA256 not set; Buildroot tarball integrity is NOT verified." >&2
        fi
        echo "Extracting Buildroot ${BUILDROOT_VERSION}..."
        tar -xf "${BUILDROOT_TAR}"
    fi

    local BR_DIR="${BUILD_WORK_DIR}/buildroot-${BUILDROOT_VERSION}"
    cd "${BR_DIR}"

    # Copy board files and defconfig into Buildroot tree
    echo "Configuring Buildroot with domus_rpi4_defconfig..."
    mkdir -p board/raspberrypi4-64
    cp -rf "${OS_DIR}/board/raspberrypi4-64/"* board/raspberrypi4-64/
    cp -f "${OS_DIR}/configs/domus_rpi4_defconfig" configs/domus_rpi4_defconfig

    make domus_rpi4_defconfig
    echo "Starting compilation (this may take 20-40 minutes on initial run)..."
    make -j"$(nproc)"

    echo "=== Build Completed Successfully ==="
    echo "Output image: ${BR_DIR}/output/images/domus-os-rpi4.img"
    echo "SHA256 sum:   ${BR_DIR}/output/images/domus-os-rpi4.img.sha256"
}

# Dispatch based on arguments
if [ "${MODE}" = "validate" ]; then
    validate_bsp
    exit 0
elif [ "${MODE}" = "clean" ]; then
    clean_build
    exit 0
elif [ "${USE_DOCKER}" = true ]; then
    run_in_docker
    exit 0
else
    run_build
    exit 0
fi

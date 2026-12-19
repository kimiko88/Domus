#!/usr/bin/env bash
# Static regression checks for the native installer. Run from any directory.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../../.." && pwd)"
INSTALLER="${REPO_ROOT}/deployments/scripts/install.sh"

[[ -f "${INSTALLER}" ]] || { echo "missing installer: ${INSTALLER}" >&2; exit 1; }

grep -Fq "set -Eeuo pipefail" "${INSTALLER}"
bash -n "${INSTALLER}"
grep -Fq 'INSTALL_LOG="${DOMUS_INSTALL_LOG:-/var/log/domus-installer.log}"' "${INSTALLER}"
grep -Fq "trap 'on_error \"\$?\" \"\$LINENO\" \"\$BASH_COMMAND\"' ERR" "${INSTALLER}"
grep -Fq 'local_deadline=$((SECONDS + 30))' "${INSTALLER}"
grep -Fq 'sleep 0.5' "${INSTALLER}"
grep -Fq 'journalctl -u domus.service -n 120' "${INSTALLER}"

# A failed final probe must not tear down the service and destroy live evidence.
health_block="$(sed -n '/# Poll at 500 ms intervals/,/^else$/p' "${INSTALLER}")"
[[ -n "${health_block}" ]] || { echo "health-check block not found" >&2; exit 1; }
if grep -Fq 'systemctl stop domus.service' <<< "${health_block}"; then
    echo "health-check failure must not stop domus.service" >&2
    exit 1
fi

# Prebuilt binaries must be checksum-verified fail-closed before root install.
grep -Fq 'verify_prebuilt_binaries "${PROJECT_ROOT}"' "${INSTALLER}"
grep -Fq 'Refusing to install unverified binaries as root' "${INSTALLER}"
if grep -Fq -- '--no-audit' "${INSTALLER}"; then
    echo "installer must not disable npm audit" >&2
    exit 1
fi

# One-time setup token: generated >=32 chars into the systemd EnvironmentFile,
# shown once on /dev/tty only (stdout is tee'd to the installer log).
grep -Fq 'generated_setup_token="$(openssl rand -hex 32)"' "${INSTALLER}"
grep -Fq '^[0-9a-f]{64}$' "${INSTALLER}"
grep -Fq "printf 'DOMUS_SETUP_TOKEN=%s\\n' \"\${generated_setup_token}\" >> \"\${ENV_FILE}\"" "${INSTALLER}"
grep -Fq '} > /dev/tty' "${INSTALLER}"
grep -Fq 'DOMUS_SETUP_TOKEN must be at least 32 characters' "${INSTALLER}"
grep -Fq 'Preserving existing one-time setup token' "${INSTALLER}"
# The token value must never reach a log_* call (installer log / journal).
if grep -Eq 'log_(info|success|warn|error)[^#]*\$\{(generated_setup_token|DOMUS_SETUP_TOKEN)' "${INSTALLER}"; then
    echo "setup token value must not be logged" >&2
    exit 1
fi
# Nor be passed in process argv (world-visible via ps).
if grep -Fq 'awk -v v="${generated_setup_token}"' "${INSTALLER}"; then
    echo "setup token must not appear in process argv" >&2
    exit 1
fi

echo "installer static regression checks passed"

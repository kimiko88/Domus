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

echo "installer static regression checks passed"

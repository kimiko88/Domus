#!/usr/bin/env bash
# Static mobile checks that must hold without an Android/iOS toolchain (M4):
#  - every proguard file referenced by Gradle exists
#  - Android string resources have identical keys in every locale
#  - iOS SWIFT_VERSION is consistent across build configurations
set -euo pipefail
cd "$(dirname "$0")/.."

fail=0

if grep -q 'proguard-rules.pro' mobile/android/app/build.gradle.kts \
   && [ ! -f mobile/android/app/proguard-rules.pro ]; then
  echo "FAIL: build.gradle.kts references proguard-rules.pro but the file is missing" >&2
  fail=1
fi

python3 - <<'PY' || fail=1
import glob, sys
import xml.etree.ElementTree as ET

def keys(path):
    return {e.get("name") for e in ET.parse(path).getroot() if e.tag == "string"}

base = keys("mobile/android/app/src/main/res/values/strings.xml")
ok = True
for path in sorted(glob.glob("mobile/android/app/src/main/res/values-*/strings.xml")):
    locale = keys(path)
    missing, extra = sorted(base - locale), sorted(locale - base)
    if missing or extra:
        ok = False
        print(f"FAIL: {path} missing={missing} extra={extra}", file=sys.stderr)
print(f"android strings: {len(base)} keys, parity {'ok' if ok else 'BROKEN'}")
sys.exit(0 if ok else 1)
PY

versions=$(grep -o 'SWIFT_VERSION = [0-9.]*' mobile/ios/domus/domus.xcodeproj/project.pbxproj | sort -u | wc -l)
if [ "$versions" -ne 1 ]; then
  echo "FAIL: inconsistent SWIFT_VERSION values in project.pbxproj" >&2
  grep -o 'SWIFT_VERSION = [0-9.]*' mobile/ios/domus/domus.xcodeproj/project.pbxproj | sort -u >&2
  fail=1
fi

exit "$fail"

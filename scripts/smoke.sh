#!/usr/bin/env bash
# End-to-end over HTTP against a running server that has the console channel
# on (`CONSOLE_CHANNEL=true make run`): send a code, read it from the server
# log you pass in, verify it.
#
#   BASE=http://localhost:8080 KEY=change-me-local-api-key PHONE=+97699112233 ./scripts/smoke.sh
#
# Without LOG, it prompts you to paste the code from the server's output.
set -euo pipefail
BASE=${BASE:-http://localhost:8080}
KEY=${KEY:-change-me-local-api-key}
PHONE=${PHONE:-+97699112233}

req() { curl -sS -X "$1" "$BASE$2" -H "X-API-Key: $KEY" -H 'Content-Type: application/json' ${3:+-d "$3"}; echo; }

echo "== channels"; req GET /channels
echo "== send";     req POST /otp/send "{\"phone\":\"$PHONE\",\"channel\":\"console\"}"
if [ -n "${LOG:-}" ]; then
  CODE=$(grep -o 'code=[0-9]*' "$LOG" | tail -1 | cut -d= -f2)
else
  read -rp "code from the server log: " CODE
fi
echo "== verify (wrong)"; req POST /otp/verify "{\"phone\":\"$PHONE\",\"code\":\"00000000\"}" || true
echo "== verify";         req POST /otp/verify "{\"phone\":\"$PHONE\",\"code\":\"$CODE\"}"

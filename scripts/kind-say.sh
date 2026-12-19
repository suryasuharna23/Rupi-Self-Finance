#!/usr/bin/env bash
# Plays the part of Telegram on a kind cluster deployed with USE_FAKES=1: sends one
# message (or button press) to the Channel Adapter as a fake user and prints what
# the bot answered. Use it to try Rupi by hand without a real bot.
#
#   scripts/kind-say.sh "/start"
#   scripts/kind-say.sh "bakso 15rb sama es teh goceng"
#   scripts/kind-say.sh --click zona:WIB          # press a button (see the data in the reply)
#   TELEGRAM_ID=2002 scripts/kind-say.sh "/web"   # another fake person (default 1001)
#   NS=rupi-staging scripts/kind-say.sh "/ringkas"
set -euo pipefail
ns="${NS:-rupi-dev}"
who="${TELEGRAM_ID:-1001}"

kind=text
if [[ "${1:-}" == "--click" ]]; then kind=click; shift; fi
payload="${1:?usage: kind-say.sh [--click] <message or button data>}"

secret="$(kubectl -n "$ns" get secret rupi-secrets -o jsonpath='{.data.TELEGRAM_WEBHOOK_SECRET}' | base64 -d)"
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])'; }
adapter_port="$(free_port)"; telegram_port="$(free_port)"
kubectl -n "$ns" port-forward svc/channel-adapter "$adapter_port:8080" >/dev/null 2>&1 &
pf1=$!
kubectl -n "$ns" port-forward svc/fake-telegram "$telegram_port:8081" >/dev/null 2>&1 &
pf2=$!
trap 'kill $pf1 $pf2 2>/dev/null || true' EXIT
for p in "$adapter_port" "$telegram_port"; do
  for _ in $(seq 1 50); do curl -s -o /dev/null "http://127.0.0.1:$p/healthz" && break; sleep 0.2; done
done

before="$(curl -s "http://127.0.0.1:$telegram_port/_sent?chat_id=$who" | python3 -c 'import json,sys; print(len(json.load(sys.stdin)))')"

body="$(KIND="$kind" PAYLOAD="$payload" WHO="$who" python3 - <<'PY'
import json, os, time
who = int(os.environ["WHO"]); uid = time.time_ns() // 1000
if os.environ["KIND"] == "click":
    u = {"update_id": uid, "callback_query": {"id": f"cb{uid}", "from": {"id": who},
         "message": {"message_id": uid, "chat": {"id": who}, "date": int(time.time())}, "data": os.environ["PAYLOAD"]}}
else:
    u = {"update_id": uid, "message": {"message_id": uid, "from": {"id": who}, "chat": {"id": who},
         "date": int(time.time()), "text": os.environ["PAYLOAD"]}}
print(json.dumps(u))
PY
)"
code="$(curl -s -o /dev/null -w '%{http_code}' -X POST "http://127.0.0.1:$adapter_port/telegram/webhook" \
  -H "X-Telegram-Bot-Api-Secret-Token: $secret" -H 'Content-Type: application/json' -d "$body")"
[[ "$code" == "200" ]] || { echo "webhook answered $code" >&2; exit 1; }

sleep 1
curl -s "http://127.0.0.1:$telegram_port/_sent?chat_id=$who" | BEFORE="$before" python3 -c '
import json, os, sys
for m in json.load(sys.stdin)[int(os.environ["BEFORE"]):]:
    print("Rupi:", m["text"])
    for row in m.get("buttons") or []:
        print("   [tombol]", "  ".join("%s -> --click %s" % (b["text"], b["callback_data"]) for b in row))
'

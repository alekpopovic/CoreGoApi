#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
command -v ngrok >/dev/null
mkdir -p tmp
export COREGO_SIMULATION_DIR
COREGO_SIMULATION_DIR=$(mktemp -d "$PWD/tmp/paddle-test.XXXXXXXX")
cleanup_tunnel(){
  if [[ -n ${tunnel:-} ]];then kill "$tunnel" 2>/dev/null || true;fi
  if [[ -n ${suite:-} ]];then kill "$suite" 2>/dev/null || true;fi
  rm -rf "$COREGO_SIMULATION_DIR"
}
trap cleanup_tunnel EXIT
scripts/integration.sh -run '^TestPaddleTunnel$' -timeout 8m >"$COREGO_SIMULATION_DIR/run.log" 2>&1 &
suite=$!
while [[ ! -s "$COREGO_SIMULATION_DIR/address" ]];do
  kill -0 "$suite" || exit 1
  sleep 1
done
ngrok http "$(cat "$COREGO_SIMULATION_DIR/address")" --inspect=false --log=stdout --log-format=json > "$COREGO_SIMULATION_DIR/ngrok.log" 2>&1 &
tunnel=$!
found=0
for i in {1..45};do
  if python3 - "$COREGO_SIMULATION_DIR/ngrok.log" <<'PY'
import sys,json,urllib.request,pathlib
addr=pathlib.Path(sys.argv[1]).with_name("address").read_text()
try:
    with urllib.request.urlopen("http://127.0.0.1:4040/api/tunnels",timeout=1) as response:
        tunnels=json.load(response)["tunnels"]
    for item in tunnels:
        if item["proto"]=="https" and item["config"]["addr"] in (addr,"http://"+addr):
            print("Simulation URL",item["public_url"]+"/v1/webhooks/paddle")
            sys.exit(0)
except (OSError,ValueError,KeyError):
    pass
for line in open(sys.argv[1]):
    try: url=json.loads(line).get("url","")
    except ValueError: continue
    if url.startswith("https://"):
        print("Simulation URL",url+"/v1/webhooks/paddle")
        sys.exit(0)
sys.exit(1)
PY
  then found=1; break; fi
  kill -0 "$tunnel" || { echo "Check local ngrok configuration";exit 1; }
  sleep 1
done
[[ "$found" == 1 ]] || exit 1
echo "Place the sandbox destination secret in $COREGO_SIMULATION_DIR/secret"
while [[ ! -f "$COREGO_SIMULATION_DIR/ready" ]];do kill -0 "$suite" || exit 1; sleep 1; done
if [[ -n "${COREGO_CHECKOUT_PRICE:-}" ]];then
  echo "Create a one-seat ${COREGO_CHECKOUT_TIER:-business} trial transaction with custom_data from $COREGO_SIMULATION_DIR/scope"
else
  echo "Send a subscription.created simulation now"
fi
wait "$suite"
suite=''
echo "Paddle signature and durable processing verified"

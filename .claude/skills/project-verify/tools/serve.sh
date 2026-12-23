#!/usr/bin/env bash
# Build the broker and its two fake upstreams, write a test config, and run the broker
# in the foreground until Ctrl-C.
#
#   serve.sh [--ui]     --ui also builds and embeds the web UI
#
# PORT (default: first free from 18080) and HOST (default 127.0.0.1) pick the
# listen address. Everything the run writes is under build/verify/<port>/.
set -euo pipefail

ui=0
case "${1:-}" in
	"") ;;
	--ui) ui=1 ;;
	*) echo "usage: serve.sh [--ui]" >&2; exit 2 ;;
esac

root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
cd "$root"
host=${HOST:-127.0.0.1}

# True when something answers on the port, on loopback or on $host.
taken() {
	(exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null || (exec 3<>"/dev/tcp/$host/$1") 2>/dev/null
}

# Claim a port for this run. The broker listens only after the build, so without
# the claim two launches started together pick the same port and run dir.
claim() {
	local lock=/tmp/llama-broker-verify-$1.lock pid
	if pid=$(readlink "$lock"); then
		if kill -0 "$pid" 2>/dev/null; then return 1; fi
		rm -f "$lock"
	fi
	ln -s "$$" "$lock" 2>/dev/null
}

if [ -n "${PORT:-}" ]; then
	port=$PORT
	if taken "$port" || ! claim "$port"; then echo "port $port is already in use" >&2; exit 1; fi
else
	port=18080
	while taken "$port" || ! claim "$port"; do port=$((port + 1)); done
fi

# The broker hands out upstream ports upward from startPort, one per model. Broker
# ports less than 1000 apart get separate blocks of ten.
start=$((20000 + port % 1000 * 10))
while taken "$start" || taken "$((start + 1))" || taken "$((start + 2))" || taken "$((start + 3))" || taken "$((start + 4))"; do start=$((start + 10000)); done

run=$root/build/verify/$port
rm -rf "$run"
mkdir -p "$run"

tags=()
if [ "$ui" = 1 ]; then
	[ -d ui/node_modules ] || npm --prefix ui ci
	npm --prefix ui run build
	tags=(-tags embed_ui)
fi
commit=$(git rev-parse --short HEAD)
[ -z "$(git status --porcelain)" ] || commit=$commit+
go build ${tags[@]+"${tags[@]}"} -ldflags "-X main.commit=$commit" -o "$run/broker" .
go build -o "$run/fake-model" ./cmd/fake-model
go build -o "$run/echo-model" ./cmd/simple-responder

cat >"$run/config.yaml" <<YAML
logToStdout: both
startPort: $start
models:
  # about 2 s per answer
  low:
    cmd: $run/fake-model -listen localhost:\${PORT} -tokens 100 -tps 50
  high:
    cmd: $run/fake-model -listen localhost:\${PORT} -tokens 20 -tps 50
  # about 20 s per answer, to hold a request in flight
  slow:
    cmd: $run/fake-model -listen localhost:\${PORT} -tokens 400 -tps 20
  # as slow, but its tenant lets a higher one cut it off
  batch:
    cmd: $run/fake-model -listen localhost:\${PORT} -tokens 400 -tps 20
  # answers with the request body it received
  echo:
    cmd: $run/echo-model -port \${PORT}
tenants:
  render:
    priority: 10
    models: [high]
    condition:
      cmd: test -f $run/gpu-wanted
    interval: 1
  chat:
    priority: 1
    models: [low, slow, echo]
    onBlocked: refuse
  background:
    priority: 0
    models: [batch]
    onBlocked: refuse
    evictAfter: 1
YAML

echo "run dir:  $run"
echo "broker:   http://$host:$port"
# The broker reloads on SIGHUP, which is what a closing terminal sends. It gets
# its own process group, and this script turns every signal into a shutdown.
# tee ignores them so the shutdown lines still reach the log.
set -m
"$run/broker" -config "$run/config.yaml" -listen "$host:$port" \
	> >(trap '' HUP INT TERM; exec tee "$run/broker.log") 2>&1 &
broker=$!
trap 'kill -TERM "$broker" 2>/dev/null || true' HUP INT TERM
# A trapped signal ends wait early, so wait until the broker is gone.
while kill -0 "$broker" 2>/dev/null; do wait "$broker" || true; done
# Exit with the broker's status, so a config it cannot load fails the script.
status=0
wait "$broker" || status=$?
exit "$status"

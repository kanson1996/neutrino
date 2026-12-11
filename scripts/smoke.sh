#!/bin/sh
# End-to-end smoke test: hub -> enroll -> node -> fake claude -> session -> hook -> report.
# Requires: curl, tmux, python3. Run `make smoke` (builds first).
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
BIN="$ROOT/bin/neu"
[ -x "$BIN" ] || { echo "missing $BIN; run make build" >&2; exit 1; }
command -v tmux >/dev/null || { echo "tmux is required" >&2; exit 1; }
command -v python3 >/dev/null || { echo "python3 is required" >&2; exit 1; }

BASE=$(mktemp -d /tmp/neutrino-smoke.XXXXXX)
PORT=$((20000 + ($$ % 20000)))
HUB_PID=""; NODE_PID=""
cleanup() {
  [ -n "$NODE_PID" ] && kill "$NODE_PID" 2>/dev/null || true
  [ -n "$HUB_PID" ] && kill "$HUB_PID" 2>/dev/null || true
  tmux kill-server 2>/dev/null || true
  rm -rf "$BASE"
}
trap cleanup EXIT INT TERM

export NEUTRINO_CONFIG_DIR="$BASE/config"
export NEUTRINO_DATA_DIR="$BASE/data"
export CLAUDE_CONFIG_DIR="$BASE/claude"
export TMUX_TMPDIR="$BASE/tmux"
mkdir -p "$BASE/config" "$BASE/data" "$BASE/claude" "$BASE/project" "$BASE/tmux"

cat > "$BASE/fake-claude" <<'FAKE'
#!/bin/sh
uuid=""
while [ $# -gt 0 ]; do
  case "$1" in
    --session-id|--resume) uuid="$2"; shift 2 ;;
    -n|--name|--model|--permission-mode) shift 2 ;;
    *) shift ;;
  esac
done
[ -n "$uuid" ] || uuid="fake"
root="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"
dir="$root/projects/fake-$uuid"
mkdir -p "$dir"
file="$dir/$uuid.jsonl"
cwd=$(pwd)
ts=$(date -u +%Y-%m-%dT%H:%M:%SZ)
printf '%s\n' '{"type":"assistant","sessionId":"'"$uuid"'","cwd":"'"$cwd"'","timestamp":"'"$ts"'","uuid":"a0","message":{"id":"m0","role":"assistant","content":[{"type":"text","text":"fake ready"}]}}' > "$file"
echo "fake claude ready"
# The node only sends the initial prompt once the TUI reports an explicit ready
# screen; mimic the footer a real Claude Code session prints.
echo "⏵⏵ auto mode on (shift+tab to cycle)"
while IFS= read -r line; do
  ts=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  printf '%s\n' '{"type":"user","sessionId":"'"$uuid"'","cwd":"'"$cwd"'","timestamp":"'"$ts"'","uuid":"u1","message":{"role":"user","content":"smoke prompt"}}' >> "$file"
  printf '%s\n' '{"type":"assistant","sessionId":"'"$uuid"'","cwd":"'"$cwd"'","timestamp":"'"$ts"'","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"smoke reply"}]}}' >> "$file"
  echo "smoke reply"
done
FAKE
chmod 755 "$BASE/fake-claude"

echo "== hub =="
"$BIN" hub init --listen "127.0.0.1:$PORT" --data-dir "$BASE/data" --password smoke-password > "$BASE/init.log"
"$BIN" hub serve > "$BASE/hub.log" 2>&1 & HUB_PID=$!
i=0
while [ $i -lt 50 ]; do
  curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1 && break
  i=$((i+1)); sleep 0.1
done
curl -fsS -c "$BASE/cookies" -H 'Content-Type: application/json' -d '{"password":"smoke-password"}' "http://127.0.0.1:$PORT/api/login" >/dev/null
curl -fsS -b "$BASE/cookies" -H 'Content-Type: application/json' -d '{}' "http://127.0.0.1:$PORT/api/enroll-codes" > "$BASE/code.json"
CODE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["code"])' "$BASE/code.json")

echo "== node =="
"$BIN" node join --hub "http://127.0.0.1:$PORT" --code "$CODE" --name smoke-node \
  --claude-bin "$BASE/fake-claude" --claude-dir "$BASE/claude" \
  --data-dir "$BASE/node-data" --roots "$BASE/project" > "$BASE/join.log"
"$BIN" node serve > "$BASE/node.log" 2>&1 & NODE_PID=$!
i=0
while [ $i -lt 50 ]; do
  curl -fsS -b "$BASE/cookies" "http://127.0.0.1:$PORT/api/summary" > "$BASE/summary.json" && \
    python3 -c 'import json,sys; d=json.load(open(sys.argv[1], encoding="utf-8")); sys.exit(0 if any(n.get("online") for n in d.get("nodes",[])) else 1)' "$BASE/summary.json" && break
  i=$((i+1)); sleep 0.1
done
NODE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["nodes"][0]["id"])' "$BASE/summary.json")

echo "== session =="
curl -fsS -b "$BASE/cookies" -H 'Content-Type: application/json' \
  -d '{"node":"'"$NODE"'","cwd":"'"$BASE/project"'","prompt":"smoke prompt"}' \
  "http://127.0.0.1:$PORT/api/sessions" > "$BASE/create.json"
SID=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["id"])' "$BASE/create.json")
i=0
while [ $i -lt 80 ]; do
  curl -fsS -b "$BASE/cookies" "http://127.0.0.1:$PORT/api/sessions/$NODE/$SID/messages?limit=20" > "$BASE/messages.json" 2>/dev/null || true
  COUNT=$(python3 -c 'import json,sys; print(len(json.load(open(sys.argv[1], encoding="utf-8")).get("messages",[])))' "$BASE/messages.json" 2>/dev/null || echo 0)
  [ "$COUNT" -ge 2 ] && break
  i=$((i+1)); sleep 0.1
done
[ "${COUNT:-0}" -ge 2 ] || { echo "session messages did not arrive" >&2; cat "$BASE/node.log" >&2; exit 1; }

echo "== hooks =="
"$BIN" hooks install --settings "$BASE/claude/settings.json" --config "$BASE/config/node.json" >/dev/null
printf '%s' '{"hook_event_name":"Notification","session_id":"'"$SID"'","message":"Claude needs your permission to use Bash"}' \
  | "$BIN" hook --config "$BASE/config/node.json"
sleep 0.3
curl -fsS -b "$BASE/cookies" "http://127.0.0.1:$PORT/api/inbox" > "$BASE/inbox.json"
UNREAD=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["unread"])' "$BASE/inbox.json")
[ "$UNREAD" -ge 1 ] || { echo "notification was not stored" >&2; exit 1; }

echo "== report =="
TODAY=$(date +%Y-%m-%d)
curl -fsS -b "$BASE/cookies" -H 'Content-Type: application/json' -d '{"date":"'"$TODAY"'"}' \
  "http://127.0.0.1:$PORT/api/reports/generate" > "$BASE/report.json"
python3 -c 'import json,sys; d=json.load(open(sys.argv[1], encoding="utf-8")); assert d.get("markdown"), "empty report"' "$BASE/report.json"

echo "== report via claude =="
curl -fsS -b "$BASE/cookies" -H 'Content-Type: application/json' \
  -d '{"date":"'"$TODAY"'","node":"'"$NODE"'","template":"# 日报 {{date}}","prompt":"简洁"}' \
  "http://127.0.0.1:$PORT/api/reports/generate" > "$BASE/report-job.json"
JOB=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8")).get("job_id",""))' "$BASE/report-job.json")
[ -n "$JOB" ] || { echo "AI report was not queued" >&2; cat "$BASE/report-job.json" >&2; exit 1; }
i=0
while [ $i -lt 100 ]; do
  curl -fsS -b "$BASE/cookies" "http://127.0.0.1:$PORT/api/reports/jobs/$JOB" > "$BASE/report-ai.json"
  STATUS=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8")).get("status",""))' "$BASE/report-ai.json")
  [ "$STATUS" = "done" ] && break
  [ "$STATUS" = "error" ] && { echo "AI report failed: $(cat "$BASE/report-ai.json")" >&2; cat "$BASE/node.log" >&2; exit 1; }
  i=$((i+1)); sleep 0.2
done
python3 -c 'import json,sys; d=json.load(open(sys.argv[1], encoding="utf-8")); r=d.get("report") or {}; assert r.get("markdown"), "empty AI report: %s" % d; assert r.get("generated_by"), "report did not record the node"' "$BASE/report-ai.json" || { echo "AI report failed" >&2; cat "$BASE/node.log" >&2; exit 1; }

echo "OK: hub + node + fake claude + session + hook + report"

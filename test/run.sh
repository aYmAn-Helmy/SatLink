set -eu
rm -f ../test/address
UT4B_E2E=1 go test -run '^TestLive$' -timeout 6m -v > ../test/sim.log 2>&1 &
tested=$!
trap 'kill "$tested" 2>/dev/null || true' EXIT
for i in $(seq 1 720);do [ -s ../test/address ] && break || sleep .25; done
[ -s ../test/address ] || { cat ../test/sim.log; exit 1; }
python -u ../test/e2e.py
curl --silent -H 'X-UT4B: desktop' -d '{"action":"quit"}' "$(cat ../test/address)api" 
wait "$tested"

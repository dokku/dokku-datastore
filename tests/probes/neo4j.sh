#!/usr/bin/env bash
# Writes and reads back a known node, so the round trip proves the data survived
# rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read> <service>}"
SERVICE="${2:?usage: $0 <write|clobber|read> <service>}"
CONTAINER="dokku.neo4j.$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/neo4j/$SERVICE/PASSWORD")"

# neo4j's own client, which the image ships, over the loopback interface as the
# neo4j account, given in the environment rather than as arguments
cypher() {
  docker container exec --env NEO4J_USERNAME=neo4j --env "NEO4J_PASSWORD=$PASSWORD" "$CONTAINER" \
    cypher-shell --address bolt://127.0.0.1:7687 --format plain "$@"
}

# the bolt port answers a moment before the server takes statements, so every
# action waits for it first
for _ in $(seq 1 60); do
  cypher "RETURN 1;" >/dev/null 2>&1 && break
  sleep 1
done

case "$ACTION" in
write)
  cypher "MERGE (p:Probe {key: 'probe'}) SET p.value = 'known';" >/dev/null
  ;;
clobber)
  cypher "MATCH (p:Probe {key: 'probe'}) SET p.value = 'clobbered';" >/dev/null
  ;;
read)
  # the plain format prints a header line before the value, and quotes it
  cypher "MATCH (p:Probe {key: 'probe'}) RETURN p.value AS value;" | sed -n '2p' | tr -d '"'
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

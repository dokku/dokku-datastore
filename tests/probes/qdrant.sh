#!/usr/bin/env bash
# Writes and reads back a known record, so the round trip proves the data
# survived rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read> <service>}"
SERVICE="${2:?usage: $0 <write|clobber|read> <service>}"
CONTAINER="dokku.qdrant.$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/qdrant/$SERVICE/PASSWORD")"

# from a client beside the service, in its network namespace, since the image
# ships none. The api key is the service password
qdrant() {
  docker container run --rm --network "container:$CONTAINER" curlimages/curl:8.16.0 -sS \
    -H "api-key: $PASSWORD" -H 'Content-Type: application/json' "$@"
}

# the port answers before the server has loaded its collections, so every
# action waits for it first
for _ in $(seq 1 60); do
  qdrant -f -o /dev/null "http://127.0.0.1:6333/readyz" 2>/dev/null && break
  sleep 1
done

# the collection is made on first use, and making it again is refused, which is
# left unchecked since it means it is already there. A write waits for the
# point to be stored, or a read straight after could find nothing
put() {
  qdrant -X PUT "http://127.0.0.1:6333/collections/probe" \
    -d '{"vectors":{"size":2,"distance":"Dot"}}' >/dev/null
  qdrant -f -X PUT "http://127.0.0.1:6333/collections/probe/points?wait=true" \
    -d "{\"points\":[{\"id\":1,\"vector\":[0.1,0.2],\"payload\":{\"value\":\"$1\"}}]}" >/dev/null
}

case "$ACTION" in
write)
  put known
  ;;
clobber)
  put clobbered
  ;;
read)
  qdrant -f "http://127.0.0.1:6333/collections/probe/points/1" | sed 's/.*"value":"\([^"]*\)".*/\1/'
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

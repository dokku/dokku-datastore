#!/usr/bin/env bash
# Writes and reads back a known record, so the round trip proves the data
# survived rather than only that the service came back up.
#
# Shared by opensearch-2 and -3, whose document api is the same.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read|write-as|read-as> <service> [<user> <password> <database>]}"
SERVICE="${2:?usage: $0 <write|clobber|read|write-as|read-as> <service> [<user> <password> <database>]}"
CONTAINER="dokku.opensearch.$SERVICE"

# the -as actions do the same as a user named rather than as the service's own
# account. There are no databases, so the one that follows is not used
AS_USER="$SERVICE"
AS_PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/opensearch/$SERVICE/PASSWORD")"
INDEX="probe"
if [[ "$ACTION" == *-as ]]; then
  AS_USER="$3"
  AS_PASSWORD="$4"
  INDEX="probe_account"
fi

# from a client beside the service, in its network namespace, as the probe for
# elasticsearch does
os() {
  docker container run --rm --network "container:$CONTAINER" curlimages/curl:8.16.0 -fsS -u "$AS_USER:$AS_PASSWORD" "$@"
}

# the port answers before the server takes any account, and a request made then
# is refused, so every action waits for the server to take one first. A password
# it does not take is refused as a 401, which is not retried
docker container run --rm --network "container:$CONTAINER" curlimages/curl:8.16.0 -sS -o /dev/null \
  --retry 60 --retry-delay 1 --retry-connrefused -u "$AS_USER:$AS_PASSWORD" \
  "http://127.0.0.1:9200/_cluster/health?wait_for_status=yellow&timeout=60s"

# refreshed before it returns, so that a read straight after sees it
put() {
  os -X PUT "http://127.0.0.1:9200/$INDEX/_doc/probe?refresh=true" \
    -H 'Content-Type: application/json' -d "{\"value\":\"$1\"}" >/dev/null
}

case "$ACTION" in
write | write-as)
  put known
  ;;
clobber)
  put clobbered
  ;;
read | read-as)
  os "http://127.0.0.1:9200/$INDEX/_doc/probe" | sed 's/.*"value":"\([^"]*\)".*/\1/'
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

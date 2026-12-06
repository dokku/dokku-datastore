#!/usr/bin/env bash
# Writes and reads back a known record, so the round trip proves the data
# survived rather than only that the service came back up.
#
# The record is a persistent message on a queue, which artemis keeps in its
# journal across a restart. It is read by browsing the queue, which leaves the
# message on it, so reading twice reads it twice.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read|write-as|read-as> <service> [<user> <password> <database>]}"
SERVICE="${2:?usage: $0 <write|clobber|read|write-as|read-as> <service> [<user> <password> <database>]}"
CONTAINER="dokku.artemis.$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/artemis/$SERVICE/PASSWORD")"

# the -as actions read and write as a user rather than as the service's own
# account. There are no databases, so the one that follows is not used
AS_USER="${3:-$SERVICE}"
AS_PASSWORD="${4:-$PASSWORD}"

# the instance's own cli, in the service's container, which starts in the
# instance. Its warnings about the jvm are printed on every run
artemis() {
  docker container exec --env JAVA_ARGS="-Xms32m -Xmx128m" "$CONTAINER" \
    ./bin/artemis "$@" --silent 2>/dev/null
}

# the queue holds the one message, so writing empties it first. Emptying it is
# managing the server, which only the service's own account may do
put() {
  declare output
  artemis queue purge --name probe --user "$SERVICE" --password "$PASSWORD" >/dev/null
  output="$(artemis producer --destination queue://probe --message-count 1 --message "$1" \
    --user "$AS_USER" --password "$AS_PASSWORD")"
  grep -q "Produced: 1 messages" <<<"$output"
}

# the message, from the line the browser prints for it
get() {
  artemis browser --destination queue://probe --message-count 1 --verbose \
    --user "$AS_USER" --password "$AS_PASSWORD" | sed -n 's/.* browsing //p'
}

case "$ACTION" in
write | write-as)
  put known
  ;;
clobber)
  put clobbered
  ;;
read | read-as)
  get
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

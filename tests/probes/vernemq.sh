#!/usr/bin/env bash
# Writes and reads back a known record, so the round trip proves the data
# survived rather than only that the service came back up.
#
# The record is a retained message on the probe topic, published at qos 1,
# which vernemq keeps on disk across a restart and hands to the next client to
# subscribe.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read|write-as|read-as> <service> [<user> <password> <database>]}"
SERVICE="${2:?usage: $0 <write|clobber|read|write-as|read-as> <service> [<user> <password> <database>]}"
CONTAINER="dokku.vernemq.$SERVICE"
USER_NAME="$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/vernemq/$SERVICE/PASSWORD")"
TOPIC="probe"

# the -as actions do the same as a user named rather than the service's own.
# There are no databases, so the one given is ignored
if [[ "$ACTION" == *-as ]]; then
  USER_NAME="${3:?usage: $0 $ACTION <service> <user> <password> [<database>]}"
  PASSWORD="${4:?usage: $0 $ACTION <service> <user> <password> [<database>]}"
fi

# a client beside the service in its network namespace. The password is handed
# over in the environment rather than on the command line of this script
mqtt() {
  docker container run --rm --network "container:$CONTAINER" \
    --env "MQTT_USER=$USER_NAME" --env "MQTT_PASSWORD=$PASSWORD" \
    eclipse-mosquitto:2.0.22 sh -c '"$0" -h 127.0.0.1 -p 1883 -u "$MQTT_USER" -P "$MQTT_PASSWORD" "$@"' "$@"
}

# a retained message replaces the one before it, so writing needs no clearing.
# Vernemq writes retained messages to disk once a second rather than as they
# are published, so the write waits for that, or a service stopped straight
# after would start again without it
put() {
  mqtt mosquitto_pub -t "$TOPIC" -m "$1" -r -q 1
  sleep 2
}

# the retained message is handed over as soon as the subscription is made, and
# left where it is
get() {
  mqtt mosquitto_sub -t "$TOPIC" -q 1 -C 1 -W 5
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

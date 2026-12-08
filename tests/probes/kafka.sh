#!/usr/bin/env bash
# Writes and reads back a known record, so the round trip proves the data
# survived rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read|write-as|read-as> <service> [<user> <password> <database>]}"
SERVICE="${2:?usage: $0 <write|clobber|read|write-as|read-as> <service> [<user> <password> <database>]}"
CONTAINER="dokku.kafka.$SERVICE"

# the service's own actions run in its container, whose loopback interface takes
# no password. The -as actions log in as a linked app would, from a container of
# their own. There are no databases, so the one that follows is not used
if [[ "$ACTION" == *-as ]]; then
  IMAGE="$(docker container inspect --format '{{ .Config.Image }}' "$CONTAINER")"
  ADDRESS="$(docker container inspect --format '{{ range .NetworkSettings.Networks }}{{ println .IPAddress }}{{ end }}' "$CONTAINER" | head -n 1)"
  SERVER="dokku-kafka-$SERVICE:9092"
  TOPIC="probe_account"
  RUN=(docker container run --rm -i --add-host "dokku-kafka-$SERVICE:$ADDRESS" --env "AS_USER=$3" --env "AS_PASSWORD=$4"
    --env KAFKA_HEAP_OPTS=-Xmx128m --env "KAFKA_JVM_PERFORMANCE_OPTS=-XX:TieredStopAtLevel=1 -XX:+UseSerialGC -Djava.awt.headless=true" --entrypoint bash "$IMAGE")
else
  SERVER="127.0.0.1:9095"
  TOPIC="probe"
  RUN=(docker container exec -i --env KAFKA_HEAP_OPTS=-Xmx128m --env "KAFKA_JVM_PERFORMANCE_OPTS=-XX:TieredStopAtLevel=1 -XX:+UseSerialGC -Djava.awt.headless=true" "$CONTAINER" bash)
fi

# runs a script with a config file for the tools to connect with, which is empty
# for one that logs in as nobody. Each tool is a jvm of its own, started with
# the options that make a short lived one start fastest
kafka() {
  # shellcheck disable=SC2016
  "${RUN[@]}" -c '
    set -eo pipefail
    PATH="/opt/kafka/bin:$PATH" SERVER="$1" TOPIC="$2" CLIENT="$(mktemp)"
    if [[ -n "$AS_USER" ]]; then
      printf "%s\n" security.protocol=SASL_PLAINTEXT sasl.mechanism=SCRAM-SHA-512 \
        "sasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required username=\"$AS_USER\" password=\"$AS_PASSWORD\";" >"$CLIENT"
    fi
    '"$1" _ "$SERVER" "$TOPIC"
}

# the topic is made first, since the producer exits with a success whatever
# became of its message
put() {
  # shellcheck disable=SC2016
  echo "$1" | kafka '
    kafka-topics.sh --bootstrap-server "$SERVER" --command-config "$CLIENT" --create --if-not-exists --topic "$TOPIC" </dev/null >/dev/null
    kafka-console-producer.sh --bootstrap-server "$SERVER" --command-config "$CLIENT" --topic "$TOPIC" --sync
  '
}

case "$ACTION" in
write | write-as)
  put known
  ;;
clobber)
  put clobbered
  ;;
read | read-as)
  # the last message, read straight from the partition so that no consumer group
  # is left holding up an import
  # shellcheck disable=SC2016
  kafka '
    end="$(kafka-get-offsets.sh --bootstrap-server "$SERVER" --command-config "$CLIENT" --topic "$TOPIC" | cut -d: -f3)"
    [[ "$end" -gt 0 ]] || exit 1
    kafka-console-consumer.sh --bootstrap-server "$SERVER" --command-config "$CLIENT" --topic "$TOPIC" \
      --partition 0 --offset "$((end - 1))" --max-messages 1 --timeout-ms 30000 2>/dev/null
  '
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

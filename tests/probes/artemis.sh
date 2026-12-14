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
# instance. It is a jvm of its own, started with the options that make a short
# lived one start fastest. Its warnings about the jvm are printed on every run
artemis() {
  docker container exec --env JAVA_ARGS="-Xms32m -Xmx128m -XX:TieredStopAtLevel=1 -XX:+UseSerialGC" "$CONTAINER" \
    ./bin/artemis "$@" --silent 2>/dev/null
}

# requests read from stdin, made of the broker's management api as the
# service's own account, from a container sharing the service's network. It
# answers in a fraction of the time the cli takes to start. The service is only
# waited on until its broker port answers, and the web console the api is
# served from starts a moment later, so a refused connection is tried again
management() {
  docker container run --rm -i --network "container:$CONTAINER" curlimages/curl:8.16.0 \
    --retry 30 --retry-delay 1 --retry-connrefused \
    -sS -u "$SERVICE:$PASSWORD" -H "Origin: http://localhost" -H "Content-Type: application/json" \
    --data-binary @- http://127.0.0.1:8161/console/jolokia/
}

# the management names of the broker and of the probe queue, which carry the
# broker's name from the instance's configuration
names() {
  declare broker
  broker="$(docker container exec "$CONTAINER" sed -n 's:.*<name>\(.*\)</name>.*:\1:p' etc/broker.xml | head -n 1)"
  BROKER="org.apache.activemq.artemis:broker=\"$broker\""
  QUEUE="org.apache.activemq.artemis:address=\"probe\",broker=\"$broker\",component=addresses,queue=\"probe\",routing-type=\"anycast\",subcomponent=queues"
}

# the queue holds the one message, so writing empties it first. Emptying it is
# managing the server, which only the service's own account may do. The
# service's own message is sent through the management api, and a user's
# through the cli, logged in as that user
put() {
  declare output
  names
  jq -n --arg broker "$BROKER" --arg queue "$QUEUE" '[
    {type: "exec", mbean: $broker, operation: "createQueue(java.lang.String,boolean)",
      arguments: ({name: "probe", address: "probe", "routing-type": "ANYCAST", durable: true} | tojson | [., true])},
    {type: "exec", mbean: $queue, operation: "removeAllMessages()"}
  ]' | management | jq -e 'all(.status == 200)' >/dev/null

  if [[ "$AS_USER" != "$SERVICE" ]]; then
    output="$(artemis producer --destination queue://probe --message-count 1 --message "$1" \
      --user "$AS_USER" --password "$AS_PASSWORD")"
    grep -q "Produced: 1 messages" <<<"$output"
    return
  fi

  jq -n --arg queue "$QUEUE" --arg text "$1" '[
    {type: "exec", mbean: $queue,
      operation: "sendMessage(java.util.Map,int,java.lang.String,boolean,java.lang.String,java.lang.String)",
      arguments: [{}, 3, $text, true, null, null]}
  ]' | management | jq -e 'all(.status == 200)' >/dev/null
}

# the message, from what the browser prints for it, as a user
get_as() {
  artemis browser --destination queue://probe --message-count 1 --verbose \
    --user "$AS_USER" --password "$AS_PASSWORD" | sed -n 's/.* browsing //p'
}

# the message, browsed through the management api, which leaves it on the
# queue. A queue that is not there holds nothing. One just sent can be counted
# a moment before it can be browsed, so that is waited for
get() {
  declare answer _
  names
  for _ in $(seq 1 20); do
    answer="$(jq -n --arg queue "$QUEUE" '[
      {type: "read", mbean: $queue, attribute: "MessageCount"},
      {type: "exec", mbean: $queue, operation: "browse()"}
    ]' | management)"
    if ! jq -e '.[0].status == 200 and .[0].value > 0' >/dev/null <<<"$answer"; then
      return 0
    fi
    if jq -e '.[1].value | length > 0' >/dev/null <<<"$answer"; then
      jq -r '.[1].value[0].text' <<<"$answer"
      return 0
    fi
    sleep 0.2
  done
  echo "the probe queue holds a message that could not be browsed" >&2
  return 1
}

case "$ACTION" in
write | write-as)
  put known
  ;;
clobber)
  put clobbered
  ;;
read)
  get
  ;;
read-as)
  get_as
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

#!/usr/bin/env bats
# What kafka has that no other datastore does: clients it tells where to come back
# to, which an exposed service has to get right, and a dump that has to keep what
# each consumer group has read.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "kafka" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "kafka" ]] || skip "$DEFINITION is not kafka"
}

# one of kafka's own tools, run in the service's container against the interface
# that takes no password. Each is a jvm of its own, started with the options
# that make a short lived one start fastest
tool() {
  local name="$1"
  shift
  docker container exec -i --env KAFKA_HEAP_OPTS=-Xmx128m --env "KAFKA_JVM_PERFORMANCE_OPTS=-XX:TieredStopAtLevel=1 -XX:+UseSerialGC -Djava.awt.headless=true" "$(service_container)" \
    "/opt/kafka/bin/$name.sh" --bootstrap-server 127.0.0.1:9095 "$@"
}

# one of kafka's own tools, run as a user from the host's network against an
# address given to it, the way a client off the host would
tool_as() {
  local user="$1" password="$2" address="$3" name="$4"
  shift 4
  docker container run --rm -i --network host --env KAFKA_HEAP_OPTS=-Xmx128m --env "KAFKA_JVM_PERFORMANCE_OPTS=-XX:TieredStopAtLevel=1 -XX:+UseSerialGC -Djava.awt.headless=true" --entrypoint bash "$IMAGE:$IMAGE_VERSION" -c '
    printf "%s\n" security.protocol=SASL_PLAINTEXT sasl.mechanism=SCRAM-SHA-512 \
      "sasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required username=\"$1\" password=\"$2\";" >/tmp/client
    address="$3" name="$4"
    shift 4
    exec timeout 60 "/opt/kafka/bin/$name.sh" --bootstrap-server "$address" --command-config /tmp/client "$@"
  ' _ "$user" "$password" "$address" "$name" "$@"
}

import_dump() {
  "$BIN" import "$PLUGIN" "$SERVICE" <"$1"
}

# how many messages a topic holds, from where each of its partitions starts and
# ends
message_count() {
  # shellcheck disable=SC2016
  docker container exec --env KAFKA_HEAP_OPTS=-Xmx128m --env "KAFKA_JVM_PERFORMANCE_OPTS=-XX:TieredStopAtLevel=1 -XX:+UseSerialGC -Djava.awt.headless=true" "$(service_container)" bash -c '
    /opt/kafka/bin/kafka-get-offsets.sh --bootstrap-server 127.0.0.1:9095 --topic "$1" --time -2 | sed "s/^/earliest:/"
    /opt/kafka/bin/kafka-get-offsets.sh --bootstrap-server 127.0.0.1:9095 --topic "$1" --time -1 | sed "s/^/latest:/"
  ' _ "$1" | awk -F: '$1 == "earliest" { start[$3] = $4 } $1 == "latest" { end[$3] = $4 } END { for (p in end) n += end[p] - start[p]; print n + 0 }'
}

# every message of a topic, with everything about each that an import keeps. Its
# time is kept whichever of the producer and the server gave it that. The
# consumer stops once it has read as many as the topic holds, rather than
# waiting out the timeout with nothing more to read, and a message the topic
# should not hold still counts, so it still shows up
messages() {
  local count
  count="$(message_count "$1")"
  [[ "$count" -gt 0 ]] || return 0
  tool kafka-console-consumer --topic "$1" --from-beginning --max-messages "$count" --timeout-ms 8000 \
    --formatter-property print.partition=true --formatter-property print.timestamp=true \
    --formatter-property print.headers=true --formatter-property print.key=true \
    --formatter-property null.literal=NULL 2>/dev/null |
    LC_ALL=C sed 's/^LogAppendTime:/CreateTime:/' | LC_ALL=C sort
}

# where a group is in each partition of its topics
positions() {
  tool kafka-consumer-groups --describe --group "$1" 2>/dev/null | awk -v group="$1" '$1 == group { print $2, $3, $4 }' | sort
}

@test "($DEFINITION) an exposed service is reached at the address it is exposed on" {
  local password port
  password="$(cat "$(service_root)/PASSWORD")"
  run "$(probe_path)" write "$SERVICE"
  assert_success

  # with no host to give to clients it is exposed all the same, with a warning
  run "$BIN" expose "$PLUGIN" "$SERVICE" --force
  assert_success
  assert_output --partial "has no public host to give to clients"

  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host 127.0.0.1
  assert_success
  assert_output --partial "takes effect on an exposed service once it is reexposed"

  # asked first, since the service is stopped and started
  run "$BIN" reexpose "$PLUGIN" "$SERVICE" </dev/null
  assert_failure
  assert_output --partial "has to be stopped and started to change the address it gives to clients"
  assert_output --partial "nothing was changed"

  run "$BIN" reexpose "$PLUGIN" "$SERVICE" --force
  assert_success
  refute_output --partial "has no public host"

  # a message is only read once the client has come back to the address it is given
  port="$(awk '{ print $1 }' "$(service_root)/PORT")"
  run --separate-stderr tool_as "$SERVICE" "$password" "127.0.0.1:${port##*:}" kafka-console-consumer \
    --topic probe --partition 0 --offset earliest --max-messages 1 --timeout-ms 30000
  assert_success
  assert_output "known"

  run tool_as "$SERVICE" not-the-password "127.0.0.1:${port##*:}" kafka-topics --list
  assert_failure
  assert_output --partial "invalid credentials"

  # exposed on the same address, there is nothing to stop it for
  local id
  id="$(service_id)"
  run "$BIN" reexpose "$PLUGIN" "$SERVICE" </dev/null
  assert_success
  assert_equal "$(service_id)" "$id"

  run "$BIN" unexpose "$PLUGIN" "$SERVICE" --force
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host
  assert_success
}

@test "($DEFINITION) a user uses topics and manages nothing" {
  run "$BIN" create-user "$PLUGIN" "$SERVICE" painter easel_2
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host 127.0.0.1
  assert_success
  run "$BIN" expose "$PLUGIN" "$SERVICE" --force
  assert_success

  local address
  address="$(awk '{ print $1 }' "$(service_root)/PORT")"
  address="127.0.0.1:${address##*:}"

  run tool_as painter easel_2 "$address" kafka-topics --create --topic paintings
  assert_success

  run tool_as painter easel_2 "$address" kafka-acls --add --allow-principal User:painter --operation All --cluster
  assert_output --partial "ClusterAuthorizationException"

  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" painter --force
  assert_success
  run tool_as painter easel_2 "$address" kafka-topics --list
  assert_failure

  run "$BIN" unexpose "$PLUGIN" "$SERVICE" --force
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host
  assert_success
}

@test "($DEFINITION) an export carries messages, settings and what each group has read" {
  local dump="$BATS_TEST_TMPDIR/dump" topic
  tool kafka-topics --create --topic orders --partitions 3 --config retention.ms=86400000
  tool kafka-topics --create --topic latest --config cleanup.policy=compact
  tool kafka-topics --create --topic stamped --config message.timestamp.type=LogAppendTime

  printf 'h1:v1\tone\tfirst\nh1:v1\ttwo\tNULL\nh1:v1\tthree\t\xff\xfe\n' |
    tool kafka-console-producer --topic orders --compression-codec zstd --reader-property parse.key=true \
      --reader-property parse.headers=true --reader-property null.marker=NULL
  printf 'one\tfirst\none\tsecond\n' | tool kafka-console-producer --topic latest --reader-property parse.key=true
  echo stamped | tool kafka-console-producer --topic stamped

  # a group part of the way through
  seq 1 50 | tool kafka-console-producer --topic stamped
  tool kafka-console-consumer --topic stamped --group readers --from-beginning --max-messages 20 >/dev/null

  for topic in orders latest stamped; do
    messages "$topic" >"$BATS_TEST_TMPDIR/$topic"
  done
  positions readers >"$BATS_TEST_TMPDIR/positions"
  assert_equal "$(cat "$BATS_TEST_TMPDIR/positions")" "stamped 0 20"

  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"

  tool kafka-topics --delete --topic orders
  echo later | tool kafka-console-producer --topic stamped
  tool kafka-topics --create --topic later

  run import_dump "$dump"
  assert_success

  for topic in orders latest stamped; do
    assert_equal "$(messages "$topic")" "$(cat "$BATS_TEST_TMPDIR/$topic")"
  done
  assert_equal "$(positions readers)" "stamped 0 20"

  run tool kafka-topics --describe
  assert_success
  assert_output --partial "retention.ms=86400000"
  assert_output --partial "cleanup.policy=compact"
  assert_output --partial "message.timestamp.type=LogAppendTime"
  refute_output --partial "max.message.bytes"
  refute_output --partial "Topic: later"
}

@test "($DEFINITION) an import is refused while a consumer group is connected" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" clobber "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success

  docker container exec -d --env KAFKA_HEAP_OPTS=-Xmx128m --env "KAFKA_JVM_PERFORMANCE_OPTS=-XX:TieredStopAtLevel=1 -XX:+UseSerialGC -Djava.awt.headless=true" "$(service_container)" \
    /opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server 127.0.0.1:9095 --topic probe --group watchers --timeout-ms 45000
  local _
  for _ in $(seq 1 30); do
    tool kafka-consumer-groups --describe --group watchers --state 2>/dev/null | grep -q Stable && break
    sleep 1
  done

  run import_dump "$dump"
  assert_failure
  assert_output --partial "consumer groups are connected to the service: watchers"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"

  # and it goes through once the group is gone. The consumer is stopped rather
  # than left to time out, and leaves the group as it closes
  docker container exec "$(service_container)" pkill -f "group watchers"
  for _ in $(seq 1 60); do
    tool kafka-consumer-groups --describe --group watchers --state 2>/dev/null | grep -q Empty && break
    sleep 1
  done
  run import_dump "$dump"
  assert_success
  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "clobbered"
}

@test "($DEFINITION) a dump that cannot be imported leaves the data as it was" {
  local dump="$BATS_TEST_TMPDIR/dump"
  tool kafka-topics --create --if-not-exists --topic settings --config retention.ms=86400000
  run "$(probe_path)" clobber "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success

  # cut short, so that it is refused before anything is replaced
  head -c "$(($(wc -c <"$dump") - 20))" "$dump" >"$dump.short"
  run import_dump "$dump.short"
  assert_failure
  assert_output --partial "nothing was changed"

  # whole, but with a setting the server refuses
  gunzip -c "$dump" | perl -pe 's/retention\.ms/retention.zz/' | gzip >"$dump.refused"
  run import_dump "$dump.refused"
  assert_failure
  assert_output --partial "putting back the data the service had"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"
}

@test "($DEFINITION) config options are settings kafka starts with" {
  run "$BIN" set "$PLUGIN" "$SERVICE" config-options "KAFKA_LOG_RETENTION_HOURS=24"
  assert_success
  run rebuild_service
  assert_success

  run docker container exec "$(service_container)" cat /opt/kafka/config/server.properties
  assert_success
  assert_line "log.retention.hours=24"

  run "$BIN" set "$PLUGIN" "$SERVICE" config-options
  assert_success
  run rebuild_service
  assert_success
}

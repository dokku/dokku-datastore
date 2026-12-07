#!/usr/bin/env bats
# What artemis has that no other datastore does: a broker instance the service
# makes itself, users that may use every address but not manage the server, a
# reset that keeps the addresses the broker declares, and config options that
# are options for its jvm.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "artemis" ]]; then
    "$BIN" create --backend "$BACKEND" "$PLUGIN" "$SERVICE" --image "$IMAGE" --image-version "$IMAGE_VERSION" \
      --config-options "-Ddokku.artemis.test=yes"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "artemis" ]] || skip "$DEFINITION is not artemis"
}

# the instance's own cli, in the service's container, as an account
cli_as() {
  local user="$1" password="$2"
  shift 2
  docker container exec --env JAVA_ARGS="-Xms32m -Xmx128m" "$(service_container)" \
    ./bin/artemis "$@" --user "$user" --password "$password" --silent 2>/dev/null
}

# the same, as the account the service was created with
cli() {
  cli_as "$SERVICE" "$(cat "$(service_root)/PASSWORD")" "$@"
}

# the addresses the broker holds, one to a line
addresses() {
  cli address show | grep -v "^Connection brokerURL"
}

# how many messages a queue holds, from the table queue stat prints
message_count() {
  cli queue stat --maxColumnSize -1 --queueName "$1" | awk -F'|' -v queue="$1" '
    { name = $2; gsub(/ /, "", name); count = $5; gsub(/ /, "", count) }
    name == queue { print count }
  '
}

@test "($DEFINITION) the instance is made in the data directory" {
  [[ -f "$(service_root)/data/etc/broker.xml" ]]
  [[ -f "$(service_root)/data/etc/dokku-artemis.version" ]]
  run grep -F "ARTEMIS_INSTANCE='/var/lib/artemis-instance'" "$(service_root)/data/etc/artemis.profile"
  assert_success
}

@test "($DEFINITION) config options reach the broker's jvm" {
  run docker container exec "$(service_container)" sh -c 'tr "\0" " " </proc/1/cmdline'
  assert_success
  assert_output --partial -- "-Ddokku.artemis.test=yes"
}

@test "($DEFINITION) hornetq's port is not served" {
  run docker container exec "$(service_container)" bash -c 'exec 3<>/dev/tcp/127.0.0.1/5445'
  assert_failure
}

@test "($DEFINITION) a user can use every address but not manage the server" {
  run "$BIN" create-user "$PLUGIN" "$SERVICE" painter painterpassword
  assert_success

  run "$(probe_path)" write-as "$SERVICE" painter painterpassword
  assert_success
  run "$(probe_path)" read-as "$SERVICE" painter painterpassword
  assert_success
  assert_output "known"

  # listing the queues and making a user are both managing the server
  run cli_as painter painterpassword queue stat
  assert_failure
  run --separate-stderr docker container exec --env JAVA_ARGS="-Xmx128m" "$(service_container)" \
    ./bin/artemis user add --user painter --password painterpassword --silent \
    --user-command-user intruder --user-command-password intruder --role amq
  refute_output --partial "intruder added successfully"
  run grep -c "^intruder" "$(service_root)/data/etc/artemis-users.properties"
  assert_output "0"

  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" painter --force
  assert_success
}

@test "($DEFINITION) adding a user that exists is refused" {
  run "$BIN" create-user "$PLUGIN" "$SERVICE" twice
  assert_success

  run --separate-stderr "$BIN" create-user "$PLUGIN" "$SERVICE" twice
  assert_failure

  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" twice --force
  assert_success
}

@test "($DEFINITION) reset deletes the addresses apps made and empties the ones the broker declares" {
  run "$(probe_path)" write "$SERVICE"
  assert_success
  run cli producer --destination queue://DLQ --message-count 1 --message dead
  assert_success
  run message_count DLQ
  assert_output "1"

  run "$BIN" reset "$PLUGIN" "$SERVICE" --force
  assert_success

  run addresses
  assert_success
  refute_line "probe"
  assert_line "DLQ"
  assert_line "ExpiryQueue"
  run message_count DLQ
  assert_output "0"
}

@test "($DEFINITION) a new release upgrades the instance" {
  # what a service made on an older release recorded
  echo "2.0.0" >"$(service_root)/data/etc/dokku-artemis.version"

  run rebuild_service
  assert_success

  run cat "$(service_root)/data/etc/dokku-artemis.version"
  assert_output "$IMAGE_VERSION"
  run ls "$(service_root)/data"
  assert_line --regexp "^old-config-bkp\.[0-9]+$"
  run "$(probe_path)" write "$SERVICE"
  assert_success
}

#!/usr/bin/env bats
# What vernemq has that no other datastore does: an image that will not start
# until its license is accepted, a config dokku writes rather than the image's
# entrypoint, accounts kept in a password file the broker reads while it runs,
# and config options that are arguments to its erlang vm.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "vernemq" ]]; then
    "$BIN" create --backend "$BACKEND" "$PLUGIN" "$SERVICE" --image "$IMAGE" --image-version "$IMAGE_VERSION" \
      --config-options "+S 1:1"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE" "$SERVICE-license"
}

setup() {
  [[ "$PLUGIN" == "vernemq" ]] || skip "$DEFINITION is not vernemq"
}

# a client beside the service in its network namespace, as an account
mqtt_as() {
  local user="$1" password="$2"
  shift 2
  docker container run --rm --network "container:$(service_container)" \
    --env "MQTT_USER=$user" --env "MQTT_PASSWORD=$password" eclipse-mosquitto:2.0.22 \
    sh -c '"$0" -h 127.0.0.1 -u "$MQTT_USER" -P "$MQTT_PASSWORD" "$@"' "$@"
}

# what a client beside the service is answered on a port over http
http_of() {
  docker container run --rm --network "container:$(service_container)" curlimages/curl:8.16.0 \
    -s -o /dev/null -w '%{http_code}' --max-time 5 "$@"
}

# the address each port the container listens on is bound to, one to a line
listening() {
  docker container run --rm --network "container:$(service_container)" busybox:1.37.0 netstat -ltn |
    awk 'NR > 2 { print $4 }'
}

@test "($DEFINITION) create says which license it accepts" {
  run "$BIN" create --backend "$BACKEND" "$PLUGIN" "$SERVICE-license" --image "$IMAGE" --image-version "$IMAGE_VERSION"
  assert_success
  assert_output --partial "VerneMQ runs under the VerneMQ EULA, which creating $SERVICE-license accepts"
  assert_output --partial "non-commercial"
  assert_output --partial "https://vernemq.com/end-user-license-agreement"

  run "$BIN" destroy "$PLUGIN" "$SERVICE-license" --force
  assert_success
}

@test "($DEFINITION) the license is accepted in the vernemq.conf dokku writes" {
  run grep -x "accept_eula = yes" "$(service_root)/config/vernemq.conf"
  assert_success
}

@test "($DEFINITION) config options reach the erlang vm" {
  # erl hands an emulator flag on to beam with a hyphen in place of the plus
  run docker container exec "$(service_container)" sh -c 'ps -eo args | grep "[b]eam"'
  assert_success
  assert_output --partial -- "-S 1:1 --"
}

@test "($DEFINITION) mqtt, websockets and http are served on every address, and erlang distribution only to the container" {
  run --separate-stderr listening
  assert_success
  assert_line "0.0.0.0:1883"
  assert_line "0.0.0.0:8080"
  assert_line "0.0.0.0:8883"
  assert_line "0.0.0.0:8888"
  assert_line "127.0.0.1:44053"
  assert_line "127.0.0.1:4369"

  # nothing else is served past the container: the node's own distribution
  # port, which is chosen as it starts, included
  refute_line --regexp '^(0\.0\.0\.0|:::):(4369|44053|9[0-9]{3}|[1-6][0-9]{4})$'
}

@test "($DEFINITION) mqtt over websockets is served, and health without a login" {
  run --separate-stderr http_of -H "Connection: Upgrade" -H "Upgrade: websocket" \
    -H "Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==" -H "Sec-WebSocket-Version: 13" \
    -H "Sec-WebSocket-Protocol: mqtt" http://127.0.0.1:8080/mqtt
  assert_output "101"

  run --separate-stderr http_of http://127.0.0.1:8888/health
  assert_output "200"
}

@test "($DEFINITION) no client is let in without an account" {
  run docker container run --rm --network "container:$(service_container)" eclipse-mosquitto:2.0.22 \
    mosquitto_pub -h 127.0.0.1 -t probe -n
  assert_failure
}

@test "($DEFINITION) a user can publish and subscribe to every topic, and is let in no longer once destroyed" {
  run "$BIN" create-user "$PLUGIN" "$SERVICE" painter painterpassword
  assert_success

  run "$(probe_path)" write-as "$SERVICE" painter painterpassword
  assert_success
  run "$(probe_path)" read-as "$SERVICE" painter painterpassword
  assert_success
  assert_output "known"

  run mqtt_as painter painterpassword mosquitto_pub -t "studio/easel" -n
  assert_success

  # kept in the password file, hashed, rather than in the broker's environment
  run docker container run --rm --volume "$(host_service_root)/config:/config" busybox:1.37.0 \
    grep -c '^painter:\$6\$' /config/auth/vmq.passwd
  assert_output "1"

  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" painter --force
  assert_success

  run mqtt_as painter painterpassword mosquitto_pub -t "studio/easel" -n
  assert_failure
}

@test "($DEFINITION) reset deletes the retained messages and keeps the accounts" {
  run "$BIN" create-user "$PLUGIN" "$SERVICE" restorer restorerpassword
  assert_success

  run "$(probe_path)" write "$SERVICE"
  assert_success

  run "$BIN" reset "$PLUGIN" "$SERVICE" --force
  assert_success

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  refute_output "known"

  run mqtt_as restorer restorerpassword mosquitto_pub -t probe -n
  assert_success

  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" restorer --force
  assert_success
}

@test "($DEFINITION) vernemq.conf is written again with the container, and conf.d is read after it" {
  # as root, since the config directory belongs to dokku
  docker container run --rm --volume "$(host_service_root)/config:/config" busybox:1.37.0 sh -c '
    echo "max_message_size = 1" >>/config/vernemq.conf &&
    echo "max_message_size = 4321" >>/config/conf.d/local.conf
  '

  run rebuild_service
  assert_success

  run grep -x "max_message_size = 1" "$(service_root)/config/vernemq.conf"
  assert_failure

  run docker container exec "$(service_container)" vmq-admin show max_message_size
  assert_success
  assert_output --partial "4321"

  docker container run --rm --volume "$(host_service_root)/config:/config" busybox:1.37.0 \
    sed -i '/^max_message_size = 4321$/d' /config/conf.d/local.conf
  run rebuild_service
  assert_success
}

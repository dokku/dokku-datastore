#!/usr/bin/env bats
# What nats has that no other datastore does: a server with no client and no
# data, which reads its account from a config file written each time its
# container is made rather than from its command line.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "nats" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "nats" ]] || skip "$DEFINITION is not nats"
}

# nats ships no client, so its protocol is spoken by hand: the server answers a
# ping only once the connect before it has logged in
logs_in_with() {
  printf 'CONNECT {"user":"%s","pass":"%s","verbose":false}\r\nPING\r\n' "$SERVICE" "$1" |
    docker container run --rm -i --network "container:$(service_container)" busybox:1.37.0 timeout 5 nc 127.0.0.1 4222 |
    grep -q PONG
}

credentials() {
  echo "$(service_root)/config/dokku.conf"
}

@test "($DEFINITION) the password is kept off the server's command line" {
  run container_inspect "$(service_container)" '{{ json .Args }}'
  assert_success
  refute_output --partial "$(cat "$(service_root)/PASSWORD")"

  run logs_in_with "$(cat "$(service_root)/PASSWORD")"
  assert_success

  run logs_in_with "not-the-password"
  assert_failure
}

@test "($DEFINITION) the account's file is readable by its owner alone" {
  run ls -l "$(credentials)"
  assert_success
  assert_output --regexp "^-rw-------"
}

@test "($DEFINITION) a service with no account file is given one when its container is made again" {
  # as a service made by a release that put the password on the command line
  rm -f "$(credentials)"

  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success
  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success

  [[ -f "$(credentials)" ]] || fail "expected $(credentials) to be written again"

  run logs_in_with "$(cat "$(service_root)/PASSWORD")"
  assert_success
}

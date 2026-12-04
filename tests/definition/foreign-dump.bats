#!/usr/bin/env bats
# A dump valkey cannot load would stop it from starting, with the data it had
# already replaced, so an import loads the dump before it replaces anything.
# Dumps made by redis 7.4 and newer are the ones an operator will meet, since
# moving a redis service's data across is the reason to import one.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "valkey" ]]; then
    create_service "$SERVICE"

    # redis-server is run in place of the image's entrypoint, which loads
    # modules valkey does not have
    export REDIS_DUMP="$BATS_FILE_TMPDIR/redis.rdb"
    docker container run --rm --entrypoint sh "$(definition_image redis)" -c '
      redis-server --daemonize yes --dir /tmp --save "" >/dev/null
      until redis-cli ping >/dev/null 2>/dev/null; do sleep 0.1; done
      redis-cli SET probe from-redis >/dev/null
      redis-cli SAVE >/dev/null
      cat /tmp/dump.rdb
    ' >"$REDIS_DUMP"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "valkey" ]] || skip "only valkey loads a dump before it replaces its data"
  "$(probe_path)" write "$SERVICE"
}

import_dump() {
  "$BIN" import "$PLUGIN" "$SERVICE" <"$1"
}

assert_probe() {
  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "$1"
}

@test "($DEFINITION) a dump from a newer redis is refused and the data kept" {
  [[ -s "$REDIS_DUMP" ]] || fail "redis made no dump"

  run import_dump "$REDIS_DUMP"
  assert_failure
  assert_output --partial "the service's data was left as it was"
  assert_probe "known"
}

@test "($DEFINITION) a truncated dump is refused and the data kept" {
  local dump="$BATS_TEST_TMPDIR/dump"
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump.whole"
  head -c 40 "$dump.whole" >"$dump"

  run import_dump "$dump"
  assert_failure
  assert_output --partial "the service's data was left as it was"
  assert_probe "known"
}

@test "($DEFINITION) a dump from a newer redis is imported once the config allows it" {
  echo "rdb-version-check relaxed" >>"$(service_root)/config/valkey.conf"

  run import_dump "$REDIS_DUMP"
  assert_success
  assert_probe "from-redis"
}

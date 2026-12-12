#!/usr/bin/env bats
# What neo4j has that no other datastore does: a password set by the start
# script the first time the service starts rather than by the image each time,
# config options that are neo4j settings, and an export, import and reset made
# with the service down, since the community edition only dumps and loads a
# database while the server is stopped.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "neo4j" ]]; then
    "$BIN" create --backend "$BACKEND" "$PLUGIN" "$SERVICE" --image "$IMAGE" --image-version "$IMAGE_VERSION" \
      --service-memory 256 --config-options "db.transaction.timeout=42s"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "neo4j" ]] || skip "$DEFINITION is not neo4j"
}

# cypher-shell in the service's container, as the neo4j account with the
# password given, which is read from the environment rather than an argument
cypher_as() {
  local name="$1" password="$2"
  shift 2
  docker container exec --env NEO4J_USERNAME=neo4j --env "NEO4J_PASSWORD=$password" "$(service_container "$name")" \
    cypher-shell --address bolt://127.0.0.1:7687 --format plain "$@"
}

cypher() {
  cypher_as "$SERVICE" "$(cat "$(service_root)/PASSWORD")" "$@"
}

# the value a setting has on the running server
setting() {
  cypher --database system "SHOW SETTINGS YIELD name, value WHERE name = '$1' RETURN value;" | sed -n '2p' | tr -d '"'
}

@test "($DEFINITION) the container is never handed the password" {
  local password
  password="$(cat "$(service_root)/PASSWORD")"

  run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}{{ range .Args }}{{ println . }}{{ end }}'
  assert_success
  refute_output --partial "$password"

  # nor does any process hold it once the service has started, including when
  # it starts again on the data it already has
  run docker container exec "$(service_container)" ps -eo args
  assert_success
  refute_output --partial "$password"

  run rebuild_service
  assert_success
  run docker container exec "$(service_container)" ps -eo args
  assert_success
  refute_output --partial "$password"
}

@test "($DEFINITION) the neo4j account is only let in with the service's password" {
  run cypher "RETURN 1 AS one;"
  assert_success
  assert_line --index 1 "1"

  run cypher_as "$SERVICE" "not-the-password" "RETURN 1;"
  assert_failure
}

@test "($DEFINITION) the url a linked app is given connects directly over bolt" {
  run "$BIN" info "$PLUGIN" "$SERVICE" --dsn
  assert_success
  assert_output --regexp '^bolt://neo4j:[^@]+@[^/]+:7687$'
}

@test "($DEFINITION) config options are neo4j settings" {
  run setting db.transaction.timeout
  assert_success
  assert_output "42s"
}

@test "($DEFINITION) the service memory is the heap" {
  run setting server.memory.heap.max_size
  assert_success
  assert_output --regexp '^256(\.0+)?(m|MiB)$'
}

@test "($DEFINITION) usage reporting and fleet discovery are turned off" {
  run setting dbms.usage_report.enabled
  assert_success
  assert_output "false"

  run setting server.fleet_discovery.enabled
  assert_success
  assert_output "false"
}

@test "($DEFINITION) a config option that is not a setting is refused as the service starts" {
  # the start script refuses it before it does anything else, so it is run
  # beside the server rather than waiting out a service that cannot start
  run docker container exec "$(service_container)" dokku-neo4j-start "--not-a-setting"
  assert_failure
  assert_output --partial "is not a neo4j setting given as setting=value"
}

@test "($DEFINITION) a dump that cannot be loaded leaves the database as it was" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" clobber "$SERVICE"
  assert_success

  head -c 512 "$dump" >"$dump.short"
  run "$BIN" import "$PLUGIN" "$SERVICE" <"$dump.short"
  assert_failure

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "clobbered"

  # nothing is left of the store the import moved aside
  run ls "$(service_root)/data"
  assert_success
  refute_output --partial dokku-import-previous

  # and the dump that can be loaded replaces it
  run "$BIN" import "$PLUGIN" "$SERVICE" <"$dump"
  assert_success
  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "known"
}

@test "($DEFINITION) a reset empties the database and keeps the password" {
  run "$(probe_path)" write "$SERVICE"
  assert_success
  run cypher "CREATE INDEX probe_value IF NOT EXISTS FOR (p:Probe) ON (p.value);"
  assert_success

  run "$BIN" reset "$PLUGIN" "$SERVICE" --force
  assert_success

  run cypher "MATCH (n) RETURN count(n) AS nodes;"
  assert_success
  assert_line --index 1 "0"

  run cypher "SHOW INDEXES YIELD name WHERE name = 'probe_value' RETURN name;"
  assert_success
  refute_output --partial probe_value
}

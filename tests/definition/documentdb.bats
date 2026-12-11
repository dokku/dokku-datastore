#!/usr/bin/env bats
# What documentdb has that no other datastore does: a postgres cluster behind a
# mongodb gateway, accounts that each reach every database, names the gateway
# keeps for its own roles, and an image that reports its use unless told not to.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "documentdb" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE" pgcache
}

setup() {
  [[ "$PLUGIN" == "documentdb" ]] || skip "$DEFINITION is not documentdb"
}

# mongosh in the service's container, as the service's own account, against
# the gateway with the options given in the url's query
documentdb_eval() {
  local database="$1" options="$2" statement="$3"
  docker container exec -i "$(service_container)" mongosh --quiet \
    -u "$SERVICE" -p "$(cat "$(service_root)/PASSWORD")" \
    "mongodb://127.0.0.1:10260/$database?$options" --eval "$statement"
}

@test "($DEFINITION) the image is told not to report its use" {
  run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}'
  assert_success
  assert_line "DOCUMENTDB_USAGE_TELEMETRY=false"
}

@test "($DEFINITION) postgres is not reachable from outside the container" {
  local ip
  ip="$(container_inspect "$(service_container)" '{{ range .NetworkSettings.Networks }}{{ .IPAddress }}{{ end }}')"

  # the gateway answers on the container's address, and postgres only on its
  # loopback
  run docker container run --rm --network "container:$(service_container)" busybox:1.37.0 nc -z -w 5 "$ip" 10260
  assert_success
  run docker container run --rm --network "container:$(service_container)" busybox:1.37.0 nc -z -w 5 "$ip" 9712
  assert_failure
}

@test "($DEFINITION) the gateway accepts tls as well as plain connections" {
  run documentdb_eval "$(cat "$(service_root)/DATABASE_NAME")" "tls=true&tlsAllowInvalidCertificates=true" "print('encrypted')"
  assert_success
  assert_output "encrypted"
}

@test "($DEFINITION) the service's account reaches every database the service holds" {
  run documentdb_eval atelier "" 'db.paints.insertOne({name: "ochre"}); print(db.paints.countDocuments())'
  assert_success
  assert_output "1"
}

@test "($DEFINITION) a service or user named with a prefix the gateway keeps is refused" {
  run "$BIN" create --backend "$BACKEND" "$PLUGIN" pgcache --image "$IMAGE" --image-version "$IMAGE_VERSION"
  assert_failure
  assert_output --partial "Account names may not start with: citus, documentdb, internal_role, pg"
  [[ ! -d "$(service_root pgcache)" ]]

  run "$BIN" create-user "$PLUGIN" "$SERVICE" pgpainter
  assert_failure
  assert_output --partial "starts with pg"

  run "$BIN" info "$PLUGIN" "$SERVICE" --users
  refute_output --partial "pgpainter"
}

@test "($DEFINITION) no password reaches postgres's log" {
  local password
  password="$(cat "$(service_root)/PASSWORD")"

  run "$BIN" create-user "$PLUGIN" "$SERVICE" painter
  assert_success
  run "$BIN" set-user-password "$PLUGIN" "$SERVICE" painter
  assert_success

  # the image keeps postgres's log in its data directory
  run docker container exec "$(service_container)" sh -c 'cat "$DATA_PATH/pglog.log"'
  assert_success
  refute_output --partial "$password"
  refute_output --partial "$(cat "$(service_root)/auth/painter")"
}

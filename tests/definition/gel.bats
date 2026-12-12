#!/usr/bin/env bats
# What gel has that no other datastore does: an admin account bootstrapped with
# no password and given one through the admin socket, a server that only takes
# encrypted connections, branches for databases, roles with permissions, and an
# import that restores into a branch of its own before replacing the one named.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "gel" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "gel" ]] || skip "$DEFINITION is not gel"
}

# gel's client in the service's container, logged in as the account given,
# with every setting read from the environment. GEL_TEST_HOST, GEL_TEST_TLS and
# GEL_TEST_CA connect over another address, with another tls security and a
# certificate to verify the server with
gel_as() {
  local user="$1" password="$2" branch="$3"
  local -a env=(--env "GEL_HOST=${GEL_TEST_HOST:-127.0.0.1}" --env "GEL_USER=$user" --env "GEL_PASSWORD=$password"
    --env "GEL_BRANCH=$branch" --env "GEL_CLIENT_TLS_SECURITY=${GEL_TEST_TLS:-insecure}")
  [[ -z "$GEL_TEST_CA" ]] || env+=(--env "GEL_TLS_CA_FILE=$GEL_TEST_CA")
  shift 3
  docker container exec "${env[@]}" "$(service_container)" gel query --output-format tab-separated "$@"
}

# the address of the service's container on its network
container_ip() {
  container_inspect "$(service_container)" '{{ range .NetworkSettings.Networks }}{{ .IPAddress }}{{ "\n" }}{{ end }}' | head -n 1
}

gel_admin() {
  gel_as admin "$(cat "$(service_root)/PASSWORD")" "$(cat "$(service_root)/DATABASE_NAME")" "$@"
}

# the branches the server holds, one per line
branches() {
  gel_admin 'select sys::Branch.name'
}

@test "($DEFINITION) the container is never handed the admin password" {
  local password
  password="$(cat "$(service_root)/PASSWORD")"

  run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}{{ range .Args }}{{ println . }}{{ end }}'
  assert_success
  refute_output --partial "$password"

  run docker container exec "$(service_container)" ps -eo args
  assert_success
  refute_output --partial "$password"
}

@test "($DEFINITION) the admin account is only let in with the service's password" {
  run gel_admin 'select 1'
  assert_success
  assert_output "1"

  run gel_as admin "not-the-password" "$(cat "$(service_root)/DATABASE_NAME")" 'select 1'
  assert_failure
}

@test "($DEFINITION) the service's branch is the one a client lands on by default" {
  run docker container exec --env GEL_HOST=127.0.0.1 --env GEL_USER=admin --env "GEL_PASSWORD=$(cat "$(service_root)/PASSWORD")" \
    --env GEL_CLIENT_TLS_SECURITY=insecure "$(service_container)" gel query --output-format tab-separated 'select sys::get_current_branch()'
  assert_success
  assert_output "$(cat "$(service_root)/DATABASE_NAME")"
}

@test "($DEFINITION) the url a linked app is given encrypts without checking the certificate" {
  run "$BIN" info "$PLUGIN" "$SERVICE" --dsn
  assert_success
  assert_output --regexp '^gel://admin:[^@]+@[^/]+:5656/[a-z0-9_]+\?tls_security=insecure$'
}

@test "($DEFINITION) a client verifies the server with the certificate it prints" {
  run --separate-stderr "$BIN" invoke "$PLUGIN" certificate "$SERVICE"
  assert_success
  assert_line --index 0 "-----BEGIN CERTIFICATE-----"

  # over the container's own address, which the certificate does not name, so
  # it is only checked against the certificate itself
  "$BIN" invoke "$PLUGIN" certificate "$SERVICE" | docker container exec -i "$(service_container)" sh -c 'cat > /tmp/server.crt'
  GEL_TEST_HOST="$(container_ip)" GEL_TEST_TLS=no_host_verification GEL_TEST_CA=/tmp/server.crt run --separate-stderr gel_admin 'select 1'
  assert_success
  assert_output "1"

  # and checking the host as well fails, which is why the url does not
  GEL_TEST_HOST="$(container_ip)" GEL_TEST_TLS=strict GEL_TEST_CA=/tmp/server.crt run gel_admin 'select 1'
  assert_failure
}

@test "($DEFINITION) a user is not a superuser and reaches a branch made after it" {
  run "$BIN" create-user "$PLUGIN" "$SERVICE" painter
  assert_success
  run "$BIN" create-database "$PLUGIN" "$SERVICE" atelier
  assert_success

  local password
  password="$(cat "$(service_root)/auth/painter")"

  run gel_as painter "$password" atelier "create type Canvas { create property name: str; }" "insert Canvas { name := 'ochre' }" "select count(Canvas)"
  assert_success
  assert_line --index -1 "1"

  run gel_admin "select (select sys::Role filter .name = 'painter').superuser"
  assert_success
  assert_output "false"

  # a role is managed by a superuser alone
  run gel_as painter "$password" atelier "create role intruder { set password := 'intruder'; }"
  assert_failure

  run "$BIN" destroy-database "$PLUGIN" "$SERVICE" atelier --force
  assert_success
  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" painter --force
  assert_success
}

@test "($DEFINITION) a dump that cannot be restored leaves the branch as it was" {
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

  # nothing is left of the branch the dump was restored into
  run branches
  assert_success
  refute_output --partial dokku_
}

@test "($DEFINITION) an import replaces the branch while an app is connected to it" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" clobber "$SERVICE"
  assert_success

  # a session held open on the branch, the way a running app holds one
  docker container exec -d --env GEL_HOST=127.0.0.1 --env GEL_USER=admin --env "GEL_PASSWORD=$(cat "$(service_root)/PASSWORD")" \
    --env "GEL_BRANCH=$(cat "$(service_root)/DATABASE_NAME")" --env GEL_CLIENT_TLS_SECURITY=insecure "$(service_container)" \
    sh -c '(echo "select 1;"; sleep 30) | gel'
  sleep 2

  run "$BIN" import "$PLUGIN" "$SERVICE" <"$dump"
  assert_success

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "known"

  run branches
  assert_success
  refute_output --partial dokku_
}

@test "($DEFINITION) a reset empties the branch of its schema and keeps the accounts" {
  run "$(probe_path)" write "$SERVICE"
  assert_success

  run "$BIN" reset "$PLUGIN" "$SERVICE" --force
  assert_success

  run gel_admin "select count(schema::ObjectType filter .name = 'default::Probe')"
  assert_success
  assert_output "0"
}

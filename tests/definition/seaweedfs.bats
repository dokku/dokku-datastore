#!/usr/bin/env bats
# What seaweedfs has that no other datastore does: credentials written by the
# start script from files rather than handed to weed, a master, volume server
# and filer kept off the network, an admin ui with a login of its own, buckets
# named the way s3 names them, and users kept as identities in the filer.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "seaweedfs" ]]; then
    "$BIN" create --backend "$BACKEND" "$PLUGIN" "$SERVICE" --image "$IMAGE" --image-version "$IMAGE_VERSION" \
      --config-options "-volume.fileSizeLimitMB=128"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "seaweedfs" ]] || skip "$DEFINITION is not seaweedfs"
}

# the status of an s3 request made in the service's container with the keys
# given, which are read from the environment rather than an argument of the
# exec
s3_status() {
  local keys="$1"
  shift
  docker container exec --env "KEYS=$keys" "$(service_container)" sh -c \
    'curl -s -o /dev/null -w "%{http_code}" --aws-sigv4 "aws:amz:us-east-1:s3" --user "$KEYS" "$@"' _ "$@"
}

service_keys() {
  echo "$SERVICE:$(cat "$(service_root)/PASSWORD")"
}

bucket() {
  cat "$(service_root)/DATABASE_NAME"
}

# logs in to the admin ui with the password given, and prints where it sends
# the browser: the dashboard when the login is taken, and the login page again
# when it is not
admin_login() {
  docker container exec --env "PASSWORD=$1" "$(service_container)" sh -c '
    jar="$(mktemp)"
    token="$(curl -sS -c "$jar" http://127.0.0.1:23646/login | sed -n "s/.*name=\"csrf_token\" value=\"\([^\"]*\)\".*/\1/p" | head -n 1)"
    curl -sS -o /dev/null -w "%{redirect_url}" -b "$jar" -c "$jar" \
      --data-urlencode "csrf_token=$token" -d username=admin --data-urlencode "password=$PASSWORD" \
      http://127.0.0.1:23646/login
    rm -f "$jar"
  '
}

# the addresses each port in the container is listened on, one per line as
# address:port
listeners() {
  docker container exec "$(service_container)" netstat -tln | awk 'NR > 2 { print $4 }'
}

wait_for_admin() {
  for _ in $(seq 1 30); do
    docker container exec "$(service_container)" curl -s -o /dev/null http://127.0.0.1:23646/login && return 0
    sleep 1
  done
  return 1
}

@test "($DEFINITION) the container is never handed either password" {
  local password root_password
  password="$(cat "$(service_root)/PASSWORD")"
  root_password="$(cat "$(service_root)/ROOTPASSWORD")"

  run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}{{ range .Args }}{{ println . }}{{ end }}'
  assert_success
  refute_output --partial "$password"
  refute_output --partial "$root_password"

  # nor does any process hold either once the service has started, including
  # when it starts again on the data it already has
  run docker container exec "$(service_container)" ps -o args
  assert_success
  refute_output --partial "$password"
  refute_output --partial "$root_password"

  run rebuild_service
  assert_success
  run "$(probe_path)" write "$SERVICE"
  assert_success
  run docker container exec "$(service_container)" ps -o args
  assert_success
  refute_output --partial "$password"
  refute_output --partial "$root_password"
}

@test "($DEFINITION) the service's account is only let in with the service's password" {
  run s3_status "$(service_keys)" "http://127.0.0.1:8333/$(bucket)"
  assert_output "200"

  run s3_status "$SERVICE:not-the-password" "http://127.0.0.1:8333/$(bucket)"
  assert_output "403"

  # nor is a request with no keys at all, which seaweedfs lets in when it has
  # no identity
  run docker container exec "$(service_container)" curl -s -o /dev/null -w "%{http_code}" "http://127.0.0.1:8333/$(bucket)"
  assert_output "403"
}

@test "($DEFINITION) the url a linked app is given names the keys and the bucket" {
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --dsn
  assert_success
  assert_output --regexp "^http://$SERVICE:[^@]+@[^/]+:8333/$(bucket)\$"
}

@test "($DEFINITION) only s3 and the admin ui listen beyond the loopback interface" {
  run listeners
  assert_success

  local listener public=()
  for listener in "${lines[@]}"; do
    case "$listener" in
    127.0.0.1:*) ;;
    *) public+=("${listener##*:}") ;;
    esac
  done

  # s3, the admin ui, and the gateway's grpc port, which only takes a call
  # from the container itself while no signing key is set
  run bash -c 'printf "%s\n" "$@" | sort -un' _ "${public[@]}"
  assert_output "$(printf '%s\n' 8333 18333 23646)"
}

@test "($DEFINITION) the usage report is off and config options reach weed" {
  run docker container exec "$(service_container)" ps -o args
  assert_success
  assert_output --partial -- "-master.telemetry=false"
  assert_output --partial -- "-volume.fileSizeLimitMB=128"
}

@test "($DEFINITION) the admin ui logs in with the root password alone" {
  run wait_for_admin
  assert_success

  run docker container exec "$(service_container)" curl -s -o /dev/null -w "%{http_code} %{redirect_url}" http://127.0.0.1:23646/
  assert_output --partial "/login"

  run admin_login "$(cat "$(service_root)/ROOTPASSWORD")"
  assert_success
  assert_output --partial "/admin"

  run admin_login "$(cat "$(service_root)/PASSWORD")"
  assert_success
  assert_output --partial "Invalid+credentials"
}

@test "($DEFINITION) a changed password is kept when the service restarts" {
  run "$BIN" set "$PLUGIN" "$SERVICE" password "changed-$RANDOM-password"
  assert_success

  local new_keys
  new_keys="$(service_keys)"
  run s3_status "$new_keys" "http://127.0.0.1:8333/$(bucket)"
  assert_output "200"

  run "$BIN" restart "$PLUGIN" "$SERVICE"
  assert_success
  run "$(probe_path)" write "$SERVICE"
  assert_success

  run s3_status "$new_keys" "http://127.0.0.1:8333/$(bucket)"
  assert_output "200"
}

@test "($DEFINITION) a user reaches every bucket made in the service and makes none" {
  run "$BIN" create-user "$PLUGIN" "$SERVICE" painter brushstroke
  assert_success
  run "$BIN" create-database "$PLUGIN" "$SERVICE" gallery-wing
  assert_success

  run "$(probe_path)" write-as "$SERVICE" painter brushstroke gallery-wing
  assert_success
  run "$(probe_path)" read-as "$SERVICE" painter brushstroke "$(bucket)"
  assert_failure

  run "$(probe_path)" write-as "$SERVICE" painter brushstroke "$(bucket)"
  assert_success

  run s3_status painter:brushstroke -X PUT "http://127.0.0.1:8333/painters-own"
  assert_output "403"

  # a bucket the service no longer holds is taken from the user with it
  run "$BIN" destroy-database "$PLUGIN" "$SERVICE" gallery-wing --force
  assert_success
  run docker container exec "$(service_container)" curl -s http://127.0.0.1:8888/etc/iam/identities/painter.json
  assert_success
  refute_output --partial "gallery-wing"
  assert_output --partial "Write:$(bucket)"

  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" painter --force
  assert_success
  run s3_status painter:brushstroke "http://127.0.0.1:8333/$(bucket)"
  assert_output "403"
}

@test "($DEFINITION) an archive that cannot be read leaves the bucket as it was" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" clobber "$SERVICE"
  assert_success

  head -c 700 "$dump" >"$dump.short"
  run "$BIN" import "$PLUGIN" "$SERVICE" <"$dump.short"
  assert_failure

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "clobbered"

  # nothing is left of the bucket the import uploaded into
  run s3_status "$(service_keys)" "http://127.0.0.1:8333/"
  assert_output "200"
  run docker container exec --env "KEYS=$(service_keys)" "$(service_container)" sh -c \
    'curl -s --aws-sigv4 "aws:amz:us-east-1:s3" --user "$KEYS" http://127.0.0.1:8333/'
  refute_output --partial "dokku-import-"

  # and the archive that can be read replaces it
  run "$BIN" import "$PLUGIN" "$SERVICE" <"$dump"
  assert_success
  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "known"
}

@test "($DEFINITION) an import replaces what the bucket held" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"

  run s3_status "$(service_keys)" -X PUT --data-binary stray "http://127.0.0.1:8333/$(bucket)/stray"
  assert_output "200"

  run "$BIN" import "$PLUGIN" "$SERVICE" <"$dump"
  assert_success

  run s3_status "$(service_keys)" "http://127.0.0.1:8333/$(bucket)/stray"
  assert_output "404"
}

@test "($DEFINITION) a service whose bucket s3 would refuse is not created" {
  run "$BIN" create --backend "$BACKEND" "$PLUGIN" ab --image "$IMAGE" --image-version "$IMAGE_VERSION"
  assert_failure
  assert_output --partial "would create the database ab, which SeaweedFS cannot hold"

  run docker container inspect dokku.seaweedfs.ab
  assert_failure
}

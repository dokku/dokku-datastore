#!/usr/bin/env bats
# What etcd has that no other datastore does: a root account and authentication
# turned on by hand once the server answers, keys attached to leases that an
# export leaves out, and a history of every key that a reset compacts away.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "etcd" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "etcd" ]] || skip "$DEFINITION is not etcd"
}

# etcd's own client in the service's container, as the root account with the
# password given, or with none at all when it is empty
etcdctl_as() {
  local password="$1"
  shift
  if [[ -z "$password" ]]; then
    docker container exec "$(service_container)" etcdctl "$@"
    return
  fi
  docker container exec --env "ETCDCTL_USER=root:$password" "$(service_container)" etcdctl "$@"
}

# the same as the service's own root account
etcdctl() {
  etcdctl_as "$(cat "$(service_root)/PASSWORD")" "$@"
}

import_dump() {
  "$BIN" import "$PLUGIN" "$SERVICE" <"$1"
}

@test "($DEFINITION) a request is refused without the root password" {
  run etcdctl_as "" get dokku
  assert_failure
  assert_output --partial "user name is empty"

  run etcdctl_as "not-the-password" get dokku
  assert_failure
  assert_output --partial "authentication failed"

  run etcdctl auth status
  assert_success
  assert_output --partial "Authentication Status: true"
}

@test "($DEFINITION) the peer port is not reachable from outside the container" {
  run docker container run --rm --network "container:$(service_container)" curlimages/curl:8.16.0 -s \
    -o /dev/null -w '%{http_code}' "http://$(container_inspect "$(service_container)" '{{ range .NetworkSettings.Networks }}{{ .IPAddress }}{{ end }}'):2380/members"
  assert_failure
}

@test "($DEFINITION) an export carries every key and its bytes, and leaves out leased keys" {
  local dump="$BATS_TEST_TMPDIR/dump" lease
  etcdctl del --prefix "" >/dev/null
  etcdctl put paintings/easel "oil on canvas" >/dev/null
  # a value that is not text, which survives only as bytes
  printf '\x00\xff\x10' | docker container exec -i --env "ETCDCTL_USER=root:$(cat "$(service_root)/PASSWORD")" "$(service_container)" etcdctl put paintings/binary >/dev/null
  lease="$(etcdctl lease grant 600 | awk '{ print $2 }')"
  etcdctl put --lease "$lease" sessions/brush held >/dev/null
  run "$(probe_path)" write "$SERVICE"
  assert_success

  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run head -n 1 "$dump"
  assert_output --partial '"format": "dokku-etcd"'
  run tail -n 1 "$dump"
  assert_output '{"end": true, "keys": 3}'

  etcdctl del paintings/easel >/dev/null
  etcdctl put later sketch >/dev/null
  run "$(probe_path)" clobber "$SERVICE"
  assert_success

  run import_dump "$dump"
  assert_success

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "known"
  run etcdctl get paintings/easel --print-value-only
  assert_output "oil on canvas"
  run bash -c "docker container exec --env ETCDCTL_USER=root:$(cat "$(service_root)/PASSWORD") $(service_container) etcdctl get paintings/binary --print-value-only | od -An -tx1 | tr -d ' \n'"
  assert_output "00ff100a"

  # what was not in the archive is gone, the leased key along with it
  run etcdctl get later --print-value-only
  assert_output ""
  run etcdctl get sessions/brush --print-value-only
  assert_output ""
}

@test "($DEFINITION) an archive that cannot be imported leaves the keys as they were" {
  local dump="$BATS_TEST_TMPDIR/dump" lease
  run "$(probe_path)" clobber "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success
  lease="$(etcdctl lease grant 600 | awk '{ print $2 }')"
  etcdctl put --lease "$lease" sessions/palette held >/dev/null

  # cut short, so that it is refused before anything is replaced
  head -n 1 "$dump" >"$dump.short"
  run import_dump "$dump.short"
  assert_failure
  assert_output --partial "incomplete"

  # not an export at all
  echo "not an export" >"$dump.other"
  run import_dump "$dump.other"
  assert_failure
  assert_output --partial "not one written by an etcd export"

  # whole, but with a value larger than etcd takes in a request, which is only
  # refused once the keys the service had are deleted
  docker container run --rm -i --entrypoint python3 dokku/s3backup:0.20.0 -c '
import base64, json, sys
lines = sys.stdin.read().splitlines()
large = {"k": base64.b64encode(b"zz-large").decode(), "v": base64.b64encode(b"x" * (2 * 1024 * 1024)).decode()}
footer = json.loads(lines[-1])
footer["keys"] += 1
print("\n".join(lines[:-1] + [json.dumps(large), json.dumps(footer)]))
' <"$dump" >"$dump.large"
  run import_dump "$dump.large"
  assert_failure
  assert_output --partial "putting back the keys the service had"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"

  # a leased key is put back on the lease it had
  run etcdctl get sessions/palette -w json
  assert_output --partial "\"lease\":$((16#$lease))"
}

@test "($DEFINITION) reset revokes every lease, compacts the history and keeps the password" {
  local lease revision
  etcdctl put history first >/dev/null
  revision="$(etcdctl get history -w json | sed 's/.*"revision":\([0-9]*\).*/\1/')"
  etcdctl put history second >/dev/null
  lease="$(etcdctl lease grant 600 | awk '{ print $2 }')"

  run "$BIN" reset "$PLUGIN" "$SERVICE" --force
  assert_success

  # asked with the password the service had before
  run etcdctl get "" --prefix --keys-only
  assert_success
  assert_output ""
  run etcdctl lease list
  assert_output --partial "found 0 leases"
  run etcdctl get history --rev "$revision"
  assert_failure
  assert_output --partial "compacted"
}

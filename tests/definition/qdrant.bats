#!/usr/bin/env bats
# What qdrant has that no other datastore does: an api key in place of an
# account, grpc served beside http, and a dump made of the server's own
# snapshots of each collection along with the aliases that point at them.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "qdrant" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "qdrant" ]] || skip "$DEFINITION is not qdrant"
}

# a request made beside the service with the api key given, which prints the
# body and then the status
request_as() {
  local key="$1" method="$2" path="$3"
  shift 3
  docker container run --rm --network "container:$(service_container)" curlimages/curl:8.16.0 -s \
    -w '\n%{http_code}' -H "api-key: $key" -X "$method" -H 'Content-Type: application/json' "http://127.0.0.1:6333/$path" "$@"
}

# the same with the service's own api key, failing unless it is answered with a
# 2xx
request() {
  local output
  output="$(request_as "$(cat "$(service_root)/PASSWORD")" "$@")"
  [[ "${output##*$'\n'}" == 2* ]] || fail "$output"
  echo "${output%$'\n'*}"
}

import_dump() {
  "$BIN" import "$PLUGIN" "$SERVICE" <"$1"
}

# what is in the snapshots volume, which is empty but for qdrant's own upload
# directory once a command is done with it
snapshots_left() {
  find "$(service_root)/snapshots" -mindepth 1 -not -path "$(service_root)/snapshots/tmp" -not -path "$(service_root)/snapshots/tmp/*" -print
}

@test "($DEFINITION) a request is refused without the service's api key" {
  run request_as "not-the-key" GET collections
  assert_success
  assert_line --index -1 "401"

  run docker container run --rm --network "container:$(service_container)" curlimages/curl:8.16.0 -s \
    -o /dev/null -w '%{http_code}' http://127.0.0.1:6333/collections
  assert_output "401"
}

@test "($DEFINITION) grpc is served beside http" {
  # grpc is http/2 from the first byte, which a server speaking only http/1
  # would not answer
  run docker container run --rm --network "container:$(service_container)" curlimages/curl:8.16.0 -s \
    --http2-prior-knowledge -o /dev/null -w '%{http_version}' http://127.0.0.1:6334/
  assert_output "2"
}

@test "($DEFINITION) an export carries every collection and the aliases that point at them" {
  local dump="$BATS_TEST_TMPDIR/dump"
  request PUT collections/paintings -d '{"vectors":{"size":2,"distance":"Dot"}}'
  request PUT "collections/paintings/points?wait=true" -d '{"points":[{"id":7,"vector":[0.3,0.4],"payload":{"value":"easel"}}]}'
  request POST collections/aliases -d '{"actions":[{"create_alias":{"collection_name":"paintings","alias_name":"gallery"}}]}'
  run "$(probe_path)" write "$SERVICE"
  assert_success

  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run snapshots_left
  assert_output ""

  request DELETE collections/paintings
  request PUT collections/later -d '{"vectors":{"size":2,"distance":"Dot"}}'
  run "$(probe_path)" clobber "$SERVICE"
  assert_success

  run import_dump "$dump"
  assert_success

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "known"
  run request GET collections/gallery/points/7
  assert_output --partial '"value":"easel"'
  run request GET aliases
  assert_output --partial '{"alias_name":"gallery","collection_name":"paintings"}'

  # what was not in the archive is gone, and nothing is left of the snapshots
  run request_as "$(cat "$(service_root)/PASSWORD")" GET collections/later
  assert_line --index -1 "404"
  run request GET collections/paintings/snapshots
  assert_output --partial '"result":[]'
  run snapshots_left
  assert_output ""
}

@test "($DEFINITION) an archive that cannot be restored leaves the data as it was" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" clobber "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success

  # cut short, so that it is refused before anything is replaced
  head -c 4096 "$dump" >"$dump.short"
  run import_dump "$dump.short"
  assert_failure

  # whole, but with snapshots qdrant cannot read
  docker container run --rm -i --entrypoint python3 dokku/s3backup:0.20.0 -c '
import io, sys, tarfile
source = tarfile.open(fileobj=sys.stdin.buffer, mode="r|")
target = tarfile.open(fileobj=sys.stdout.buffer, mode="w|")
for entry in source:
    data = source.extractfile(entry).read() if entry.isfile() else b""
    if entry.name.endswith(".snapshot"):
        data = bytes(len(data))
    target.addfile(entry, io.BytesIO(data))
target.close()
' <"$dump" >"$dump.corrupt"
  run import_dump "$dump.corrupt"
  assert_failure
  assert_output --partial "putting back the data the service had"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"
  run snapshots_left
  assert_output ""
}

@test "($DEFINITION) reset leaves no snapshots behind and keeps the api key" {
  request PUT collections/sketches -d '{"vectors":{"size":2,"distance":"Dot"}}'
  request POST "collections/sketches/snapshots?wait=true"

  run "$BIN" reset "$PLUGIN" "$SERVICE" --force
  assert_success

  # asked with the key the service had before
  run request GET collections
  assert_output --partial '"collections":[]'
  run snapshots_left
  assert_output ""
}

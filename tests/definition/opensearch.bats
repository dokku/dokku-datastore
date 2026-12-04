#!/usr/bin/env bats
# What opensearch has that no other datastore does: accounts its image ships
# with published passwords, a dump that is a snapshot of the server's, and majors
# a service moves between without its data being exported and imported.

load ../test_helper

UPGRADED="$SERVICE-upgraded"

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "opensearch" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE" "$UPGRADED"
}

setup() {
  [[ "$PLUGIN" == "opensearch" ]] || skip "$DEFINITION is not opensearch"
}

# a request made beside the service with the credentials given, which prints the
# status and then the body
request_as() {
  local credentials="$1" method="$2" path="$3"
  shift 3
  docker container run --rm --network "container:$(service_container)" curlimages/curl:8.16.0 -s \
    -w '\n%{http_code}' -u "$credentials" -X "$method" -H 'Content-Type: application/json' "http://127.0.0.1:9200/$path" "$@"
}

# the same as the service's own account, failing unless it is answered with a 2xx
request() {
  local output
  output="$(request_as "$SERVICE:$(cat "$(service_root)/PASSWORD")" "$@")"
  [[ "${output##*$'\n'}" == 2* ]] || fail "$output"
  echo "${output%$'\n'*}"
}

import_dump() {
  "$BIN" import "$PLUGIN" "$SERVICE" <"$1"
}

@test "($DEFINITION) a request is refused without the service's password" {
  for credentials in ":" "admin:admin" "kibanaserver:kibanaserver" "$SERVICE:not-the-password"; do
    run request_as "$credentials" GET ""
    assert_success
    assert_line --index -1 "401"
  done
}

@test "($DEFINITION) a user reads and writes data and manages nothing" {
  run "$BIN" create-user "$PLUGIN" "$SERVICE" painter easel_2
  assert_success

  run request_as painter:easel_2 PUT "paintings/_doc/1?refresh=true" -d '{"value":"known"}'
  assert_success
  assert_line --index -1 "201"

  # a search of everything leaves out what the user may not read
  run request_as painter:easel_2 GET _search
  assert_success
  assert_output --partial '"value":"known"'
  assert_line --index -1 "200"

  local path
  for path in _plugins/_security/api/internalusers .opendistro_security/_search _snapshot; do
    run request_as painter:easel_2 GET "$path"
    assert_success
    assert_line --index -1 "403"
  done

  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" painter --force
  assert_success
  run request_as painter:easel_2 GET ""
  assert_line --index -1 "401"
}

@test "($DEFINITION) an export carries data streams, closed indices, templates and pipelines" {
  local dump="$BATS_TEST_TMPDIR/dump"
  request PUT _component_template/replicas -d '{"template":{"settings":{"number_of_replicas":0}}}'
  request PUT _index_template/events -d '{"index_patterns":["events-*"],"data_stream":{},"composed_of":["replicas"]}'
  request PUT _ingest/pipeline/stamp -d '{"processors":[{"set":{"field":"stamped","value":"yes"}}]}'
  request POST "events-app/_doc?refresh=true" -d '{"@timestamp":"2026-01-01T00:00:00Z","value":"known"}'
  request PUT "archive/_doc/1?refresh=true" -d '{"value":"known"}'
  request POST archive/_close
  run "$(probe_path)" write "$SERVICE"
  assert_success

  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"

  request DELETE _data_stream/events-app
  request DELETE _index_template/events
  request DELETE _component_template/replicas
  request DELETE _ingest/pipeline/stamp
  request DELETE archive
  request PUT "later/_doc/1?refresh=true" -d '{"value":"later"}'
  run "$(probe_path)" clobber "$SERVICE"
  assert_success

  run import_dump "$dump"
  assert_success

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "known"
  run request GET events-app/_search
  assert_output --partial '"value":"known"'
  run request GET _index_template/events
  assert_output --partial '"replicas"'
  run request GET _ingest/pipeline/stamp
  assert_output --partial '"stamped"'
  run request GET "_cat/indices/archive?h=status&expand_wildcards=all"
  assert_output --partial "close"

  # what was not in the archive is gone, and nothing is left of the snapshots
  run request_as "$SERVICE:$(cat "$(service_root)/PASSWORD")" GET later
  assert_line --index -1 "404"
  run request GET _snapshot
  assert_output "{}"
}

@test "($DEFINITION) an archive that cannot be restored leaves the data as it was" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" clobber "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success

  # cut short, so that it is refused before anything is replaced
  head -c 40000 "$dump" >"$dump.short"
  run import_dump "$dump.short"
  assert_failure

  # whole, but with data in it that does not match its checksums
  docker container run --rm -i --entrypoint python3 dokku/s3backup:0.20.0 -c '
import io, sys, tarfile
source = tarfile.open(fileobj=sys.stdin.buffer, mode="r|")
target = tarfile.open(fileobj=sys.stdout.buffer, mode="w|")
for entry in source:
    data = source.extractfile(entry).read() if entry.isfile() else b""
    if "/__" in entry.name:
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
}

@test "($DEFINITION) an upgrade to the next major keeps the data and the password" {
  local next image
  next="$(next_definition)"
  [[ -n "$next" ]] || skip "$DEFINITION has no major above it"
  image="$(definition_image "$next")"

  create_service "$UPGRADED"
  run "$(probe_path)" write "$UPGRADED"
  assert_success

  run "$BIN" upgrade "$PLUGIN" "$UPGRADED" --image "${image%:*}" --image-version "${image##*:}"
  assert_success
  assert_equal "$(container_inspect "$(service_container "$UPGRADED")" '{{ .Config.Image }}')" "$image"

  run --separate-stderr "$(probe_path)" read "$UPGRADED"
  assert_success
  assert_output "known"
}

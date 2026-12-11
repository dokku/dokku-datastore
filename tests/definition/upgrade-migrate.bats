#!/usr/bin/env bats
# Exercises an upgrade that carries a service's data onto the next major
# version: the data survives, the old data is kept aside until it is removed,
# and nothing is touched unless the linked apps are stopped for it.

load ../test_helper

setup_file() {
  datastore_setup_file

  # the definition one major up, where this one has one that migrates the data
  # of a service moved onto it
  NEXT_DEFINITION="$(next_definition)"
  if [[ -n "$NEXT_DEFINITION" ]] && ! grep -q '^    migrate: true' "$REPO_ROOT/internal/registry/definitions/$NEXT_DEFINITION/docker-compose.yml" 2>/dev/null; then
    NEXT_DEFINITION=""
  fi
  export NEXT_DEFINITION

  if [[ -n "$NEXT_DEFINITION" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ -n "$NEXT_DEFINITION" ]] || skip "$DEFINITION has no next major that migrates its data"
}

# the directories an upgrade kept the old data in, one per line
previous_data() {
  find "$(service_root)" -mindepth 1 -maxdepth 1 -type d -name 'data.*' -exec basename {} \;
}

# whether the next definition declares a step migrating this one's data in
# place, rather than leaving it to an export and an import
migrates_in_place() {
  grep -q "^      $DEFINITION:$" "$REPO_ROOT/internal/registry/definitions/$NEXT_DEFINITION/docker-compose.yml"
}

# the extension a postgres flavor's image exists to ship, or nothing for the
# official image
flavor_extension() {
  case "$DEFINITION" in
  postgres-pgvector-*) echo vector ;;
  postgres-postgis-*) echo postgis ;;
  postgres-timescaledb-*) echo timescaledb ;;
  esac
}

@test "($DEFINITION) an upgrade that migrates the data needs the linked apps stopped" {
  run "$(probe_path)" write "$SERVICE"
  assert_success

  run --separate-stderr "$BIN" upgrade "$PLUGIN" "$SERVICE" --definition "$NEXT_DEFINITION"
  assert_failure
  assert_stderr --partial "--restart-apps"

  # refused before anything was touched, so the service runs on as it was
  run cat "$(service_root)/DEFINITION"
  assert_output "$DEFINITION"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"

  run previous_data
  assert_output ""
}

@test "($DEFINITION) an upgrade that exports and imports the data is refused without being agreed to" {
  ! migrates_in_place || skip "$NEXT_DEFINITION migrates the data of $DEFINITION in place"

  run "$(probe_path)" write "$SERVICE"
  assert_success

  # with no terminal to ask on, the answer is no
  run "$BIN" upgrade "$PLUGIN" "$SERVICE" --definition "$NEXT_DEFINITION" --restart-apps </dev/null
  assert_failure
  assert_output --partial "will be exported from $DEFINITION and imported into $NEXT_DEFINITION"
  assert_output --partial "nothing was changed"
  assert_output --partial "--force"
  refute_output --partial "Stopping all linked apps"

  # refused before anything was touched, so the service runs on as it was
  run cat "$(service_root)/DEFINITION"
  assert_output "$DEFINITION"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"

  run previous_data
  assert_output ""
}

@test "($DEFINITION) an upgrade onto an image that cannot restore the data is refused first" {
  [[ "$(flavor_extension)" == "timescaledb" ]] || skip "only timescaledb restores into the version that made the dump alone"

  run "$(probe_path)" write "$SERVICE"
  assert_success

  # data on a version the new image does not install by default, which it
  # cannot restore
  local version
  version="$("$(probe_path)" old-extension "$SERVICE" timescaledb)"
  [[ -n "$version" ]] || skip "the image installs no older timescaledb"

  run --separate-stderr "$BIN" upgrade "$PLUGIN" "$SERVICE" --definition "$NEXT_DEFINITION" --restart-apps
  local status_was="$status" stderr_was="$stderr" output_was="$output"

  # dropped before anything is asserted, so a failure here still leaves the
  # next test the service it expects
  "$(probe_path)" drop-old-extension "$SERVICE"

  status="$status_was" stderr="$stderr_was" output="$output_was"
  assert_failure
  assert_stderr --partial "the data uses timescaledb $version"
  refute_output --partial "Stopping all linked apps"

  # nothing was touched: the service runs where it did, on the data it had
  run cat "$(service_root)/DEFINITION"
  assert_output "$DEFINITION"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"

  run previous_data
  assert_output ""
}

# whether the next definition makes the accounts again rather than carrying
# them in the data, as documentdb does for the postgres roles its gateway's
# dumps never hold
remakes_accounts() {
  grep -q '^    remake_accounts: true' "$REPO_ROOT/internal/registry/definitions/$NEXT_DEFINITION/docker-compose.yml"
}

@test "($DEFINITION) an upgrade onto the next major carries the data across" {
  local extension
  extension="$(flavor_extension)"
  if [[ -n "$extension" ]]; then
    run --separate-stderr "$(probe_path)" extension "$SERVICE" "$extension"
    assert_success
    assert_output "$extension"
  fi
  if [[ "$extension" == "timescaledb" ]]; then
    run --separate-stderr "$(probe_path)" hypertable "$SERVICE"
    assert_success
    assert_output "probe_metrics"
  fi

  run "$(probe_path)" write "$SERVICE"
  assert_success

  # a role and a database beside the service's own, which the export
  # subcommand alone would leave behind
  local templates=""
  if [[ "$PLUGIN" == "postgres" ]]; then
    run "$(probe_path)" cluster "$SERVICE"
    assert_success

    # the template databases the image made, which come back as templates
    templates="$("$(probe_path)" templates "$SERVICE")"
  fi

  # a user and a database made in the service, which a definition that makes
  # the accounts again makes from what was recorded of them
  if remakes_accounts; then
    run "$BIN" create-user "$PLUGIN" "$SERVICE" painter
    assert_success
    run "$BIN" create-database "$PLUGIN" "$SERVICE" atelier
    assert_success
    run "$(probe_path)" write-as "$SERVICE" painter "$(cat "$(service_root)/auth/painter")" atelier
    assert_success
  fi

  run --separate-stderr "$BIN" upgrade "$PLUGIN" "$SERVICE" --definition "$NEXT_DEFINITION" --restart-apps --force
  assert_success

  # the official image migrates in place, and a step that fell back to an
  # export would say so
  if migrates_in_place; then
    assert_output --partial "in place"
    refute_output --partial "exporting and importing it instead"
    refute_stderr --partial "exporting and importing it instead"
  else
    assert_output --partial "Importing the data"
  fi
  if remakes_accounts; then
    assert_output --partial "Making the accounts of $SERVICE again"
  fi

  # a timescaledb whose catalog did not come back whole would refuse this, and
  # one left restoring would run no jobs
  if [[ "$extension" == "timescaledb" ]]; then
    run --separate-stderr "$(probe_path)" hypertable "$SERVICE"
    assert_success
    assert_output "probe_metrics"
  fi

  run cat "$(service_root)/DEFINITION"
  assert_output "$NEXT_DEFINITION"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"

  if [[ "$PLUGIN" == "postgres" ]]; then
    run --separate-stderr "$(probe_path)" read-cluster "$SERVICE"
    assert_success
    assert_output "probe_role:other"

    run --separate-stderr "$(probe_path)" templates "$SERVICE"
    assert_success
    assert_output "$templates"
  fi

  # the service's own account logged in to read the data above, and the user
  # made in it logs in with the password it was given before
  if remakes_accounts; then
    run --separate-stderr "$(probe_path)" read-as "$SERVICE" painter "$(cat "$(service_root)/auth/painter")" atelier
    assert_success
    assert_output "known"

    run "$BIN" info "$PLUGIN" "$SERVICE" --databases
    assert_output --partial "atelier"
  fi

  if [[ -n "$extension" ]]; then
    run --separate-stderr "$(probe_path)" has-extension "$SERVICE" "$extension"
    assert_success
    assert_output "$extension"
  fi

  run previous_data
  assert_output --regexp "^data\.$DEFINITION\.[0-9]{8}T[0-9]{6}$"
}

@test "($DEFINITION) upgrade-cleanup removes the data an upgrade kept aside" {
  [[ -n "$(previous_data)" ]] || skip "no upgrade kept data aside"

  run "$BIN" invoke "$PLUGIN" upgrade-cleanup "$SERVICE"
  assert_success

  run previous_data
  assert_output ""

  # and only that: the service still has the data it runs on
  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"
}

@test "($DEFINITION) destroy removes data an upgrade kept aside" {
  # kept aside the way an upgrade leaves it, owned by the user the datastore
  # writes as rather than by dokku. As root and in a shell named outright, since
  # not every image starts as root, and documentdb's entrypoint reads its
  # arguments as options of its own rather than running them
  run docker container run --rm --user 0 --entrypoint sh --volume "$(host_service_root):/service" "$IMAGE:$IMAGE_VERSION" \
    -c "mkdir -p /service/data.$DEFINITION.20261001T000000/base && chown -R 999:999 /service/data.$DEFINITION.20261001T000000 && chmod 700 /service/data.$DEFINITION.20261001T000000"
  assert_success

  run "$BIN" destroy "$PLUGIN" "$SERVICE" --force
  assert_success

  [[ ! -e "$(service_root)" ]] || fail "destroy left $(service_root) behind"
}

#!/usr/bin/env bats
# Exercises what a clone of a service is made with.

load ../test_helper

COPY="$SERVICE-copy"
OVERRIDE="$SERVICE-override"
ARGS="$SERVICE-args"
CUSTOM="$SERVICE-custom"
RETAGGED="$SERVICE-retagged"
BACKEND_COPY="$SERVICE-backend-copy"
OTHER_VERSION="other-version"
MOUNT_TARGET="/opt/dokku-mount"

setup_file() {
  datastore_setup_file

  # every setting given a value the defaults would not, so that finding it on
  # the clone means it was copied rather than defaulted. Log settings are left
  # out: a max-size is refused by a daemon that logs any way but json-file or
  # local, and the unit tests already cover copying them. The memory is generous,
  # since elasticsearch is killed as it starts in much less
  "$BIN" create --backend "$BACKEND" "$PLUGIN" "$SERVICE" --image "$IMAGE" --image-version "$IMAGE_VERSION" \
    --memory 2048 --shm-size 128m --restart unless-stopped --custom-env FOO=bar --wait-timeout 120 \
    --volume "$(mount_source clone):$MOUNT_TARGET:ro" --label com.example.team=data,ops
  "$BIN" set "$PLUGIN" "$SERVICE" backup-keyserver keys.example.com
  "$BIN" set "$PLUGIN" "$SERVICE" backup-mailto ops@example.com
  "$BIN" set "$PLUGIN" "$SERVICE" backup-storage-class STANDARD_IA
  "$BIN" set "$PLUGIN" "$SERVICE" backup-timestamp false
  "$BIN" set "$PLUGIN" "$SERVICE" backup-object-name "$SERVICE/latest"
}

teardown_file() {
  datastore_teardown_file "$BACKEND_COPY" "$COPY" "$OVERRIDE" "$ARGS" "$CUSTOM-copy" "$CUSTOM" "$RETAGGED-copy" "$RETAGGED" "$SERVICE-next" "$SERVICE"
  untag_custom_image
  untag_custom_image "$OTHER_VERSION"
}

# a clone copies the data through an export and an import, so a datastore
# without them has no clone to check
clone_or_skip() {
  run "$BIN" clone "$PLUGIN" "$SERVICE" "$@"
  if [[ "$status" -eq "$NOT_IMPLEMENTED_EXIT" ]]; then
    skip "$PLUGIN does not implement clone"
  fi
  assert_success
}

@test "($DEFINITION) a clone onto a reserved service name is refused" {
  local reserved
  reserved="$(reserved_name)"
  [[ -n "$reserved" ]] || skip "$DEFINITION reserves no names"

  # refused before the clone is announced, so nothing reads as though it started
  run --separate-stderr "$BIN" clone "$PLUGIN" "$SERVICE" "$reserved"
  if [[ "$status" -eq "$NOT_IMPLEMENTED_EXIT" ]]; then
    skip "$PLUGIN does not implement clone"
  fi
  assert_failure
  assert_stderr --partial "service name $reserved is reserved"
  refute_output --partial "Cloning"
  [[ ! -d "$(service_root "$reserved")" ]] || fail "a refused clone left $(service_root "$reserved") behind"
}

@test "($DEFINITION) a volume given at create is mounted from the start" {
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --mounts
  assert_success
  assert_output "$(mount_source clone):$MOUNT_TARGET:ro"

  run mount_of "$(service_container)" "$MOUNT_TARGET"
  assert_success
  assert_output "$(mount_source clone):false"
}

@test "($DEFINITION) a label given at create is on the container from the start" {
  # repeatable, and an array rather than a list, so the comma is the value's own
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --labels
  assert_success
  assert_output '{"com.example.team":"data,ops"}'

  run label_of "$(service_container)" com.example.team
  assert_success
  assert_output "data,ops"

  # and beside the labels dokku finds the container by, rather than in place of them
  run label_of "$(service_container)" dokku.service
  assert_success
  assert_output "$PLUGIN"
}

@test "($DEFINITION) a clone starts from the source's settings" {
  # the bug this closes: a clone made without repeating every flag landed on the
  # defaults rather than on what the source runs with
  clone_or_skip "$COPY"

  local key expected
  for key in memory shm-size custom-env restart-policy wait-timeout mounts labels backup-keyserver backup-mailto backup-storage-class backup-timestamp; do
    run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" "--$key"
    assert_success
    expected="$output"

    run --separate-stderr "$BIN" info "$PLUGIN" "$COPY" "--$key"
    assert_success
    assert_output "$expected"
  done

  # issue 17: backed up to the same bucket, a clone under the source's object
  # name would replace the source's backups
  run --separate-stderr "$BIN" info "$PLUGIN" "$COPY" --backup-object-name
  assert_success
  assert_output ""

  run container_inspect "$(service_container "$COPY")" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "unless-stopped"

  run mount_of "$(service_container "$COPY")" "$MOUNT_TARGET"
  assert_success
  assert_output "$(mount_source clone):false"

  run label_of "$(service_container "$COPY")" com.example.team
  assert_success
  assert_output "data,ops"
}

@test "($DEFINITION) a clone is made with its source's backend" {
  # only create is told which backend to use, so a clone made the other way
  # would be addressed differently from its source
  clone_or_skip "$BACKEND_COPY"

  run cat "$(service_root "$SERVICE")/BACKEND"
  assert_success
  assert_output "$BACKEND"

  run cat "$(service_root "$BACKEND_COPY")/BACKEND"
  assert_success
  assert_output "$BACKEND"
}

@test "($DEFINITION) a clone runs the definition its source is pinned to" {
  # rather than the one the source's image resolves to, which for a tag that
  # does not carry the major version is the newest definition
  tag_custom_image
  run "$BIN" create --backend "$BACKEND" "$PLUGIN" "$CUSTOM" --definition "$DEFINITION" --image "$CUSTOM_IMAGE" --image-version "$CUSTOM_IMAGE_VERSION"
  assert_success

  run "$BIN" clone "$PLUGIN" "$CUSTOM" "$CUSTOM-copy"
  if [[ "$status" -eq "$NOT_IMPLEMENTED_EXIT" ]]; then
    skip "$PLUGIN does not implement clone"
  fi
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$CUSTOM-copy" --definition
  assert_success
  assert_output "$DEFINITION"

  run --separate-stderr "$BIN" info "$PLUGIN" "$CUSTOM-copy" --image-version
  assert_success
  assert_output "$CUSTOM_IMAGE_VERSION"
}

@test "($DEFINITION) a flag passed to clone overrides that one setting" {
  local flags
  mapfile -t flags < <(password_flags "clonedpassword1234" "clonedrootpassword1234")
  clone_or_skip "$OVERRIDE" --restart no --wait-timeout 150 --custom-env "" --volume "" --label "" "${flags[@]}"

  # the clone is waited on for as long as it was told to be, not the source's
  assert_output --partial "to be ready (timeout: 150s)"

  run --separate-stderr "$BIN" info "$PLUGIN" "$OVERRIDE" --restart-policy
  assert_success
  assert_output "no"

  run --separate-stderr "$BIN" info "$PLUGIN" "$OVERRIDE" --wait-timeout
  assert_success
  assert_output "150"

  # given empty, which clears what the source has rather than keeping it
  run --separate-stderr "$BIN" info "$PLUGIN" "$OVERRIDE" --custom-env
  assert_success
  assert_output ""

  run container_inspect "$(service_container "$OVERRIDE")" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "no"

  # --volume given empty drops the mounts the source has
  run --separate-stderr "$BIN" info "$PLUGIN" "$OVERRIDE" --mounts
  assert_success
  assert_output ""

  run mount_of "$(service_container "$OVERRIDE")" "$MOUNT_TARGET"
  assert_success
  assert_output ""

  # --label given empty drops the labels the source has
  run --separate-stderr "$BIN" info "$PLUGIN" "$OVERRIDE" --labels
  assert_success
  assert_output ""

  run label_of "$(service_container "$OVERRIDE")" com.example.team
  assert_success
  assert_output ""

  # and what no flag was given for is still the source's
  run --separate-stderr "$BIN" info "$PLUGIN" "$OVERRIDE" --memory
  assert_success
  assert_output "2048"

  run --separate-stderr "$BIN" info "$PLUGIN" "$OVERRIDE" --backup-keyserver
  assert_success
  assert_output "keys.example.com"

  # the passwords are the clone's own, given rather than generated
  if declares_secret SERVICE_PASSWORD; then
    run cat "$(service_root "$OVERRIDE")/PASSWORD"
    assert_success
    assert_output "clonedpassword1234"
  fi

  if declares_secret SERVICE_ROOT_PASSWORD; then
    run cat "$(service_root "$OVERRIDE")/ROOTPASSWORD"
    assert_success
    assert_output "clonedrootpassword1234"
  fi
}

@test "($DEFINITION) a clone keeps the source's export and import arguments" {
  if [[ -z "$(extra_arg export)" ]]; then
    skip "$PLUGIN does not take extra arguments"
  fi

  run "$BIN" set "$PLUGIN" "$SERVICE" export-args -- "$(extra_arg export)"
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" import-args -- "$(extra_arg import)"
  assert_success

  # the data is copied with them, the export with the source's and the import
  # with the clone's, which it was given before the copy
  clone_or_skip "$ARGS"

  local key
  for key in export-args import-args; do
    run --separate-stderr "$BIN" info "$PLUGIN" "$ARGS" "--$key"
    assert_success
    assert_output "$(extra_arg "${key%-args}")"

    run "$BIN" set "$PLUGIN" "$SERVICE" "$key"
    assert_success
  done
}

@test "($DEFINITION) a clone given an image version runs on it" {
  # placed by name, so that the custom tags resolve to this run's definition
  # whatever they say, the way they would for a build of one's own
  tag_custom_image
  tag_custom_image "$OTHER_VERSION"
  run "$BIN" create --backend "$BACKEND" "$PLUGIN" "$RETAGGED" --definition "$DEFINITION" --image "$CUSTOM_IMAGE" --image-version "$CUSTOM_IMAGE_VERSION"
  assert_success

  run "$BIN" clone "$PLUGIN" "$RETAGGED" "$RETAGGED-copy" --image-version "$OTHER_VERSION"
  if [[ "$status" -eq "$NOT_IMPLEMENTED_EXIT" ]]; then
    skip "$PLUGIN does not implement clone"
  fi
  assert_success
  assert_output --partial "@ $CUSTOM_IMAGE:$OTHER_VERSION"

  run --separate-stderr "$BIN" info "$PLUGIN" "$RETAGGED-copy" --image
  assert_success
  assert_output "$CUSTOM_IMAGE"

  run --separate-stderr "$BIN" info "$PLUGIN" "$RETAGGED-copy" --image-version
  assert_success
  assert_output "$OTHER_VERSION"

  run --separate-stderr "$BIN" info "$PLUGIN" "$RETAGGED-copy" --definition
  assert_success
  assert_output "$DEFINITION"

  run container_inspect "$(service_container "$RETAGGED-copy")" '{{ .Config.Image }}'
  assert_success
  assert_output "$(running_image "$CUSTOM_IMAGE" "$OTHER_VERSION")"

  # and the source is left on what it ran
  run --separate-stderr "$BIN" info "$PLUGIN" "$RETAGGED" --image-version
  assert_success
  assert_output "$CUSTOM_IMAGE_VERSION"
}

@test "($DEFINITION) a clone onto another definition is refused" {
  local next tagged
  next="$(next_definition)"
  [[ -n "$next" ]] || skip "$DEFINITION has no next major"
  tagged="$(definition_image "$next")"

  # the clone would be placed on this definition with the next one's image,
  # which keeps its data elsewhere. Moving across is what upgrade is for
  run --separate-stderr "$BIN" clone "$PLUGIN" "$SERVICE" "$SERVICE-next" --image "${tagged%:*}" --image-version "${tagged##*:}"
  if [[ "$status" -eq "$NOT_IMPLEMENTED_EXIT" ]]; then
    skip "$PLUGIN does not implement clone"
  fi
  assert_failure
  assert_stderr --partial "which runs on the $next definition rather than the $DEFINITION definition"
  assert_stderr --partial "upgrade $SERVICE onto it first"
  refute_output --partial "Cloning"
  [[ ! -d "$(service_root "$SERVICE-next")" ]] || fail "a refused clone left $(service_root "$SERVICE-next") behind"
}

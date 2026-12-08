#!/usr/bin/env bats
# What cassandra has that no other datastore does: an account it makes for
# itself that the service's replaces, a dump of the sstables the server keeps
# that has to load back with every row's write time and ttl, and drops that
# leave a copy of what they dropped behind unless something clears it.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "cassandra" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "cassandra" ]] || skip "$DEFINITION is not cassandra"
}

# cql as the service's own account, on its keyspace, read from stdin so that a
# statement may run over several lines
cql() {
  printf "USE %s;\n%s\n" "$(keyspace)" "$1" | cassandra_cql "$SERVICE" "$(cat "$(service_root)/PASSWORD")"
}

keyspace() {
  cat "$(service_root)/DATABASE_NAME"
}

import_dump() {
  "$BIN" import "$PLUGIN" "$SERVICE" <"$1"
}

# the rows of the people table with what an import has to keep of each. The
# time left to live counts down, so it is read on its own
people() {
  cql "SELECT id, name, home, tags, WRITETIME(name) FROM people;"
}

# the seconds the first person has left to live, which only a row written with
# a ttl has
time_to_live() {
  cql "SELECT TTL(name) FROM people WHERE id = 1;" | awk '/^-+$/ { getline; gsub(/ /, ""); print; exit }'
}

# the snapshots cassandra holds of anything in the service's keyspaces
snapshots() {
  docker container exec "$(service_container)" nodetool listsnapshots | awk 'NR > 2 && NF > 2 { print $1, $2 }'
}

# a dump unpacked into a directory
unpack() {
  rm -rf "$2"
  mkdir -p "$2"
  tar -xzf "$1" -C "$2"
}

# a dump packed again from a directory, with its manifest written last as the
# export writes it. The tables are in a directory per keyspace, numbered
repack() {
  (cd "$1" && tar -czf "$2" [0-9]* dokku-cassandra.json)
}

# a dump with its manifest rewritten
rewrite_manifest() {
  local unpacked="$BATS_TEST_TMPDIR/unpacked"
  unpack "$1" "$unpacked"
  jq -c "$3" "$unpacked/dokku-cassandra.json" >"$unpacked/manifest.json"
  mv "$unpacked/manifest.json" "$unpacked/dokku-cassandra.json"
  repack "$unpacked" "$2"
}

@test "($DEFINITION) the superuser cassandra makes for itself only takes the root password" {
  run cassandra_cql cassandra cassandra "SELECT key FROM system.local;"
  assert_failure
  assert_output --partial "Bad credentials"

  run cassandra_cql cassandra "$(cat "$(service_root)/ROOTPASSWORD")" "LIST ROLES;"
  assert_success
  assert_line --regexp '^ *cassandra +\| +True +\|'
  assert_line --regexp "^ *$SERVICE +\| +False +\|"
}

@test "($DEFINITION) the service's account uses every keyspace and cannot read the accounts or manage roles" {
  run cql "CREATE KEYSPACE IF NOT EXISTS gallery WITH replication = {'class': 'SimpleStrategy', 'replication_factor': 1}; CREATE TABLE gallery.frames (id int PRIMARY KEY); DROP KEYSPACE gallery;"
  assert_success
  # the copy cassandra keeps of what it dropped, which the other tests check for
  docker container exec "$(service_container)" nodetool clearsnapshot --all -- gallery

  run cql "SELECT role FROM system_auth.roles;"
  assert_failure
  assert_output --partial "Unauthorized"
  run cql "CREATE ROLE forger WITH PASSWORD = 'x' AND LOGIN = true;"
  assert_failure
  assert_output --partial "Unauthorized"
  run cql "ALTER ROLE cassandra WITH PASSWORD = 'taken';"
  assert_failure
  assert_output --partial "Unauthorized"
}

@test "($DEFINITION) a user uses every keyspace and manages no roles" {
  run "$BIN" create-database "$PLUGIN" "$SERVICE" studio
  assert_success
  run "$BIN" create-user "$PLUGIN" "$SERVICE" painter easel_2
  assert_success

  run cassandra_cql painter easel_2 "CREATE TABLE studio.canvases (id int PRIMARY KEY); INSERT INTO studio.canvases (id) VALUES (1); SELECT id FROM studio.canvases;"
  assert_success
  run cassandra_cql painter easel_2 "CREATE TABLE $(keyspace).sketches (id int PRIMARY KEY);"
  assert_success

  run cassandra_cql painter easel_2 "CREATE ROLE forger WITH PASSWORD = 'x' AND LOGIN = true;"
  assert_failure
  assert_output --partial "Unauthorized"

  # a password changed straight after the user was made is taken rather than
  # refused for being changed too often
  run "$BIN" set-user-password "$PLUGIN" "$SERVICE" painter easel_3
  assert_success
  run cassandra_cql painter easel_2 "SELECT key FROM system.local;"
  assert_failure
  run cassandra_cql painter easel_3 "SELECT key FROM system.local;"
  assert_success

  run "$BIN" destroy-user "$PLUGIN" "$SERVICE" painter --force
  assert_success
  run cassandra_cql painter easel_3 "SELECT key FROM system.local;"
  assert_failure

  # and a destroyed keyspace leaves no copy of its data behind
  run "$BIN" destroy-database "$PLUGIN" "$SERVICE" studio --force
  assert_success
  run snapshots
  refute_output --partial "studio"
  cql "DROP TABLE sketches;"
}

@test "($DEFINITION) an export carries every row as the server keeps it, and its indexes" {
  local dump="$BATS_TEST_TMPDIR/dump" before
  cql "
    CREATE TYPE IF NOT EXISTS address (street text, number int);
    CREATE TABLE IF NOT EXISTS people (id int PRIMARY KEY, name text, home frozen<address>, tags set<text>)
      WITH comment = 'everyone';
    CREATE INDEX IF NOT EXISTS people_by_name ON people (name);
    CREATE CUSTOM INDEX IF NOT EXISTS people_by_tag ON people (tags) USING 'StorageAttachedIndex';
    INSERT INTO people (id, name, home, tags) VALUES (1, 'ann', {street: 'main', number: 1}, {'a', 'b'}) USING TTL 86400;
    INSERT INTO people (id, name, home, tags) VALUES (2, 'bob', {street: 'side', number: 2}, {'c'}) USING TIMESTAMP 1000;
  "
  before="$(people)"

  run --separate-stderr "$BIN" export "$PLUGIN" "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"

  cql "INSERT INTO people (id, name) VALUES (3, 'later'); CREATE TABLE later (id int PRIMARY KEY);"

  run import_dump "$dump"
  assert_success

  assert_equal "$(people)" "$before"
  run time_to_live
  assert_output --regexp '^[0-9]+$'
  [[ "$output" -gt 80000 ]] || fail "expected the row to keep its ttl, got $output"
  run cql "SELECT id FROM people WHERE name = 'bob'; SELECT id FROM people WHERE tags CONTAINS 'a';"
  assert_success
  assert_output --partial "2"
  assert_output --partial "1"
  run cql "DESCRIBE TABLES;"
  refute_output --partial "later"
  run cql "DESCRIBE TABLE people;"
  assert_output --partial "comment = 'everyone'"

  # the copy an import keeps while it runs is gone, as is anything its drops left
  run snapshots
  assert_output ""
  run bash -c "ls '$(service_root)/data' | grep dokku-import"
  assert_failure
}

@test "($DEFINITION) a dump that cannot be imported leaves the data as it was" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" clobber "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success

  # cut short, so that it is refused before anything is replaced
  head -c "$(($(wc -c <"$dump") - 20))" "$dump" >"$dump.short"
  run import_dump "$dump.short"
  assert_failure
  assert_output --partial "nothing was changed"

  # made by a release newer than the server's, which cannot read its sstables
  rewrite_manifest "$dump" "$dump.newer" '.release = "99.0.0"'
  run import_dump "$dump.newer"
  assert_failure
  assert_output --partial "nothing was changed"

  # whole, but with sstables the server refuses to load
  local unpacked="$BATS_TEST_TMPDIR/corrupt" data
  unpack "$dump" "$unpacked"
  for data in "$unpacked"/*/*/*-Data.db; do
    printf "not an sstable" >"$data"
  done
  repack "$unpacked" "$dump.corrupt"
  run import_dump "$dump.corrupt"
  assert_failure
  assert_output --partial "putting back the data the service had"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"
  run snapshots
  assert_output ""
}

@test "($DEFINITION) a reset keeps the keyspace and leaves no copy of what it dropped" {
  run "$(probe_path)" write "$SERVICE"
  assert_success

  run "$BIN" reset "$PLUGIN" "$SERVICE" --force
  assert_success

  run cql "DESCRIBE TABLES;"
  assert_success
  refute_output --partial "probe"
  run cassandra_cql "$SERVICE" "$(cat "$(service_root)/PASSWORD")" "DESCRIBE KEYSPACE $(keyspace);"
  assert_success
  assert_output --partial "CREATE KEYSPACE $(keyspace)"

  run snapshots
  assert_output ""
}

@test "($DEFINITION) config options are options for cassandra's jvm" {
  run "$BIN" set "$PLUGIN" "$SERVICE" config-options -- "-Ddokku.probe=reached"
  assert_success
  run rebuild_service
  assert_success

  run docker container exec "$(service_container)" sh -c 'tr "\0" " " </proc/1/cmdline'
  assert_success
  assert_output --partial -- "-Ddokku.probe=reached"

  run "$BIN" set "$PLUGIN" "$SERVICE" config-options
  assert_success
  run rebuild_service
  assert_success
}

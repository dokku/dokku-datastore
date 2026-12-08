#!/usr/bin/env bash
# Writes and reads back a known record, so the round trip proves the data
# survived rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read|write-extra|clobber-extra|read-extra|write-as|read-as> <service> [<user> <password> <database>]}"
SERVICE="${2:?usage: $0 <write|clobber|read|write-extra|clobber-extra|read-extra|write-as|read-as> <service> [<user> <password> <database>]}"
CONTAINER="dokku.cassandra.$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/cassandra/$SERVICE/PASSWORD")"
# the keyspace the service was created with, which is the service name with
# anything cassandra would refuse in one replaced, rather than the name itself
KEYSPACE="$(cat "$DOKKU_LIB_ROOT/services/cassandra/$SERVICE/DATABASE_NAME")"

# the -extra actions do the same in a second keyspace the service holds, which
# only an export of every keyspace carries
EXTRA_KEYSPACE="probe_extra"

# the -as actions do the same as a user, on a keyspace, each named rather than
# the service's own, which is how a keyspace or user made in the service is
# shown to be one a linked app can reach
AS_USER="${3:-}"
AS_PASSWORD="${4:-}"
AS_KEYSPACE="${5:-}"

# runs cql as a user on a keyspace, with the password in a credentials file
# rather than on cqlsh's command line. Only the values a select returns are
# printed, one per line
cql() {
  # shellcheck disable=SC2016
  docker container exec "$CONTAINER" bash -c '
    credentials="$(mktemp -d)"
    trap "rm -rf \"$credentials\"" EXIT
    printf "[PlainTextAuthProvider]\nusername = %s\npassword = %s\n" "$1" "$2" >"$credentials/credentials"
    chmod 600 "$credentials/credentials"
    HOME="$credentials" cqlsh --credentials "$credentials/credentials" --keyspace "$3" --no-color 127.0.0.1 9042 -e "$4"
  ' _ "$@" | awk '/^-+$/ { body = 1; next } /^$/ || /^\(/ { body = 0 } body { gsub(/^ +| +$/, ""); print }'
}

sql() {
  cql "$SERVICE" "$PASSWORD" "$KEYSPACE" "$1"
}

as_sql() {
  cql "$AS_USER" "$AS_PASSWORD" "$AS_KEYSPACE" "$1"
}

case "$ACTION" in
write)
  sql "CREATE TABLE IF NOT EXISTS probe (id int PRIMARY KEY, value text); INSERT INTO probe (id, value) VALUES (1, 'known');" >/dev/null
  ;;
clobber)
  sql "CREATE TABLE IF NOT EXISTS probe (id int PRIMARY KEY, value text); INSERT INTO probe (id, value) VALUES (1, 'clobbered');" >/dev/null
  ;;
read)
  sql "SELECT value FROM probe WHERE id = 1;"
  ;;
write-extra)
  sql "CREATE KEYSPACE IF NOT EXISTS $EXTRA_KEYSPACE WITH replication = {'class': 'SimpleStrategy', 'replication_factor': 1}; CREATE TABLE IF NOT EXISTS $EXTRA_KEYSPACE.probe (id int PRIMARY KEY, value text); INSERT INTO $EXTRA_KEYSPACE.probe (id, value) VALUES (1, 'known');" >/dev/null
  ;;
clobber-extra)
  sql "CREATE TABLE IF NOT EXISTS $EXTRA_KEYSPACE.probe (id int PRIMARY KEY, value text); INSERT INTO $EXTRA_KEYSPACE.probe (id, value) VALUES (1, 'clobbered');" >/dev/null
  ;;
read-extra)
  sql "SELECT value FROM $EXTRA_KEYSPACE.probe WHERE id = 1;"
  ;;
write-as)
  as_sql "CREATE TABLE IF NOT EXISTS probe_account (id int PRIMARY KEY, value text); INSERT INTO probe_account (id, value) VALUES (1, 'known');" >/dev/null
  ;;
read-as)
  as_sql "SELECT value FROM probe_account WHERE id = 1;"
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

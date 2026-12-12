#!/usr/bin/env bash
# Writes and reads back a known record, so the round trip proves the data
# survived rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read|write-extra|clobber-extra|read-extra|write-as|read-as> <service> [<user> <password> <database>]}"
SERVICE="${2:?usage: $0 <write|clobber|read|write-extra|clobber-extra|read-extra|write-as|read-as> <service> [<user> <password> <database>]}"
CONTAINER="dokku.documentdb.$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/documentdb/$SERVICE/PASSWORD")"
# the database the service was created with, which is the service name with
# anything a datastore would refuse in one replaced, rather than the name itself
DATABASE="$(cat "$DOKKU_LIB_ROOT/services/documentdb/$SERVICE/DATABASE_NAME")"

# the -extra actions do the same in a second database the service holds, which
# only an export of every database carries. Every account reaches every
# database, so it is reached as the service's own
EXTRA_DATABASE="probe_extra"

# the -as actions do the same as a user, on a database, each named rather than
# the service's own, which is how a database or user made in the service is
# shown to be one a linked app can reach
AS_USER="${3:-}"
AS_PASSWORD="${4:-}"
AS_DATABASE="${5:-}"

# mongosh, which the image ships, against the gateway inside the container
documentdb_eval() {
  local user="$1" password="$2" database="$3"
  docker container exec -i "$CONTAINER" mongosh --quiet \
    -u "$user" -p "$password" "mongodb://127.0.0.1:10260/$database" --eval "$4"
}

case "$ACTION" in
write)
  documentdb_eval "$SERVICE" "$PASSWORD" "$DATABASE" 'db.probe.deleteMany({}); db.probe.insertOne({value: "known"})' >/dev/null
  ;;
clobber)
  # $set is mongo's operator rather than a shell variable, so it stays unexpanded
  # shellcheck disable=SC2016
  documentdb_eval "$SERVICE" "$PASSWORD" "$DATABASE" 'db.probe.updateOne({}, {$set: {value: "clobbered"}})' >/dev/null
  ;;
read)
  documentdb_eval "$SERVICE" "$PASSWORD" "$DATABASE" 'db.probe.findOne().value'
  ;;
write-extra)
  documentdb_eval "$SERVICE" "$PASSWORD" "$EXTRA_DATABASE" 'db.probe.deleteMany({}); db.probe.insertOne({value: "known"})' >/dev/null
  ;;
clobber-extra)
  # shellcheck disable=SC2016
  documentdb_eval "$SERVICE" "$PASSWORD" "$EXTRA_DATABASE" 'db.probe.updateOne({}, {$set: {value: "clobbered"}})' >/dev/null
  ;;
read-extra)
  documentdb_eval "$SERVICE" "$PASSWORD" "$EXTRA_DATABASE" 'db.probe.findOne().value'
  ;;
write-as)
  documentdb_eval "$AS_USER" "$AS_PASSWORD" "$AS_DATABASE" 'db.probe_account.deleteMany({}); db.probe_account.insertOne({value: "known"})' >/dev/null
  ;;
read-as)
  documentdb_eval "$AS_USER" "$AS_PASSWORD" "$AS_DATABASE" 'db.probe_account.findOne().value'
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

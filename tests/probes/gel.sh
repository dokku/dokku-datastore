#!/usr/bin/env bash
# Writes and reads back a known record, so the round trip proves the data
# survived rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read|write-extra|clobber-extra|read-extra|write-as|read-as> <service> [<user> <password> <database>]}"
SERVICE="${2:?usage: $0 <write|clobber|read|write-extra|clobber-extra|read-extra|write-as|read-as> <service> [<user> <password> <database>]}"
CONTAINER="dokku.gel.$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/gel/$SERVICE/PASSWORD")"
# the branch the service was created with, which is the service name with
# anything a datastore would refuse in one replaced, rather than the name itself
DATABASE="$(cat "$DOKKU_LIB_ROOT/services/gel/$SERVICE/DATABASE_NAME")"

# the -extra actions do the same in a second branch the service holds, which
# only an export of every branch carries. Every account reaches every branch,
# so it is reached as the service's own
EXTRA_DATABASE="probe_extra"

# the -as actions do the same as a user, on a branch, each named rather than
# the service's own, which is how a branch or user made in the service is shown
# to be one a linked app can reach
AS_USER="${3:-}"
AS_PASSWORD="${4:-}"
AS_DATABASE="${5:-}"

# gel's own client, which the image ships, logged in over the loopback
# interface with the account given in the environment rather than as
# arguments. Each statement is an argument of its own
gel_query() {
  local user="$1" password="$2" branch="$3"
  shift 3
  docker container exec --env GEL_HOST=127.0.0.1 --env "GEL_USER=$user" --env "GEL_PASSWORD=$password" \
    --env "GEL_BRANCH=$branch" --env GEL_CLIENT_TLS_SECURITY=insecure "$CONTAINER" \
    gel query --output-format tab-separated "$@"
}

# a branch is made through the admin socket, which takes no password, the way
# the service makes one
make_branch() {
  docker container exec "$CONTAINER" sh -c '
    gel --admin --unix-path /run/gel --port 5656 --branch __edgedbsys__ query --output-format tab-separated "select sys::Branch.name" | grep -qxF "$1" ||
      echo "create empty branch $1;" | gel --admin --unix-path /run/gel --port 5656 --branch "$2" query --file - >/dev/null
  ' _ "$1" "$DATABASE"
}

# the type the record is kept in, made on the branch the first time it is
# written to
write_known() {
  local user="$1" password="$2" branch="$3" type="$4"
  if [[ "$(gel_query "$user" "$password" "$branch" "select exists (select schema::ObjectType filter .name = 'default::$type')")" != "true" ]]; then
    gel_query "$user" "$password" "$branch" "create type $type { create property value: str; }" >/dev/null
  fi
  gel_query "$user" "$password" "$branch" "delete $type" "insert $type { value := 'known' }" >/dev/null
}

case "$ACTION" in
write)
  write_known admin "$PASSWORD" "$DATABASE" Probe
  ;;
clobber)
  gel_query admin "$PASSWORD" "$DATABASE" "update Probe set { value := 'clobbered' }" >/dev/null
  ;;
read)
  gel_query admin "$PASSWORD" "$DATABASE" "select Probe.value"
  ;;
write-extra)
  make_branch "$EXTRA_DATABASE"
  write_known admin "$PASSWORD" "$EXTRA_DATABASE" Probe
  ;;
clobber-extra)
  gel_query admin "$PASSWORD" "$EXTRA_DATABASE" "update Probe set { value := 'clobbered' }" >/dev/null
  ;;
read-extra)
  gel_query admin "$PASSWORD" "$EXTRA_DATABASE" "select Probe.value"
  ;;
write-as)
  write_known "$AS_USER" "$AS_PASSWORD" "$AS_DATABASE" ProbeAccount
  ;;
read-as)
  gel_query "$AS_USER" "$AS_PASSWORD" "$AS_DATABASE" "select ProbeAccount.value"
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

#!/usr/bin/env bash
# Writes and reads back a known object, so the round trip proves the data
# survived rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read|write-extra|clobber-extra|read-extra|write-as|read-as> <service> [<user> <password> <database>]}"
SERVICE="${2:?usage: $0 <write|clobber|read|write-extra|clobber-extra|read-extra|write-as|read-as> <service> [<user> <password> <database>]}"
CONTAINER="dokku.seaweedfs.$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/seaweedfs/$SERVICE/PASSWORD")"
# the bucket the service was created with, which is the service name made the
# way s3 takes a bucket name, rather than the name itself
BUCKET="$(cat "$DOKKU_LIB_ROOT/services/seaweedfs/$SERVICE/DATABASE_NAME")"

# the -extra actions do the same in a second bucket the server holds, made by
# the service's own account the way an app makes one for itself, which only an
# export of every database carries
EXTRA_BUCKET="probe-extra"

# the -as actions do the same as a user, in a bucket, each named rather than
# the service's own, which is how a bucket or user made in the service is shown
# to be one a linked app can reach
AS_USER="${3:-}"
AS_PASSWORD="${4:-}"
AS_BUCKET="${5:-}"

# curl, which the image ships, signing each request with the keys given. A
# request s3 refuses fails, so a probe never reads an error back as a value
s3_as() {
  local keys="$1"
  shift
  docker container exec "$CONTAINER" curl -sSf --aws-sigv4 "aws:amz:us-east-1:s3" --user "$keys" "$@"
}

s3() {
  s3_as "$SERVICE:$PASSWORD" "$@"
}

# the s3 port answers a few seconds before the filer behind it is ready, so
# every action waits until buckets can be listed first
for _ in $(seq 1 60); do
  s3 -o /dev/null "http://127.0.0.1:8333/" 2>/dev/null && break
  sleep 1
done

case "$ACTION" in
write)
  s3 -X PUT --data-binary known "http://127.0.0.1:8333/$BUCKET/probe" >/dev/null
  ;;
clobber)
  s3 -X PUT --data-binary clobbered "http://127.0.0.1:8333/$BUCKET/probe" >/dev/null
  ;;
read)
  s3 "http://127.0.0.1:8333/$BUCKET/probe"
  echo
  ;;
write-extra)
  # made if it is not there yet, which s3 answers with an error when it is
  s3 -X PUT "http://127.0.0.1:8333/$EXTRA_BUCKET" >/dev/null 2>&1 || true
  s3 -X PUT --data-binary known "http://127.0.0.1:8333/$EXTRA_BUCKET/probe" >/dev/null
  ;;
clobber-extra)
  s3 -X PUT --data-binary clobbered "http://127.0.0.1:8333/$EXTRA_BUCKET/probe" >/dev/null
  ;;
read-extra)
  s3 "http://127.0.0.1:8333/$EXTRA_BUCKET/probe"
  echo
  ;;
write-as)
  s3_as "$AS_USER:$AS_PASSWORD" -X PUT --data-binary known "http://127.0.0.1:8333/$AS_BUCKET/probe_account" >/dev/null
  ;;
read-as)
  s3_as "$AS_USER:$AS_PASSWORD" "http://127.0.0.1:8333/$AS_BUCKET/probe_account"
  echo
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

#!/usr/bin/env bash
# Writes and reads back a known key, so the round trip proves the data survived
# rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read> <service>}"
SERVICE="${2:?usage: $0 <write|clobber|read> <service>}"
CONTAINER="dokku.etcd.$SERVICE"
PASSWORD="$(cat "$DOKKU_LIB_ROOT/services/etcd/$SERVICE/PASSWORD")"

# etcd's own client, which the image ships, as the root account the service
# password belongs to. The account is passed in the environment rather than
# as an argument
etcdctl() {
  docker container exec --env "ETCDCTL_USER=root:$PASSWORD" "$CONTAINER" etcdctl "$@"
}

# the port answers a moment before the server is serving, so every action waits
# for it first
for _ in $(seq 1 60); do
  etcdctl endpoint health >/dev/null 2>&1 && break
  sleep 1
done

case "$ACTION" in
write)
  etcdctl put probe known >/dev/null
  ;;
clobber)
  etcdctl put probe clobbered >/dev/null
  ;;
read)
  etcdctl get probe --print-value-only
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

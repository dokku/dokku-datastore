#!/usr/bin/env bash
# Shared by every integration test: the definition under test, where the binary
# keeps its services, and the checks more than one file makes.
#
# No dokku is installed. The binary needs a data root and a user to own what it
# writes, and nothing else, which is what keeps these per-definition checks
# rather than a dokku integration test.

bats_require_minimum_version 1.5.0
bats_load_library bats-support
bats_load_library bats-assert

# loaded from tests/ and tests/definition/ alike, so every path is built from
# here rather than from wherever bats was run
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if [[ -z "$DEFINITION" ]]; then
  echo "DEFINITION must name a directory in internal/registry/definitions" >&2
  exit 1
fi

DEFINITION_ROOT="$REPO_ROOT/internal/registry/definitions/$DEFINITION"
BIN="${BIN:-$REPO_ROOT/dokku-datastore}"
# the exit dokku expects of a plugin that does not handle a command
# shellcheck disable=SC2034
NOT_IMPLEMENTED_EXIT="${DOKKU_NOT_IMPLEMENTED_EXIT:-10}"

# one service per file, so two files never share a container or a service root.
# The hyphen is on purpose: a datastore's database name has it replaced, so the
# probes only find their record if they read the name the service recorded
SERVICE="${SERVICE:-ci-$(basename "$BATS_TEST_FILENAME" .bats)}"

# the command prefix rather than the directory: postgres-17 and postgres-18 are
# two definitions of one datastore, and the commands take the datastore
PLUGIN="$(awk '/^  plugin:/ { print $2; exit }' "$DEFINITION_ROOT/docker-compose.yml")"

# the image and version this definition pins, so a datastore split by major
# version runs the variant this run is for rather than whichever is newest, and
# a flavor such as postgres-pgvector-pg17 runs on its own image rather than the
# datastore's. Every create passes both
IMAGE="$(awk '/^FROM / { split($2, parts, ":"); print parts[1]; exit }' "$DEFINITION_ROOT/Dockerfile")"
IMAGE_VERSION="$(awk -F: '/^FROM / { print $2; exit }' "$DEFINITION_ROOT/Dockerfile")"

# the image a definition pins, as image:version, which is what a command taking
# its image_from that definition runs in. Called from the test files rather than
# from here
# shellcheck disable=SC2329
definition_image() {
  awk '/^FROM / { print $2; exit }' "$REPO_ROOT/internal/registry/definitions/$1/Dockerfile"
}

# the execution backend every service in this run is created with. A clone is
# made with its source's, so only create is told
BACKEND="${BACKEND:-docker}"

# the directory its services live in, which is the plugin name unless the
# definition says otherwise. Graphite's are under the name of the image it runs
DATA_DIR="$(awk '/^  data_directory:/ { print $2; exit }' "$DEFINITION_ROOT/docker-compose.yml")"
[[ -n "$DATA_DIR" ]] || DATA_DIR="$PLUGIN"

# a data root of its own unless one is handed in, and the user and group that
# own what the binary writes there. Called from setup_file so that every test in
# a file shares one root
datastore_setup_file() {
  if [[ -z "$DOKKU_LIB_ROOT" ]]; then
    DOKKU_LIB_ROOT="$(mktemp -d)"
    export DATASTORE_OWNS_LIB_ROOT=1
  fi
  export DOKKU_LIB_ROOT
  export DOKKU_LIB_HOST_ROOT="${DOKKU_LIB_HOST_ROOT:-$DOKKU_LIB_ROOT}"
  export DOKKU_SYSTEM_USER="${DOKKU_SYSTEM_USER:-$(id -un)}"
  export DOKKU_SYSTEM_GROUP="${DOKKU_SYSTEM_GROUP:-$(id -gn)}"

  # where scheduled backups are logged, rather than the logs of the host the
  # tests run on
  export DOKKU_LOGS_DIR="$BATS_FILE_TMPDIR/logs"
  mkdir -p "$DOKKU_LOGS_DIR"
}

# destroys the named services, and the data root only when it was made here: a
# root that was handed in belongs to whoever handed it in
datastore_teardown_file() {
  local service
  for service in "$@"; do
    "$BIN" destroy "$PLUGIN" "$service" --force >/dev/null 2>/dev/null || true
  done

  if [[ "$DATASTORE_OWNS_LIB_ROOT" == "1" ]]; then
    rm -rf "$DOKKU_LIB_ROOT"
  fi
}

# stands in for the dokku an app is linked through, with the named apps. The
# binary checks an app exists by its directory under the dokku root, and reads
# and writes its config through the installed dokku. Neither is here, so the
# apps are directories and dokku is a stand-in keeping the config of every app
# in a json file of its own, and recording every docker option it is asked to
# add or remove in docker-options.log beside them. Called from setup_file
fake_dokku_setup() {
  export DOKKU_ROOT="$BATS_FILE_TMPDIR/dokku-root"
  export FAKE_CONFIG_ROOT="$BATS_FILE_TMPDIR/config"
  mkdir -p "$FAKE_CONFIG_ROOT" "$BATS_FILE_TMPDIR/bin"

  local app
  for app in "$@"; do
    mkdir -p "$DOKKU_ROOT/$app"
  done

  cat >"$BATS_FILE_TMPDIR/bin/dokku" <<'EOS'
#!/usr/bin/env bash
set -eo pipefail

subcommand="$1"
shift
[[ "$1" == "--format" ]] && shift 2
[[ "$1" == "--no-restart" ]] && shift
app="$1"
config="$FAKE_CONFIG_ROOT/$app.json"
[[ -f "$config" ]] || echo '{}' >"$config"
shift || true

case "$subcommand" in
  config:export)
    cat "$config"
    ;;
  config:set)
    for entry in "$@"; do
      jq --arg key "${entry%%=*}" --arg value "${entry#*=}" '.[$key] = $value' "$config" >"$config.tmp"
      mv "$config.tmp" "$config"
    done
    ;;
  config:unset)
    for key in "$@"; do
      jq --arg key "$key" 'del(.[$key])' "$config" >"$config.tmp"
      mv "$config.tmp" "$config"
    done
    ;;
  docker-options:add | docker-options:remove)
    echo "$subcommand $app $*" >>"$FAKE_CONFIG_ROOT/docker-options.log"
    ;;
esac
EOS
  chmod +x "$BATS_FILE_TMPDIR/bin/dokku"

  # checking an app name asks for a plugin path, and with one set the link
  # triggers are fired through plugn
  fake_plugn_setup
}

# stands in for plugn with no plugin enabled, so a trigger is only recorded, one
# call per line, in PLUGN_LOG. It is called as `plugn trigger <name> ...`, and a
# trigger named by PLUGN_FAIL_TRIGGER fails, as a plugin implementing it would
fake_plugn_setup() {
  mkdir -p "$BATS_FILE_TMPDIR/bin"
  export PLUGIN_PATH="$BATS_FILE_TMPDIR/plugins"
  export PLUGN_LOG="$BATS_FILE_TMPDIR/plugn.log"
  mkdir -p "$PLUGIN_PATH/enabled"
  cat >"$BATS_FILE_TMPDIR/bin/plugn" <<EOS
#!/usr/bin/env bash
echo "\$*" >>$(printf '%q' "$PLUGN_LOG")
if [[ -n "\$PLUGN_FAIL_TRIGGER" ]] && [[ "\$2" == "\$PLUGN_FAIL_TRIGGER" ]]; then
  echo "the \$2 trigger failed" >&2
  exit 1
fi
EOS
  chmod +x "$BATS_FILE_TMPDIR/bin/plugn"

  [[ ":$PATH:" == *":$BATS_FILE_TMPDIR/bin:"* ]] || export PATH="$BATS_FILE_TMPDIR/bin:$PATH"
}

# the first name this definition reserves for a database of its own, or nothing
# when it reserves none. Definitions write the list on one line for this
reserved_name() {
  awk -F'[][]' '/^  reserved_names:/ { split($2, names, ","); gsub(/ /, "", names[1]); print names[1]; exit }' "$DEFINITION_ROOT/docker-compose.yml"
}

# the probe that writes and reads back a known record: the definition's own if
# it has one, and otherwise its datastore's, so that postgres-17, postgres-18
# and every postgres flavor share tests/probes/postgres.sh
probe_path() {
  if [[ -x "$REPO_ROOT/tests/probes/$DEFINITION.sh" ]]; then
    echo "$REPO_ROOT/tests/probes/$DEFINITION.sh"
    return
  fi

  echo "$REPO_ROOT/tests/probes/$PLUGIN.sh"
}

# runs a command with the datastore's image pulls turned off, through the
# disable-pull global property, and turns them back on afterwards whatever the
# command did
without_pull() {
  "$BIN" set --global "$PLUGIN" disable-pull true >/dev/null
  local status=0
  "$@" || status=$?
  "$BIN" set --global "$PLUGIN" disable-pull >/dev/null
  return "$status"
}

# creates a service on the version this definition pins
create_service() {
  "$BIN" create --backend "$BACKEND" "$PLUGIN" "$1" --image "$IMAGE" --image-version "$IMAGE_VERSION"
}

# the definition a create naming no image, version or definition lands on: the
# newest of the datastore's own, named <plugin> or <plugin>-<major>, where the
# major may be written the way the image's tags write it, as documentdb-pg18
# is, and never a flavor such as postgres-pgvector-pg18, whatever this run's
# definition is
default_definition() {
  local root="$REPO_ROOT/internal/registry/definitions" path name
  for path in "$root"/*; do
    name="$(basename "$path")"
    [[ "$name" == "$PLUGIN" || "$name" =~ ^$PLUGIN-[a-z]*[0-9]+$ ]] || continue
    [[ -f "$root/$name/docker-compose.yml" ]] || continue
    [[ "$(awk '/^  plugin:/ { print $2; exit }' "$root/$name/docker-compose.yml")" == "$PLUGIN" ]] || continue
    echo "$name"
  done | sort -V | tail -n 1
}

# the definition one major up from this one, empty where the plugin ships none.
# Each postgres major is followed by the next, and each pg17 flavor by its pg18
# counterpart
next_definition() {
  local next=""
  if [[ "$DEFINITION" =~ ^(.*[^0-9])([0-9]+)$ ]]; then
    next="${BASH_REMATCH[1]}$((BASH_REMATCH[2] + 1))"
  fi
  if [[ -n "$next" ]] && [[ -d "$REPO_ROOT/internal/registry/definitions/$next" ]]; then
    echo "$next"
  fi
}

# the image and version a definition pins, as <image>:<version>
definition_image() {
  awk '/^FROM / { print $2; exit }' "$REPO_ROOT/internal/registry/definitions/$1/Dockerfile"
}

# this definition's image under a name and tag no definition ships, the way a
# build of one's own is, so that only --definition can place it. Tagged from the
# pinned image, which every file's setup has already fetched, rather than pulled
# shellcheck disable=SC2034
CUSTOM_IMAGE="dokku-datastore-test/$DEFINITION"
CUSTOM_IMAGE_VERSION="not-a-version"

tag_custom_image() {
  docker image tag "$IMAGE:$IMAGE_VERSION" "$CUSTOM_IMAGE:${1:-$CUSTOM_IMAGE_VERSION}"
}

untag_custom_image() {
  docker image rm "$CUSTOM_IMAGE:${1:-$CUSTOM_IMAGE_VERSION}" >/dev/null 2>/dev/null || true
}

# the image a service created on the image and version given runs. That is
# the image itself, unless the definition's Dockerfile does more than name its
# base, in which case the service runs an image built on top of it, tagged for
# the definition and the version
running_image() {
  if grep -Eqv '^[[:space:]]*(#|$|FROM |ARG )' "$DEFINITION_ROOT/Dockerfile"; then
    echo "dokku/datastore-$DEFINITION:$2"
    return
  fi

  echo "$1:$2"
}

# whether this definition declares a secret that the environment variable,
# and so the flag handed down under it, sets
declares_secret() {
  grep -Eq "^[[:space:]]+env: $1\$" "$DEFINITION_ROOT/docker-compose.yml"
}

# whether this definition can be told the memory it uses for itself
declares_service_memory() {
  grep -Eq '^  service_memory:' "$DEFINITION_ROOT/docker-compose.yml"
}

# the service memory a new service of this definition is created with, empty
# for one that is created without one
service_memory_default() {
  awk '
    /^  service_memory:/ { found = 1; next }
    found && /^  [a-z_]+:/ { exit }
    found && /^    default:/ { print $2; exit }
  ' "$DEFINITION_ROOT/docker-compose.yml"
}

# the maxmemory a running redis or valkey service has, in bytes. Each ships its
# client under its own name, and both read the password from one variable
running_maxmemory() {
  docker container exec -e REDISCLI_AUTH="$(cat "$(service_root)/PASSWORD")" "$(service_container)" \
    "$PLUGIN-cli" --no-auth-warning CONFIG GET maxmemory | tail -n 1
}

# the password flags this definition takes, each given the value named for it,
# since a flag for a secret the definition does not have is refused
password_flags() {
  if declares_secret SERVICE_PASSWORD; then
    printf '%s\n' --password "$1"
  fi

  if declares_secret SERVICE_ROOT_PASSWORD; then
    printf '%s\n' --root-password "$2"
  fi
}

# an argument this definition's export or import tool takes that leaves the dump
# it makes or loads as usable as without it. Empty for a definition whose tools
# take none, which refuses extra arguments rather than dropping them
extra_arg() {
  case "$DEFINITION:$1" in
  mysql:export | mariadb:export) echo --hex-blob ;;
  mysql:import | mariadb:import) echo --max-allowed-packet=64M ;;
  postgres-*:export) echo --no-comments ;;
  postgres-*:import) echo --single-transaction ;;
  mongo:export | mongo:import | documentdb-*:export | documentdb-*:import) echo --numParallelCollections=1 ;;
  esac
}

# whether this definition can export and import every database in a service,
# which it declares on its export and import alike
exports_all_databases() {
  grep -Eq "^      all_databases:\$" "$DEFINITION_ROOT/docker-compose.yml"
}

# a flag no export or import tool has, to prove extra arguments reach the tool
# by having it refuse one
# shellcheck disable=SC2034
UNKNOWN_ARG="--dokku-datastore-not-a-flag"

service_root() {
  echo "$DOKKU_LIB_ROOT/services/$DATA_DIR/${1:-$SERVICE}"
}

# the service root as dockerd sees it, which is what a mount's source is
host_service_root() {
  echo "$DOKKU_LIB_HOST_ROOT/services/$DATA_DIR/${1:-$SERVICE}"
}

# the variable prefix the definition's environment variables are read under,
# which is the uppercased plugin name unless the definition says otherwise.
# Graphite's is STATSD
plugin_variable() {
  local variable
  variable="$(awk '/^  variable:/ { print $2; exit }' "$DEFINITION_ROOT/docker-compose.yml")"
  [[ -n "$variable" ]] || variable="$(echo "$PLUGIN" | tr '[:lower:]' '[:upper:]')"
  echo "$variable"
}

# the service's volumes, one "<key> <target>" per line in the order the
# definition declares them: each keyed by its source under the service root,
# at the target the definition mounts it. The hooks' own volumes are indented
# further and left out
volume_targets() {
  awk '
    /^    volumes:/ { volumes = 1; next }
    volumes && /^    [^ -]/ { volumes = 0 }
    volumes && /^[^ ]/ { volumes = 0 }
    volumes && /source:/ { key = $0; sub(/.*\{\{ \.HostRoot \}\}\//, "", key); gsub(/"/, "", key) }
    volumes && /target:/ { target = $0; sub(/.*target: */, "", target); print key " " target }
  ' "$DEFINITION_ROOT/docker-compose.yml"
}

# the volume the tests move: the data one where there is one, and otherwise the
# first the definition mounts. Empty for a definition that mounts none
volume_key() {
  local keys
  keys="$(volume_targets | awk '{ print $1 }')"
  if grep -qx data <<<"$keys"; then
    echo data
    return
  fi

  head -n 1 <<<"$keys"
}

# where the definition mounts a volume
default_target_of() {
  volume_targets | awk -v key="$1" '$1 == key { print $2; exit }'
}

service_container() {
  echo "dokku.$PLUGIN.${1:-$SERVICE}"
}

# the probe the plugin waits on a service with, which the tests reach the
# service with from another container
# shellcheck disable=SC2034
WAIT_IMAGE="$(awk -F'"' '/WaitImage *=/ { print $2; exit }' "$REPO_ROOT/internal/hostenv/hostenv.go")"

# the port the plugin waits on the service at. The tests reach the service on
# it rather than on the port its url names, which for graphite is statsd over
# udp, where there is no connection to make.
service_wait_port() {
  local name
  name="$(awk '/^  wait:/ { print $2; exit }' "$DEFINITION_ROOT/docker-compose.yml")"
  awk -v name="$name" '
    $1 == "-" && $2 == "name:" { found = ($3 == name); next }
    found && $1 == "target:" { print $2; exit }
  ' "$DEFINITION_ROOT/docker-compose.yml"
}

# how long, in seconds, the definition gives its service to become ready,
# never less than the probe's own 15
service_wait_timeout() {
  local timeout
  timeout="$(awk '/^  wait_timeout:/ { print $2; exit }' "$DEFINITION_ROOT/docker-compose.yml")"
  if [[ -z "$timeout" ]] || ((timeout < 15)); then
    timeout=15
  fi
  echo "$timeout"
}

# the service container's id, which changes only when it is made again
service_id() {
  container_inspect "$(service_container)" '{{ .Id }}'
}

container_inspect() {
  docker container inspect "$1" --format "$2"
}

# the whole restart policy, retry count included, as docker's own syntax
restart_policy_of() {
  container_inspect "$1" '{{ .HostConfig.RestartPolicy.Name }}:{{ .HostConfig.RestartPolicy.MaximumRetryCount }}'
}

# the value of one of a container's labels, empty when it has none of that key
label_of() {
  container_inspect "$1" "{{ index .Config.Labels \"$2\" }}"
}

# the source of whatever a container has mounted at a path, and whether it is
# writable, as <source>:<rw>. Empty when nothing is mounted there
mount_of() {
  container_inspect "$1" "{{ range .Mounts }}{{ if eq .Destination \"$2\" }}{{ .Source }}:{{ .RW }}{{ end }}{{ end }}"
}

# every host directory a container has bound, one <source> <destination> per line
binds_of() {
  container_inspect "$1" '{{ range .Mounts }}{{ if eq .Type "bind" }}{{ .Source }} {{ .Destination }}{{ "\n" }}{{ end }}{{ end }}'
}

# the destination of every docker volume a container has, one per line. A
# service has none of its own, so on a fresh one these are the anonymous volumes
# docker made for a VOLUME the image declares and nothing was bound over
volumes_of() {
  container_inspect "$1" '{{ range .Mounts }}{{ if eq .Type "volume" }}{{ .Destination }}{{ "\n" }}{{ end }}{{ end }}'
}

# whether a path is inside a directory or is the directory itself, with the trailing
# slash so that /var/solr is not taken to hold /var/solrdata
is_under() {
  [[ "$1" == "$2" || "$1" == "${2%/}/"* ]]
}

# the full path of everything below a path in a container, one per line,
# without the path itself. Read through docker rather than from the host, since
# a datastore leaves its files owned by a user the tests are not, and through a
# copy rather than an exec, since not every image ships a shell or find. The copy
# takes in whatever else is mounted below the path, as the container sees it
container_listing() {
  local parent
  parent="$(dirname "$2")"
  docker container cp "$1:$2" - | tar -tf - | awk -v parent="${parent%/}" -v path="$2" '
    { sub(/\/$/, ""); full = parent "/" $0 }
    full != path { print full }
  '
}

# a host directory to mount, under the data root so that it goes with it
mount_source() {
  local directory="$DOKKU_LIB_ROOT/mounts/$1"
  mkdir -p "$directory"
  echo "$directory"
}

# a stop removes the container and a start builds a new one, which is the only
# way a create-time setting reaches a service that is already running
rebuild_service() {
  "$BIN" stop "$PLUGIN" "${1:-$SERVICE}"
  "$BIN" start "$PLUGIN" "${1:-$SERVICE}"
}

# whether this definition encrypts its connections, which every one that does
# says by handing its certificate out
serves_tls() {
  grep -q '^    certificate:' "$DEFINITION_ROOT/docker-compose.yml"
}

# puts the certificate on stdin where a client in the service's container can
# verify the server with it
trust() {
  docker container exec -i "$(service_container "$1")" sh -c 'cat > /tmp/trusted.crt'
}

# a tls handshake with a port, made from inside the service's container and
# verified against the certificate it was last handed to trust. For a server
# that speaks tls from the first byte, which postgres does not. An image with no
# openssl, such as cassandra's, is asked with python's ssl module instead, which
# says what openssl does when the server is verified. Neither checks the host
# name, since the certificate a service makes names none
tls_handshake() {
  # shellcheck disable=SC2016
  docker container exec "$(service_container "$2")" sh -c '
    if command -v openssl >/dev/null 2>&1; then
      exec openssl s_client -connect "localhost:$1" -CAfile /tmp/trusted.crt -verify_return_error </dev/null
    fi
    exec python3 -c "
import socket, ssl, sys
context = ssl.create_default_context(cafile=\"/tmp/trusted.crt\")
context.check_hostname = False
with context.wrap_socket(socket.create_connection((\"127.0.0.1\", int(sys.argv[1])), timeout=10)) as connection:
    print(\"Protocol:\", connection.version())
    print(\"Verify return code: 0 (ok)\")
" "$1"
  ' _ "$1"
}

# runs cql in a cassandra service's container as a user, with the password in
# a credentials file rather than on cqlsh's command line. The statements are
# the arguments after the password, or stdin when there are none
cassandra_cql() {
  local user="$1" password="$2"
  shift 2
  # shellcheck disable=SC2016
  docker container exec -i "$(service_container)" bash -c '
    credentials="$(mktemp -d)"
    trap "rm -rf \"$credentials\"" EXIT
    printf "[PlainTextAuthProvider]\nusername = %s\npassword = %s\n" "$1" "$2" >"$credentials/credentials"
    chmod 600 "$credentials/credentials"
    if [[ "$#" -gt 2 ]]; then
      HOME="$credentials" cqlsh --credentials "$credentials/credentials" 127.0.0.1 9042 -e "$3"
    else
      HOME="$credentials" cqlsh --credentials "$credentials/credentials" 127.0.0.1 9042
    fi
  ' _ "$user" "$password" "$@"
}

# what a rabbitmq port answers an amqp client's greeting with, in plain text.
# The broker replies with the properties it starts a connection with, its
# product name among them. The frame is read whole, by the size its header
# gives, since how long it is depends on the broker and the service's name
amqp_greeting() {
  # shellcheck disable=SC2016
  docker container exec "$(service_container "$2")" bash -c '
    exec 3<>"/dev/tcp/127.0.0.1/$1"
    printf "AMQP\x00\x00\x09\x01" >&3
    read -r a b c d < <(timeout 5 head -c 7 <&3 | od -An -tu1 -j3 -N4)
    timeout 5 head -c "$(((a << 24) | (b << 16) | (c << 8) | d))" <&3 | tr -cd "[:print:]"
  ' _ "$1"
}

# what a port answers an amqp 1.0 client's protocol header with, the four bytes
# that name the protocol. A broker that takes amqp 1.0 sends a header back, so it
# answers "AMQP" in plain text
amqp_header() {
  # shellcheck disable=SC2016
  docker container exec "$(service_container "$2")" bash -c '
    exec 3<>"/dev/tcp/127.0.0.1/$1"
    printf "AMQP\x00\x01\x00\x00" >&3
    timeout 5 head -c 4 <&3
  ' _ "$1"
}

# the status an http client beside the service gets for a url. Certificates are
# not checked here, since the one a service makes names no host: tls_handshake
# is what verifies it
http_status() {
  docker container run --rm --network "container:$(service_container "$2")" curlimages/curl:8.16.0 \
    -ks -o /dev/null -w '%{http_code}' "$1"
}

# a request to a graphite service's grafana from a client beside the service,
# as the admin account the image's own config names
grafana() {
  docker container run --rm --network "container:$(service_container)" curlimages/curl:8.16.0 \
    -fsS -u admin:admin "$@"
}

# the service is ready once nginx answers, which is before grafana does
wait_for_grafana() {
  for _ in $(seq 1 150); do
    grafana -o /dev/null http://127.0.0.1:80/api/health 2>/dev/null && return 0
    sleep 2
  done

  echo "grafana did not answer" >&2
  return 1
}

# the datasource the image adds, as grafana describes it. The image adds it
# after grafana answers, on every start, so it is waited on rather than looked
# up once
wait_for_datasource() {
  wait_for_grafana || return 1
  for _ in $(seq 1 30); do
    grafana "http://127.0.0.1:80/api/datasources/name/Local%20Graphite" 2>/dev/null && return 0
    sleep 2
  done

  echo "grafana did not add the Local Graphite datasource" >&2
  return 1
}

# the mode of a file or folder, as octal permission bits
assert_mode() {
  local expected="$1" path="$2" mode
  mode="$(stat -c '%a' "$path" 2>/dev/null || stat -f '%Lp' "$path")"
  [[ "$mode" == "$expected" ]] || fail "expected $path to be $expected, got $mode"
}

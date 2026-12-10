#!/usr/bin/env bats
# An exposed service publishes its ports through a second container, the
# ambassador, which forwards to the service over a network they share. It used
# to be linked to the service container instead. Docker refuses to start a
# container linked to one that is not running, which is how an exposed service
# used to fail to come back after a stop and a start, and docker 29 no longer
# hands a linked container the environment the ambassador found the service by.
# A service on the default bridge shares a network of its own with its
# ambassador, which reaches it there by name rather than by an address docker
# hands out again whenever it starts the service after a reboot.

load ../test_helper

# kafka's container is made again by an expose and an unexpose, which ask first.
# Nothing else is forced, so that a datastore that starts asking fails here
FORCE=()
if [[ "$DEFINITION" == "kafka" ]]; then
  FORCE=(--force)
fi

setup_file() {
  datastore_setup_file
  create_service "$SERVICE"
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  AMBASSADOR="$(service_container).ambassador"
  PORT_FILE="$(service_root)/PORT"

  # the ports the first expose landed on, kept for the tests that need ports
  # known to be free
  EXPOSED_PORTS_FILE="$BATS_FILE_TMPDIR/exposed-ports"

  # an internal network the service is put on the way a link puts it on one
  INTERNAL_NETWORK="$(service_container).ci-expose-app"

  # the network the service and its ambassador share
  AMBASSADOR_NETWORK="$(service_container).ambassador.network"

  # a container that takes the address the service had, so docker hands it
  # another one
  SQUATTER="$(service_container).ci-squatter"

  # the image the ambassador is made from when nothing says otherwise, read from
  # the source rather than repeated here so a bump cannot leave this behind
  DEFAULT_AMBASSADOR_IMAGE="$(awk -F'"' '/DefaultAmbassadorImage = / { print $2; exit }' "$REPO_ROOT/internal/hostenv/hostenv.go")"
}

teardown() {
  docker container rm --force "$SQUATTER" >/dev/null 2>/dev/null || true

  # a failed test can leave the service on the internal network, or the plugin
  # told to make its ambassador from another image, which every later test
  # would find
  if docker network inspect "$INTERNAL_NETWORK" >/dev/null 2>/dev/null; then
    docker network disconnect --force "$INTERNAL_NETWORK" "$(service_container)" >/dev/null 2>/dev/null || true
    docker network rm "$INTERNAL_NETWORK" >/dev/null 2>/dev/null || true
  fi
  "$BIN" set --global "$PLUGIN" ambassador-image >/dev/null 2>/dev/null || true
}

# puts the service container on an internal network, the way linking it to an
# app does
join_internal_network() {
  docker network create --internal "$INTERNAL_NETWORK" >/dev/null
  docker network connect "$INTERNAL_NETWORK" "$(service_container)"
}

# the ambassador is up, was made by docker-port-forward rather than with a
# legacy link, restarts the way its service does, fronts the container the
# service has now, and publishes the port the service was exposed on
assert_ambassador() {
  local step="$1" expected_restart="${2:-always}" state managed links restart fronted service_id published host_port
  state="$(container_inspect "$AMBASSADOR" '{{ .State.Status }}' 2>/dev/null || true)"
  [[ "$state" == "running" ]] || fail "$step: expected the ambassador to be running, got '$state'"

  managed="$(container_inspect "$AMBASSADOR" '{{ index .Config.Labels "com.dokku.port-forward" }}')"
  [[ "$managed" == "true" ]] || fail "$step: expected the ambassador to be made by docker-port-forward, got '$managed'"

  links="$(container_inspect "$AMBASSADOR" '{{ len .HostConfig.Links }}')"
  [[ "$links" == "0" ]] || fail "$step: expected the ambassador to have no links, got $links"

  restart="$(restart_policy_of "$AMBASSADOR")"
  [[ "${restart%:0}" == "$expected_restart" ]] || fail "$step: expected the ambassador to restart $expected_restart, got '$restart'"

  fronted="$(container_inspect "$AMBASSADOR" '{{ index .Config.Labels "dokku.ambassador.container-id" }}')"
  service_id="$(container_inspect "$(service_container)" '{{ .Id }}')"
  [[ "$fronted" == "$service_id" ]] || fail "$step: expected the ambassador to front $service_id, got '$fronted'"

  # docker's own view of what is published rather than a connection to it: the
  # userland proxy accepts a connection on a published port whether or not
  # anything answers behind it. The port file may name an address as well as a
  # port, and only the port is looked for here
  published="$(docker container port "$AMBASSADOR")"
  host_port="$(awk '{ print $1 }' "$PORT_FILE")"
  host_port="${host_port##*:}"
  [[ "$published" == *":$host_port"* ]] || fail "$step: expected port $host_port to be published, got '$published'"

  assert_ambassador_network "$step"
  assert_protocols "$step"
}

# the ambassador is on a network the service shares with it and nothing else,
# and on nothing else itself, and dials the service there by name. Docker
# publishes no ports from a container whose only network is internal, so one on
# a link network reports its ports as published while nothing listens on them.
# The default bridge has no dns, so one on it dials the service by an address
# docker hands out again whenever it starts the service
assert_ambassador_network() {
  local step="$1" label networks internal attached target
  label="$(container_inspect "$AMBASSADOR" '{{ index .Config.Labels "dokku.ambassador.network" }}')"
  [[ "$label" == "$AMBASSADOR_NETWORK" ]] || fail "$step: expected the ambassador to record the $AMBASSADOR_NETWORK network, got '$label'"

  # shellcheck disable=SC2016
  networks="$(container_inspect "$AMBASSADOR" '{{ range $name, $_ := .NetworkSettings.Networks }}{{ $name }} {{ end }}')"
  [[ "$networks" == "$AMBASSADOR_NETWORK " ]] || fail "$step: expected the ambassador on the $AMBASSADOR_NETWORK network alone, got '$networks'"

  internal="$(docker network inspect "$AMBASSADOR_NETWORK" --format '{{ .Internal }}')"
  [[ "$internal" == "false" ]] || fail "$step: expected the $AMBASSADOR_NETWORK network not to be internal"

  # shellcheck disable=SC2016
  attached="$(container_inspect "$(service_container)" '{{ range $name, $_ := .NetworkSettings.Networks }}{{ $name }} {{ end }}')"
  [[ " $attached" == *" $AMBASSADOR_NETWORK "* ]] || fail "$step: expected the service on the $AMBASSADOR_NETWORK network, got '$attached'"

  target="$(container_inspect "$AMBASSADOR" '{{ index .Config.Labels "com.dokku.port-forward.target-address" }}')"
  [[ "$target" == "$(service_container)" ]] || fail "$step: expected the ambassador to dial $(service_container), got '$target'"
}

assert_ambassador_network_gone() {
  if docker network inspect "$AMBASSADOR_NETWORK" >/dev/null 2>/dev/null; then
    fail "$1: expected no $AMBASSADOR_NETWORK network, found one"
  fi
}

# the service's address on a network it is on
service_address() {
  container_inspect "$(service_container)" "{{ (index .NetworkSettings.Networks \"$1\").IPAddress }}"
}

# the ambassador reaches the service by name, from where it runs
assert_ambassador_reaches_service() {
  run docker container run --rm --network "container:$AMBASSADOR" "$WAIT_IMAGE" -c "$(service_container):$(service_wait_port)" -t "$(service_wait_timeout)"
  assert_success
}

# every port is published and forwarded over the protocol its definition
# declares. Graphite's statsd is the only udp port shipped; the rest are tcp
assert_protocols() {
  local step="$1" expected_udp="" bindings forwarded label port
  [[ "$DEFINITION" == "graphite" ]] && expected_udp="8125"

  label="$(container_inspect "$AMBASSADOR" '{{ index .Config.Labels "dokku.ambassador.udp-ports" }}')"
  [[ "$label" == "$expected_udp" ]] || fail "$step: expected the ambassador to record udp ports '$expected_udp', got '$label'"

  # shellcheck disable=SC2016
  bindings="$(container_inspect "$AMBASSADOR" '{{ range $port, $_ := .HostConfig.PortBindings }}{{ $port }} {{ end }}')"
  forwarded="$(container_inspect "$AMBASSADOR" '{{ index .Config.Labels "com.dokku.port-forward.ports" }}')"

  if [[ -z "$expected_udp" ]]; then
    [[ "$bindings" != *"/udp"* ]] || fail "$step: expected nothing published over udp, got '$bindings'"
    [[ "$forwarded" != *"/udp"* ]] || fail "$step: expected nothing forwarded over udp, got '$forwarded'"
    return
  fi

  for port in ${expected_udp//,/ }; do
    [[ " $bindings" == *" $port/udp "* ]] || fail "$step: expected $port to be published over udp, got '$bindings'"
    [[ " $bindings" != *" $port/tcp "* ]] || fail "$step: expected $port not to be published over tcp, got '$bindings'"
    [[ ",$forwarded," == *":$port/udp,"* ]] || fail "$step: expected $port to be forwarded over udp, got '$forwarded'"
  done
}

# every port the ambassador publishes is bound on one host address, empty for
# every interface, which is what a plain docker --publish binds
assert_bound_on() {
  local step="$1" expected="$2" bound
  # shellcheck disable=SC2016
  bound="$(container_inspect "$AMBASSADOR" '{{ range $port, $bindings := .HostConfig.PortBindings }}{{ range $bindings }}[{{ .HostIp }}]{{ end }}{{ end }}')"
  [[ -n "$bound" && -z "${bound//"[$expected]"/}" ]] || fail "$step: expected every port to be bound on '$expected', got '$bound'"
}

assert_no_ambassador() {
  if docker container inspect "$AMBASSADOR" >/dev/null 2>/dev/null; then
    fail "$1: expected no ambassador, found one"
  fi
}

# the ambassador's id, which changes only when it is replaced
ambassador_id() {
  container_inspect "$AMBASSADOR" '{{ .Id }}'
}

# the ambassador's range of client addresses, both as it records the property
# and as the socat command it runs enforces it; empty when it has none
assert_source_range() {
  local step="$1" expected="$2" label command
  label="$(container_inspect "$AMBASSADOR" '{{ index .Config.Labels "dokku.ambassador.source-range" }}')"
  [[ "$label" == "$expected" ]] || fail "$step: expected the ambassador to record source range '$expected', got '$label'"

  command="$(container_inspect "$AMBASSADOR" '{{ index .Config.Cmd 0 }}')"
  if [[ -z "$expected" ]]; then
    [[ "$command" != *"range="* ]] || fail "$step: expected no source range in '$command'"
  else
    [[ "$command" == *",range=$expected "* ]] || fail "$step: expected source range $expected in '$command'"
  fi
}

# the dsn a linked app is handed, pointed at a host and at the host port the
# port it names is exposed on: the same scheme, credentials and path, so a
# client off the host authenticates the way the app does
expected_exposed_dsn() {
  local host="$1" dsn rest host_and_port container_port prefix path mapping host_port=""
  dsn="$("$BIN" info "$PLUGIN" "$SERVICE" --dsn)"

  rest="${dsn#*://}"
  prefix="${dsn%%://*}://"
  if [[ "$rest" == *@* ]]; then
    prefix="${dsn%%@*}@"
    rest="${rest#*@}"
  fi

  host_and_port="${rest%%/*}"
  container_port="${host_and_port##*:}"
  path=""
  [[ "$rest" == */* ]] && path="/${rest#*/}"

  for mapping in $("$BIN" info "$PLUGIN" "$SERVICE" --exposed-ports); do
    if [[ "${mapping%%->*}" == "$container_port" ]]; then
      host_port="${mapping#*->}"
      host_port="${host_port##*:}"
    fi
  done
  [[ -n "$host_port" ]] || fail "expected port $container_port to be exposed"

  echo "${prefix}${host}:${host_port}${path}"
}

@test "($DEFINITION) expose publishes the service" {
  run "$BIN" expose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  assert_ambassador "expose"
  assert_bound_on "expose" ""

  "$BIN" info "$PLUGIN" "$SERVICE" --exposed-ports >"$EXPOSED_PORTS_FILE"
  [[ -s "$EXPOSED_PORTS_FILE" ]] || fail "expected the exposed ports to be reported"
}

@test "($DEFINITION) an exposed udp port takes udp from off the host" {
  [[ "$DEFINITION" == "graphite" ]] || skip "$PLUGIN has no udp port"

  # statsd, and its admin interface, which lists the counters it has been sent.
  # Sent again on every attempt, since a datagram that arrives before socat is
  # listening is gone rather than refused
  local statsd admin metric="dokku_datastore_expose_$RANDOM" counters=""
  statsd="$(awk '{ print $1 }' "$PORT_FILE")"
  admin="$(awk '{ print $2 }' "$PORT_FILE")"
  statsd="${statsd##*:}"
  admin="${admin##*:}"

  for _ in $(seq 1 30); do
    printf '%s:1|c' "$metric" >"/dev/udp/127.0.0.1/$statsd"
    counters="$(printf 'counters\n' | nc -w 2 127.0.0.1 "$admin" 2>/dev/null || true)"
    [[ "$counters" == *"$metric"* ]] && return 0
    sleep 1
  done

  fail "expected statsd to count $metric sent over udp to port $statsd, got '$counters'"
}

@test "($DEFINITION) the exposed dsn names the expose-host and the exposed port" {
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host dsn.example.com
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --exposed-dsn
  assert_success
  assert_output "$(expected_exposed_dsn dsn.example.com)"

  # and back to what every other check expects of this service
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host
  assert_success
}

@test "($DEFINITION) the exposed dsn names the global domain without an expose-host" {
  echo "dokku.me other.me" >"$BATS_TEST_TMPDIR/VHOST"

  run --separate-stderr env DOKKU_ROOT="$BATS_TEST_TMPDIR" "$BIN" info "$PLUGIN" "$SERVICE" --exposed-dsn
  assert_success
  assert_output "$(expected_exposed_dsn dokku.me)"

  # a host without dokku sets no DOKKU_ROOT, and has no domain to name
  run --separate-stderr env -u DOKKU_ROOT "$BIN" info "$PLUGIN" "$SERVICE" --exposed-dsn
  assert_success
  assert_output ""
}

@test "($DEFINITION) an exposed service survives a stop and a start" {
  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success
  assert_no_ambassador "stop"

  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "stop and start"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --exposed-ports
  assert_success
  assert_output "$(cat "$EXPOSED_PORTS_FILE")"
}

@test "($DEFINITION) an exposed service survives a pause and a start" {
  run "$BIN" pause "$PLUGIN" "$SERVICE"
  assert_success
  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "pause and start"
}

@test "($DEFINITION) start puts back an ambassador a running service lost" {
  docker container stop "$AMBASSADOR" >/dev/null
  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "start of a running service"
}

@test "($DEFINITION) stop takes away an ambassador whose service is gone" {
  docker container rm --force "$(service_container)" >/dev/null
  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success
  assert_no_ambassador "stop of a service with no container"

  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "start after the service container was removed"
}

@test "($DEFINITION) start replaces an ambassador made with a legacy link" {
  # made the way older versions of the plugin made it. On docker 29 it restarts
  # forever, since the link no longer hands it the environment it reads the
  # service's address from, and on older versions it runs. Either way it is
  # replaced rather than kept

  # the ambassador image, read from the source rather than repeated here so a bump
  # cannot leave this making an ambassador out of an image nothing runs
  local service_id mapping mappings
  service_id="$(container_inspect "$(service_container)" '{{ .Id }}')"

  local legacy_publish=()
  read -r -a mappings <"$EXPOSED_PORTS_FILE"
  for mapping in "${mappings[@]}"; do
    legacy_publish+=("--publish=${mapping#*->}:${mapping%%->*}")
  done

  docker container rm --force "$AMBASSADOR" >/dev/null
  docker container run -d --link "$(service_container):$PLUGIN" --name "$AMBASSADOR" --restart=always \
    --label dokku=ambassador --label "dokku.ambassador=$PLUGIN" --label "dokku.ambassador.container-id=$service_id" \
    "${legacy_publish[@]}" "$DEFAULT_AMBASSADOR_IMAGE" >/dev/null

  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "start over a legacy ambassador"
}

@test "($DEFINITION) an exposed service on an internal network publishes its ports" {
  # a link puts the service on an internal network, and the ambassador used to
  # join it rather than the bridge, since it was the first network the service
  # was on that was not the bridge
  join_internal_network
  docker container rm --force "$AMBASSADOR" >/dev/null

  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "start of a service on an internal network"
}

@test "($DEFINITION) start replaces an ambassador stuck on an internal network" {
  # made the way the plugin made it before it named the network the ambassador
  # joins: on the internal network alone, so it publishes nothing, and with no
  # label saying which network it is on
  local service_id mapping mappings
  join_internal_network
  service_id="$(container_inspect "$(service_container)" '{{ .Id }}')"

  local stuck_publish=()
  read -r -a mappings <"$EXPOSED_PORTS_FILE"
  for mapping in "${mappings[@]}"; do
    stuck_publish+=("--publish=${mapping#*->}:${mapping%%->*}")
  done

  docker container rm --force "$AMBASSADOR" >/dev/null
  docker container run -d --network "$INTERNAL_NETWORK" --name "$AMBASSADOR" --restart=always \
    --label dokku=ambassador --label "dokku.ambassador=$PLUGIN" --label "dokku.ambassador.container-id=$service_id" \
    --label com.dokku.port-forward=true --label "com.dokku.port-forward.target=$service_id" \
    --label "com.dokku.port-forward.target-network=$INTERNAL_NETWORK" --label "com.dokku.port-forward.target-address=$(service_container)" \
    "${stuck_publish[@]}" "$DEFAULT_AMBASSADOR_IMAGE" >/dev/null

  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "start over an ambassador stuck on an internal network"
}

@test "($DEFINITION) an exposed service is reached by name after docker gives it another address" {
  # what a reboot does: docker starts the service again by itself, with
  # whatever address is free, and leaves the ambassador as it was
  local ambassador_before address_before address_after
  ambassador_before="$(ambassador_id)"
  address_before="$(service_address "$AMBASSADOR_NETWORK")"

  docker container stop "$(service_container)" >/dev/null
  docker container run -d --name "$SQUATTER" --network "$AMBASSADOR_NETWORK" busybox:1.37.0-uclibc sleep 300 >/dev/null
  docker container start "$(service_container)" >/dev/null
  docker container rm --force "$SQUATTER" >/dev/null

  address_after="$(service_address "$AMBASSADOR_NETWORK")"
  [[ "$address_after" != "$address_before" ]] || fail "expected the service to be given another address than $address_before"

  [[ "$(ambassador_id)" == "$ambassador_before" ]] || fail "expected nothing to replace the ambassador"
  assert_ambassador "a service with another address"
  assert_ambassador_reaches_service
}

@test "($DEFINITION) pre-restore replaces an ambassador that dials the service by address" {
  # made the way the plugin made it before the ambassador had a network of its
  # own: the same in every way but that it is on the default bridge and dials
  # the address the service has there, which a reboot leaves it dialing
  local service_bridge_address image command label host_ip host_port container_port labels=() publish=() ambassador_before
  service_bridge_address="$(service_address bridge)"
  image="$(container_inspect "$AMBASSADOR" '{{ .Config.Image }}')"
  command="$(container_inspect "$AMBASSADOR" '{{ index .Config.Cmd 0 }}')"
  command="${command//"$(service_container)"/$service_bridge_address}"

  # shellcheck disable=SC2016
  while IFS= read -r label; do
    case "${label%%=*}" in
    "" | dokku.ambassador.network | com.dokku.port-forward.target-network | com.dokku.port-forward.target-address) continue ;;
    esac
    labels+=(--label "$label")
  done < <(container_inspect "$AMBASSADOR" '{{ range $key, $value := .Config.Labels }}{{ $key }}={{ $value }}{{ "\n" }}{{ end }}')

  # shellcheck disable=SC2016
  while IFS='|' read -r host_ip host_port container_port; do
    [[ -n "$host_port" ]] || continue
    [[ "$host_ip" == *:* ]] && host_ip="[$host_ip]"
    publish+=(--publish "${host_ip:+$host_ip:}$host_port:$container_port")
  done < <(container_inspect "$AMBASSADOR" '{{ range $port, $bindings := .HostConfig.PortBindings }}{{ range $bindings }}{{ .HostIp }}|{{ .HostPort }}|{{ $port }}{{ "\n" }}{{ end }}{{ end }}')

  docker container rm --force "$AMBASSADOR" >/dev/null
  docker container run -d --name "$AMBASSADOR" --restart=always --network bridge --entrypoint sh \
    "${labels[@]}" --label dokku.ambassador.network=bridge \
    --label com.dokku.port-forward.target-network=bridge --label "com.dokku.port-forward.target-address=$service_bridge_address" \
    "${publish[@]}" "$image" -c "$command" >/dev/null
  ambassador_before="$(ambassador_id)"

  run container_inspect "$AMBASSADOR" '{{ index .Config.Labels "dokku.ambassador.network" }}'
  assert_output "bridge"
  run container_inspect "$AMBASSADOR" '{{ .State.Status }}'
  assert_output "running"

  run "$BIN" trigger-pre-restore "$PLUGIN"
  assert_success
  [[ "$(ambassador_id)" != "$ambassador_before" ]] || fail "expected pre-restore to replace the ambassador"
  assert_ambassador "pre-restore over an ambassador that dials an address"
  assert_ambassador_reaches_service
}

@test "($DEFINITION) pre-restore puts back the ambassador of a running service that is not linked" {
  docker container rm --force "$AMBASSADOR" >/dev/null

  run "$BIN" trigger-pre-restore "$PLUGIN"
  assert_success
  assert_ambassador "pre-restore of a running service with no ambassador"
}

@test "($DEFINITION) the service keeps the bridge as its way out" {
  # the network the service shares with its ambassador has a gateway, which
  # docker could otherwise route the service's own traffic through
  local gateway route
  gateway="$(container_inspect "$(service_container)" '{{ .NetworkSettings.Networks.bridge.Gateway }}')"
  route="$(docker container run --rm --network "container:$(service_container)" busybox:1.37.0-uclibc ip route | awk '$1 == "default" { print $3; exit }')"
  [[ -n "$gateway" && "$route" == "$gateway" ]] || fail "expected the default route through the bridge gateway $gateway, got '$route'"
}

@test "($DEFINITION) reexpose makes the ambassador from the ambassador-image global property" {
  local image="${DEFAULT_AMBASSADOR_IMAGE%:*}:ci-global"
  docker image tag "$DEFAULT_AMBASSADOR_IMAGE" "$image"

  run "$BIN" set --global "$PLUGIN" ambassador-image "$image"
  assert_success
  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "reexpose with an ambassador-image global property"
  run container_inspect "$AMBASSADOR" '{{ .Config.Image }}'
  assert_output "$image"

  # and back to the image the plugin pins once it is cleared
  run "$BIN" set --global "$PLUGIN" ambassador-image
  assert_success
  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "reexpose with the ambassador-image global property cleared"
  run container_inspect "$AMBASSADOR" '{{ .Config.Image }}'
  assert_output "$DEFAULT_AMBASSADOR_IMAGE"

  docker image rm "$image" >/dev/null
}

@test "($DEFINITION) PLUGIN_AMBASSADOR_IMAGE wins over the ambassador-image global property" {
  local global="${DEFAULT_AMBASSADOR_IMAGE%:*}:ci-global" variable="${DEFAULT_AMBASSADOR_IMAGE%:*}:ci-variable"
  docker image tag "$DEFAULT_AMBASSADOR_IMAGE" "$global"
  docker image tag "$DEFAULT_AMBASSADOR_IMAGE" "$variable"

  run "$BIN" set --global "$PLUGIN" ambassador-image "$global"
  assert_success
  PLUGIN_AMBASSADOR_IMAGE="$variable" run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "reexpose with PLUGIN_AMBASSADOR_IMAGE"
  run container_inspect "$AMBASSADOR" '{{ .Config.Image }}'
  assert_output "$variable"

  run "$BIN" set --global "$PLUGIN" ambassador-image
  assert_success
  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  docker image rm "$global" "$variable" >/dev/null
}

@test "($DEFINITION) --ambassador-image wins over PLUGIN_AMBASSADOR_IMAGE" {
  local variable="${DEFAULT_AMBASSADOR_IMAGE%:*}:ci-variable" flag="${DEFAULT_AMBASSADOR_IMAGE%:*}:ci-flag"
  docker image tag "$DEFAULT_AMBASSADOR_IMAGE" "$variable"
  docker image tag "$DEFAULT_AMBASSADOR_IMAGE" "$flag"

  PLUGIN_AMBASSADOR_IMAGE="$variable" run "$BIN" reexpose "$PLUGIN" "$SERVICE" --ambassador-image "$flag"
  assert_success
  assert_ambassador "reexpose with --ambassador-image"
  run container_inspect "$AMBASSADOR" '{{ .Config.Image }}'
  assert_output "$flag"

  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  docker image rm "$variable" "$flag" >/dev/null
}

@test "($DEFINITION) --ambassador-image without a tag is refused" {
  local ambassador_before
  ambassador_before="$(ambassador_id)"

  run --separate-stderr "$BIN" reexpose "$PLUGIN" "$SERVICE" --ambassador-image "${DEFAULT_AMBASSADOR_IMAGE%:*}"
  assert_failure
  assert_stderr --partial "invalid --ambassador-image flag"
  [[ "$(ambassador_id)" == "$ambassador_before" ]] || fail "expected a refused image to leave the ambassador alone"
}

@test "($DEFINITION) the ambassador restarts the way its service does" {
  # a retry count, so that what is checked is the whole policy rather than its name
  run "$BIN" set "$PLUGIN" "$SERVICE" restart-policy on-failure:3
  assert_success
  run rebuild_service
  assert_success
  assert_ambassador "a restart policy of the service's own" "on-failure:3"

  run restart_policy_of "$(service_container)"
  assert_success
  assert_output "on-failure:3"

  # and back to what every other check expects of this service
  run "$BIN" set "$PLUGIN" "$SERVICE" restart-policy
  assert_success
  run rebuild_service
  assert_success
  assert_ambassador "an unset restart policy"
}

@test "($DEFINITION) reexpose publishes on the port-bind-address without restarting the service" {
  local service_before ambassador_before ports_before
  service_before="$(service_id)"
  ambassador_before="$(ambassador_id)"
  ports_before="$(cat "$PORT_FILE")"

  # setting it changes nothing until it is applied
  run "$BIN" set "$PLUGIN" "$SERVICE" port-bind-address 127.0.0.1
  assert_success
  [[ "$(ambassador_id)" == "$ambassador_before" ]] || fail "expected set to leave the ambassador alone"

  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_output --partial "reexposed on port(s)"
  assert_ambassador "reexpose on the port-bind-address"
  assert_bound_on "reexpose on the port-bind-address" "127.0.0.1"
  [[ "$(ambassador_id)" != "$ambassador_before" ]] || fail "expected reexpose to replace the ambassador"
  [[ "$(service_id)" == "$service_before" ]] || fail "expected reexpose to leave the service container alone"
  [[ "$(cat "$PORT_FILE")" == "$ports_before" ]] || fail "expected reexpose to keep the ports the service was exposed on"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --exposed-ports
  assert_success
  assert_output --partial "->127.0.0.1:"

  # where the ports are bound is not where a client elsewhere connects
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host dsn.example.com
  assert_success
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --exposed-dsn
  assert_success
  assert_output "$(expected_exposed_dsn dsn.example.com)"
  refute_output --partial "127.0.0.1"

  # and back to every interface
  run "$BIN" set "$PLUGIN" "$SERVICE" port-bind-address
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host
  assert_success
  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "reexpose with no port-bind-address"
  assert_bound_on "reexpose with no port-bind-address" ""
  [[ "$(service_id)" == "$service_before" ]] || fail "expected reexpose to leave the service container alone"
}

@test "($DEFINITION) reexpose limits the service to the port-source-range" {
  local service_before
  service_before="$(service_id)"

  run "$BIN" set "$PLUGIN" "$SERVICE" port-source-range 192.0.2.0/24
  assert_success
  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "reexpose with a source range"
  assert_source_range "reexpose with a source range" "192.0.2.0/24"
  [[ "$(service_id)" == "$service_before" ]] || fail "expected reexpose to leave the service container alone"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --port-source-range
  assert_success
  assert_output "192.0.2.0/24"

  run "$BIN" set "$PLUGIN" "$SERVICE" port-source-range
  assert_success
  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "reexpose with no source range"
  assert_source_range "reexpose with no source range" ""
}

@test "($DEFINITION) reexpose leaves a correctly exposed service alone" {
  local service_before ambassador_before
  service_before="$(service_id)"
  ambassador_before="$(ambassador_id)"

  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "reexpose with nothing changed"
  [[ "$(ambassador_id)" == "$ambassador_before" ]] || fail "expected reexpose to keep an ambassador that already matches"
  [[ "$(service_id)" == "$service_before" ]] || fail "expected reexpose to leave the service container alone"
}

@test "($DEFINITION) reexpose replaces an ambassador that stopped publishing" {
  local ambassador_before
  ambassador_before="$(ambassador_id)"

  docker container stop "$AMBASSADOR"

  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "reexpose of a stopped ambassador"
  [[ "$(ambassador_id)" != "$ambassador_before" ]] || fail "expected reexpose to replace a stopped ambassador"
}

@test "($DEFINITION) start applies a changed expose setting to a running service" {
  local service_before
  service_before="$(service_id)"

  run "$BIN" set "$PLUGIN" "$SERVICE" port-source-range 192.0.2.0/24
  assert_success
  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "start with a changed source range"
  assert_source_range "start with a changed source range" "192.0.2.0/24"
  [[ "$(service_id)" == "$service_before" ]] || fail "expected start to leave the running service container alone"

  run "$BIN" set "$PLUGIN" "$SERVICE" port-source-range
  assert_success
  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_source_range "start with the source range unset" ""
}

@test "($DEFINITION) set --allow-restart reexposes a running service with a changed expose setting" {
  local service_before ambassador_before
  service_before="$(service_id)"

  run --separate-stderr "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" port-source-range 192.0.2.0/24
  assert_success
  refute_stderr --partial "takes effect"
  assert_ambassador "set --allow-restart with a source range"
  assert_source_range "set --allow-restart with a source range" "192.0.2.0/24"
  [[ "$(service_id)" == "$service_before" ]] || fail "expected the reexpose to leave the service container alone"

  # the same range again is no change, so the ambassador is kept
  ambassador_before="$(ambassador_id)"
  run --separate-stderr "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" port-source-range 192.0.2.0/24
  assert_success
  assert_output --partial "port-source-range is unchanged"
  [[ "$(ambassador_id)" == "$ambassador_before" ]] || fail "expected a range set again to keep the ambassador"

  run "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" port-source-range
  assert_success
  assert_ambassador "set --allow-restart with the source range unset"
  assert_source_range "set --allow-restart with the source range unset" ""
}

@test "($DEFINITION) set --allow-restart starts a stopped service with a changed expose setting" {
  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success

  # reexpose refuses a stopped service, so it is started, which reconciles
  # the ports
  run "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" port-source-range 192.0.2.0/24
  assert_success
  assert_ambassador "set --allow-restart on a stopped service"
  assert_source_range "set --allow-restart on a stopped service" "192.0.2.0/24"

  run "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" port-source-range
  assert_success
  assert_source_range "set --allow-restart with the source range unset" ""
}

@test "($DEFINITION) reexpose refuses a stopped service" {
  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success

  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_failure
  assert_output --partial "its container is not running"
  assert_no_ambassador "reexpose of a stopped service"

  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_ambassador "start after a refused reexpose"
}

@test "($DEFINITION) unexpose takes the ambassador away" {
  run "$BIN" unexpose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  assert_no_ambassador "unexpose"
  assert_ambassador_network_gone "unexpose"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --exposed-ports
  assert_success
  assert_output -- "-"

  # with a host to name, there is still no port to name it with
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host dsn.example.com
  assert_success
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --exposed-dsn
  assert_success
  assert_output ""
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host
  assert_success
}

@test "($DEFINITION) reexpose refuses a service that is not exposed" {
  run "$BIN" reexpose "$PLUGIN" "$SERVICE"
  assert_failure
  assert_output --partial "Service $SERVICE is not exposed"
  assert_no_ambassador "reexpose of a service that is not exposed"
}

@test "($DEFINITION) unexpose of a stopped service takes its ambassador network away" {
  run "$BIN" expose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  assert_ambassador "expose before a stop"

  # a stop takes the ambassador away and leaves the network it ran on
  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success
  run docker network inspect "$AMBASSADOR_NETWORK"
  assert_success

  run "$BIN" unexpose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  assert_ambassador_network_gone "unexpose of a stopped service"

  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success
  assert_no_ambassador "start of a service that is not exposed"
}

@test "($DEFINITION) expose on an address publishes on it alone" {
  # the host ports the service was first exposed on, since they are known to be free
  local local_ports=() mapping mappings
  read -r -a mappings <"$EXPOSED_PORTS_FILE"
  for mapping in "${mappings[@]}"; do
    local_ports+=("127.0.0.1:${mapping#*->}")
  done

  run "$BIN" expose "$PLUGIN" "$SERVICE" "${local_ports[@]}" "${FORCE[@]}"
  assert_success
  assert_ambassador "expose on an address"
  assert_bound_on "expose on an address" "127.0.0.1"

  run "$BIN" unexpose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  assert_no_ambassador "unexpose after an expose on an address"
}

@test "($DEFINITION) expose picks random ports on the port-bind-address" {
  run "$BIN" set "$PLUGIN" "$SERVICE" port-bind-address 127.0.0.1
  assert_success

  run "$BIN" expose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  assert_ambassador "a random expose on the port-bind-address"
  assert_bound_on "a random expose on the port-bind-address" "127.0.0.1"

  # written without the address, so a later port-bind-address moves them
  [[ "$(cat "$PORT_FILE")" != *":"* ]] || fail "expected the port file to hold bare ports, got '$(cat "$PORT_FILE")'"

  run "$BIN" unexpose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" port-bind-address
  assert_success
}

@test "($DEFINITION) expose refuses a port it cannot publish" {
  # docker publishes on an address rather than a name, so a hostname would leave
  # the service reported as exposed with nothing published
  local hostname_ports=() mapping mappings
  read -r -a mappings <"$EXPOSED_PORTS_FILE"
  for mapping in "${mappings[@]}"; do
    hostname_ports+=("localhost:${mapping#*->}")
  done

  run "$BIN" expose "$PLUGIN" "$SERVICE" "${hostname_ports[@]}" "${FORCE[@]}"
  assert_failure
  [[ ! -f "$PORT_FILE" ]] || fail "a refused expose left $PORT_FILE behind"
  assert_no_ambassador "refused expose"
}

# the position of the primary port among the definition's ports, counted from
# one, which is the fewest ports a service can be exposed on
primary_port_position() {
  awk '
    /^    ports:/ { ports = 1; next }
    ports && /^    [^ -]/ { ports = 0 }
    ports && /^[^ ]/ { ports = 0 }
    ports && /- name:/ { count++ }
    ports && /primary: true/ { print count; exit }
  ' "$DEFINITION_ROOT/docker-compose.yml"
}

@test "($DEFINITION) a service exposed on fewer ports than it has keeps them" {
  # what a service exposed before its definition gained a port holds, which is
  # how rabbitmq's services were exposed before it served tls
  local primary mapping mappings exposed=()
  read -r -a mappings <"$EXPOSED_PORTS_FILE"
  primary="$(primary_port_position)"
  [[ "$primary" -lt "${#mappings[@]}" ]] || skip "$PLUGIN has no port after its primary one to leave unexposed"

  for mapping in "${mappings[@]:0:$primary}"; do
    exposed+=("${mapping#*->}")
  done

  run "$BIN" expose "$PLUGIN" "$SERVICE" "${exposed[@]}" "${FORCE[@]}"
  assert_success
  assert_ambassador "expose on fewer ports"
  [[ "$(wc -w <"$PORT_FILE" | tr -d ' ')" == "$primary" ]] || fail "expected $primary ports in the port file, got '$(cat "$PORT_FILE")'"

  run rebuild_service
  assert_success
  assert_ambassador "a rebuild of a service exposed on fewer ports"

  run container_inspect "$AMBASSADOR" '{{ len .HostConfig.PortBindings }}'
  assert_success
  assert_output "$primary"

  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host dsn.example.com
  assert_success
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --exposed-dsn
  assert_success
  assert_output "$(expected_exposed_dsn dsn.example.com)"
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host
  assert_success

  # exposing it again publishes every port
  run "$BIN" unexpose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  run "$BIN" expose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
  assert_ambassador "expose again on every port"
  [[ "$(wc -w <"$PORT_FILE" | tr -d ' ')" == "${#mappings[@]}" ]] || fail "expected ${#mappings[@]} ports in the port file, got '$(cat "$PORT_FILE")'"

  run "$BIN" unexpose "$PLUGIN" "$SERVICE" "${FORCE[@]}"
  assert_success
}

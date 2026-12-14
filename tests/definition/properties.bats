#!/usr/bin/env bats
# Exercises the properties a service is set with, and that they reach the
# container it is rebuilt with.

load ../test_helper

setup_file() {
  datastore_setup_file
  create_service "$SERVICE"
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

# only json-file and local take a max-size, so a daemon logging any other way
# would refuse one and there is nothing to check
skip_unless_log_is_capped() {
  local daemon_driver
  daemon_driver="$(docker system info --format '{{ .LoggingDriver }}')"
  if [[ "$daemon_driver" != "json-file" && "$daemon_driver" != "local" ]]; then
    skip "the daemon logs with $daemon_driver, which takes no max-size"
  fi
}

@test "($DEFINITION) a property set on the service is read back by info" {
  # the keyserver is the property to set here: it needs no network to exist and
  # is only ever read when a backup runs, so setting it changes nothing else
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" backup-keyserver keys.example.com
  assert_success
  # read each time a backup runs, so there is nothing to warn about
  refute_stderr --partial "takes effect"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-keyserver
  assert_success
  assert_output "keys.example.com"

  # the whole report has to carry it too, since that is what a machine reads
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --format json
  assert_success
  assert_output --partial '"backup-keyserver":"keys.example.com"'

  run "$BIN" set "$PLUGIN" "$SERVICE" backup-keyserver
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-keyserver
  assert_success
  assert_output ""
}

@test "($DEFINITION) a backup storage class is set, read back and unset" {
  run "$BIN" set "$PLUGIN" "$SERVICE" backup-storage-class STANDARD_IA
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-storage-class
  assert_success
  assert_output "STANDARD_IA"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --format json
  assert_success
  assert_output --partial '"backup-storage-class":"STANDARD_IA"'

  run "$BIN" set "$PLUGIN" "$SERVICE" backup-storage-class
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-storage-class
  assert_success
  assert_output ""
}

@test "($DEFINITION) a backup storage class the aws cli would refuse is refused first" {
  local value
  # the aws cli in the backup image matches the name exactly, and refuses it
  # only once the service has already been exported
  for value in standard_ia NOT_A_CLASS "STANDARD IA"; do
    run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" backup-storage-class "$value"
    assert_failure
    assert_stderr --partial "backup-storage-class"
  done

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-storage-class
  assert_success
  assert_output ""
}

@test "($DEFINITION) a backup object name and timestamp are set, read back and unset" {
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-timestamp
  assert_success
  assert_output "true"

  run "$BIN" set "$PLUGIN" "$SERVICE" backup-object-name db/latest
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" backup-timestamp false
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-object-name
  assert_success
  assert_output "db/latest"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --format json
  assert_success
  assert_output --partial '"backup-object-name":"db/latest"'
  assert_output --partial '"backup-timestamp":"false"'

  run "$BIN" set "$PLUGIN" "$SERVICE" backup-object-name
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" backup-timestamp
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-object-name
  assert_success
  assert_output ""

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-timestamp
  assert_success
  assert_output "true"
}

@test "($DEFINITION) a backup object name or timestamp the key cannot hold is refused" {
  local value
  for value in /latest latest/ db//latest db/../latest "db latest"; do
    run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" backup-object-name "$value"
    assert_failure
    assert_stderr --partial "backup-object-name"
  done

  for value in no 0 FALSE; do
    run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" backup-timestamp "$value"
    assert_failure
    assert_stderr --partial "backup-timestamp"
  done

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-object-name
  assert_success
  assert_output ""

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --backup-timestamp
  assert_success
  assert_output "true"
}

@test "($DEFINITION) the container log is bounded" {
  # the bug this closes: a container was made with nothing to say how large its log
  # was allowed to get, and on the default driver it grew until the host ran out of
  # room
  skip_unless_log_is_capped

  # no dokku is installed, so there is no global to inherit and the built-in
  # default is what a service lands on
  run container_inspect "$(service_container)" '{{ index .HostConfig.LogConfig.Config "max-size" }}'
  assert_success
  assert_output "10m"
}

@test "($DEFINITION) a log setting reaches the container it is rebuilt with" {
  skip_unless_log_is_capped

  run "$BIN" set "$PLUGIN" "$SERVICE" log-opt max-size=15m,max-file=3
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --log-opt
  assert_success
  assert_output "max-size=15m,max-file=3"

  run rebuild_service
  assert_success

  run container_inspect "$(service_container)" '{{ .HostConfig.LogConfig.Config }}'
  assert_success
  assert_output --partial "max-size:15m"
  assert_output --partial "max-file:3"

  # and back to what every other check expects of this service. Left for the
  # next rebuild to reach the container, since nothing looks at it before then
  run "$BIN" set "$PLUGIN" "$SERVICE" log-opt
  assert_success
}

@test "($DEFINITION) unlimited is how a service opts out" {
  # what is asserted is that the plugin stops asking for a cap, not that the
  # container ends up with none: a daemon configured with log-opts of its own
  # still applies them, which is docker's business rather than this plugin's
  skip_unless_log_is_capped

  # a cap only this plugin would ask for, so that finding it gone means the
  # plugin stopped asking rather than that the daemon never had one. The cap is
  # only set, not built into a container, since what the next build is given is
  # read from the setting alone
  run "$BIN" set "$PLUGIN" "$SERVICE" log-opt max-size=15m
  assert_success

  run "$BIN" set "$PLUGIN" "$SERVICE" log-opt max-size=unlimited
  assert_success
  run rebuild_service
  assert_success

  run container_inspect "$(service_container)" '{{ .HostConfig.LogConfig.Config }}'
  assert_success
  refute_output --partial "max-size:15m"

  # and back to what every other check expects of this service. Left for the
  # next rebuild to reach the container, since nothing looks at it before then
  run "$BIN" set "$PLUGIN" "$SERVICE" log-opt
  assert_success
}

@test "($DEFINITION) a log option docker would refuse is refused first" {
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" log-opt max-size=20
  assert_failure
  assert_stderr --partial "max-size"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --log-opt
  assert_success
  assert_output ""
}

@test "($DEFINITION) a restart policy reaches the container it is rebuilt with" {
  run container_inspect "$(service_container)" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "always"

  run "$BIN" set "$PLUGIN" "$SERVICE" restart-policy unless-stopped
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --restart-policy
  assert_success
  assert_output "unless-stopped"

  # nothing reaches the running container: like a log setting, it is read when a
  # container is made
  run container_inspect "$(service_container)" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "always"

  run rebuild_service
  assert_success

  run container_inspect "$(service_container)" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "unless-stopped"

  # and back to what every other check expects of this service
  run "$BIN" set "$PLUGIN" "$SERVICE" restart-policy
  assert_success
  run rebuild_service
  assert_success

  run container_inspect "$(service_container)" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "always"
}

@test "($DEFINITION) a restart policy docker would refuse is refused first" {
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" restart-policy on-failure:abc
  assert_failure
  assert_stderr --partial "restart-policy"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --restart-policy
  assert_success
  assert_output ""
}

@test "($DEFINITION) a label reaches the container it is rebuilt with" {
  run label_of "$(service_container)" com.example.team
  assert_success
  assert_output ""

  # a value holding commas and spaces is the label's own
  run --separate-stderr "$BIN" label "$PLUGIN" "$SERVICE" com.example.team=data "com.example.rule=Host(\`a\`) && Path(\`/b,c\`)"
  assert_success
  assert_output --partial "Set 2 label(s) on $SERVICE"
  assert_output --partial "next time one is built"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --labels
  assert_success
  # shellcheck disable=SC2016
  assert_output '{"com.example.rule":"Host(`a`) && Path(`/b,c`)","com.example.team":"data"}'

  # docker cannot label a container it has already made, so nothing reaches the
  # running one
  run label_of "$(service_container)" com.example.team
  assert_success
  assert_output ""

  run rebuild_service
  assert_success

  run label_of "$(service_container)" com.example.team
  assert_success
  assert_output "data"

  run label_of "$(service_container)" com.example.rule
  assert_success
  # shellcheck disable=SC2016
  assert_output 'Host(`a`) && Path(`/b,c`)'

  # labelling a key again replaces its value
  run "$BIN" label "$PLUGIN" "$SERVICE" com.example.team=ops
  assert_success

  run --separate-stderr "$BIN" unlabel "$PLUGIN" "$SERVICE" com.example.rule
  assert_success
  assert_output --partial "Removed 1 label(s) from $SERVICE"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --labels
  assert_success
  assert_output '{"com.example.team":"ops"}'

  run rebuild_service
  assert_success

  run label_of "$(service_container)" com.example.team
  assert_success
  assert_output "ops"

  run label_of "$(service_container)" com.example.rule
  assert_success
  assert_output ""

  # and back to what every other check expects of this service
  run "$BIN" unlabel --all "$PLUGIN" "$SERVICE"
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --labels
  assert_success
  assert_output ""

  run rebuild_service
  assert_success

  run label_of "$(service_container)" com.example.team
  assert_success
  assert_output ""

  # with nothing left to remove, --all is still not an error
  run "$BIN" unlabel --all "$PLUGIN" "$SERVICE"
  assert_success
}

@test "($DEFINITION) a label dokku keeps is refused first" {
  local spec
  for spec in dokku.service=other com.dokku.app-name=lollipop dokku=app; do
    run --separate-stderr "$BIN" label "$PLUGIN" "$SERVICE" "$spec"
    assert_failure
    assert_stderr --partial "reserved for dokku"
  done

  run --separate-stderr "$BIN" label "$PLUGIN" "$SERVICE" com.example.team
  assert_failure
  assert_stderr --partial "<key>=<value>"

  run --separate-stderr "$BIN" unlabel "$PLUGIN" "$SERVICE" com.example.team
  assert_failure
  assert_stderr --partial "does not exist"

  # labels have commands of their own, which set names
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" labels com.example.team=data
  assert_failure
  assert_stderr --partial "label and unlabel"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --labels
  assert_success
  assert_output ""

  run label_of "$(service_container)" dokku.service
  assert_success
  assert_output "$PLUGIN"
}

@test "($DEFINITION) --allow-restart rebuilds the container when a container setting changes" {
  local service_before

  run --separate-stderr "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" restart-policy unless-stopped
  assert_success
  # done rather than asked for
  refute_stderr --partial "takes effect"

  # the container it was rebuilt with, without a stop and a start of its own
  run container_inspect "$(service_container)" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "unless-stopped"

  # the same value again is no change, so nothing is restarted
  service_before="$(service_id)"
  run --separate-stderr "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" restart-policy unless-stopped
  assert_success
  assert_output --partial "restart-policy is unchanged"
  # still pointed at, since a value set without the flag may not have reached
  # the container
  assert_stderr --partial "restart-policy takes effect"
  [[ "$(service_id)" == "$service_before" ]] || fail "expected a value set again to leave the container alone"

  # and back to what every other check expects of this service
  run "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" restart-policy
  assert_success

  run container_inspect "$(service_container)" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "always"
}

@test "($DEFINITION) --allow-restart starts a stopped service with a changed container setting" {
  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success

  run "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" restart-policy unless-stopped
  assert_success

  run container_inspect "$(service_container)" '{{ .State.Status }}:{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "running:unless-stopped"

  # and back to what every other check expects of this service
  run "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" restart-policy
  assert_success

  run container_inspect "$(service_container)" '{{ .HostConfig.RestartPolicy.Name }}'
  assert_success
  assert_output "always"
}

@test "($DEFINITION) --allow-restart leaves the service alone for a setting read each time it is used" {
  local service_before
  service_before="$(service_id)"

  run --separate-stderr "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" wait-timeout 90
  assert_success
  refute_output --partial "Stopping and starting"
  [[ "$(service_id)" == "$service_before" ]] || fail "expected a wait timeout to leave the container alone"

  # and back to what every other check expects of this service
  run "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" wait-timeout
  assert_success
  [[ "$(service_id)" == "$service_before" ]] || fail "expected a cleared wait timeout to leave the container alone"
}

@test "($DEFINITION) a wait timeout reaches the readiness probe" {
  run "$BIN" set "$PLUGIN" "$SERVICE" wait-timeout 90
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --wait-timeout
  assert_success
  assert_output "90"

  # read when the probe runs rather than when a container is made, so a restart
  # is enough for it to take
  run "$BIN" restart "$PLUGIN" "$SERVICE"
  assert_success
  assert_output --partial "to be ready (timeout: 90s)"

  # and back to what every other check expects of this service
  run "$BIN" set "$PLUGIN" "$SERVICE" wait-timeout
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --wait-timeout
  assert_success
  assert_output ""
}

@test "($DEFINITION) a wait timeout the probe cannot use is refused first" {
  local value
  for value in abc 0; do
    run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" wait-timeout "$value"
    assert_failure
    assert_stderr --partial "wait-timeout"
  done

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --wait-timeout
  assert_success
  assert_output ""
}

@test "($DEFINITION) a global wait timeout reaches the readiness probe of every service" {
  run "$BIN" set --global "$PLUGIN" wait-timeout 75
  assert_success
  assert_output --partial "Setting global wait-timeout to 75"

  run "$BIN" restart "$PLUGIN" "$SERVICE"
  assert_success
  assert_output --partial "to be ready (timeout: 75s)"

  # what the service reports is what it set for itself, which is nothing
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --wait-timeout
  assert_success
  assert_output ""

  # the service's own setting is used over the global one
  run "$BIN" set "$PLUGIN" "$SERVICE" wait-timeout 90
  assert_success

  run "$BIN" restart "$PLUGIN" "$SERVICE"
  assert_success
  assert_output --partial "to be ready (timeout: 90s)"

  # and back to what every other check expects of this service
  run "$BIN" set "$PLUGIN" "$SERVICE" wait-timeout
  assert_success

  run "$BIN" set --global "$PLUGIN" wait-timeout
  assert_success
  assert_output --partial "Unsetting global wait-timeout"
}

@test "($DEFINITION) a global property set does not take is refused first" {
  run --separate-stderr "$BIN" set --global "$PLUGIN" memory 512
  assert_failure
  assert_stderr --partial "Invalid global key specified, valid keys include: disable-pull, wait-timeout, ambassador-image"

  local value
  for value in abc 0; do
    run --separate-stderr "$BIN" set --global "$PLUGIN" wait-timeout "$value"
    assert_failure
    assert_stderr --partial "wait-timeout"
  done

  run --separate-stderr "$BIN" set --global "$PLUGIN" disable-pull yes
  assert_failure
  assert_stderr --partial "must be true or false"

  # an ambassador image that floats, which the images the plugin runs never do
  run --separate-stderr "$BIN" set --global "$PLUGIN" ambassador-image dokku/ambassador
  assert_failure
  assert_stderr --partial "must name a tag or a digest"

  # each of these applies to one service, and --global names none
  local flag
  for flag in --allow-restart --no-restart "--id=nightly"; do
    run --separate-stderr "$BIN" set --global "$flag" "$PLUGIN" wait-timeout 75
    assert_failure
    assert_stderr --partial "--global cannot be combined"
  done
}

@test "($DEFINITION) the container settings create writes reach the container it is rebuilt with" {
  # generous, since an image that sizes itself by its limit still has to start
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" memory 4096
  assert_success
  # read when a container is made, so set says what it takes
  assert_stderr --partial "memory takes effect the next time the container is built"
  assert_stderr --partial "$PLUGIN:stop $SERVICE"

  run "$BIN" set "$PLUGIN" "$SERVICE" shm-size 256m
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" custom-env "DOKKU_DATASTORE_TEST=set;DOKKU_DATASTORE_OTHER=too"
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --memory
  assert_success
  assert_output "4096"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --custom-env
  assert_success
  assert_output "DOKKU_DATASTORE_TEST=set;DOKKU_DATASTORE_OTHER=too"

  # nothing reaches the running container
  run container_inspect "$(service_container)" '{{ .HostConfig.Memory }}'
  assert_success
  assert_output "0"

  run rebuild_service
  assert_success

  run container_inspect "$(service_container)" '{{ .HostConfig.Memory }}'
  assert_success
  assert_output "4294967296"

  run container_inspect "$(service_container)" '{{ .HostConfig.ShmSize }}'
  assert_success
  assert_output "268435456"

  run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}'
  assert_success
  assert_line "DOKKU_DATASTORE_TEST=set"
  assert_line "DOKKU_DATASTORE_OTHER=too"

  # and back to what every other check expects of this service
  run "$BIN" set "$PLUGIN" "$SERVICE" memory
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" shm-size
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" custom-env
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --memory
  assert_success
  assert_output "0"

  run rebuild_service
  assert_success

  run container_inspect "$(service_container)" '{{ .HostConfig.Memory }}'
  assert_success
  assert_output "0"
}

@test "($DEFINITION) the service memory reaches the container it is rebuilt with" {
  declares_service_memory || skip "$DEFINITION has no service memory"

  local before
  before="$("$BIN" info "$PLUGIN" "$SERVICE" --service-memory)"

  # what elasticsearch is held to without a limit, so the heap is one it is
  # known to start in
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" service-memory 512
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --service-memory
  assert_success
  assert_output "512"

  run rebuild_service
  assert_success

  case "$PLUGIN" in
  memcached)
    run container_inspect "$(service_container)" '{{ join .Config.Cmd " " }}'
    assert_success
    assert_output --partial -- "-m 512"
    ;;
  redis | valkey)
    run container_inspect "$(service_container)" '{{ join .Config.Cmd " " }}'
    assert_success
    assert_output --partial -- "--maxmemory 512mb"
    ;;
  elasticsearch)
    run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}'
    assert_success
    assert_line "ES_JAVA_OPTS=-Xms512m -Xmx512m"
    ;;
  opensearch)
    run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}'
    assert_success
    assert_line "OPENSEARCH_JAVA_OPTS=-Xms512m -Xmx512m"
    ;;
  kafka)
    run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}'
    assert_success
    assert_line "KAFKA_HEAP_OPTS=-Xms512m -Xmx512m"
    ;;
  # the start script makes the heap from it, which reaches the broker's jvm last
  # so that it wins over the instance's own profile
  artemis)
    run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}'
    assert_success
    assert_line "DOKKU_ARTEMIS_SERVICE_MEMORY=512"
    run docker container exec "$(service_container)" sh -c 'tr "\0" " " </proc/1/cmdline'
    assert_success
    assert_output --partial -- "-Xms512m -Xmx512m"
    ;;
  # the start script hands it to cassandra's own scripts, which make the heap
  # from it
  cassandra)
    run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}'
    assert_success
    assert_line "DOKKU_CASSANDRA_SERVICE_MEMORY=512"
    run docker container exec "$(service_container)" sh -c 'tr "\0" " " </proc/1/cmdline'
    assert_success
    assert_output --partial -- "-Xms512M -Xmx512M"
    ;;
  neo4j)
    run container_inspect "$(service_container)" '{{ range .Config.Env }}{{ println . }}{{ end }}'
    assert_success
    assert_line "NEO4J_server_memory_heap_initial__size=512m"
    assert_line "NEO4J_server_memory_heap_max__size=512m"
    ;;
  # written to the vernemq.conf made with the container, which vernemq
  # generates the config leveldb is started with from
  vernemq)
    run grep -x "leveldb.maximum_memory = 512MB" "$(service_root)/config/vernemq.conf"
    assert_success
    run docker container exec "$(service_container)" sh -c 'cat "$(ls -t /vernemq/data/generated.configs/app.*.config | head -n 1)"'
    assert_success
    assert_output --partial "{total_leveldb_mem,536870912}"
    ;;
  *)
    fail "nothing says where $PLUGIN's service memory reaches its container"
    ;;
  esac

  # and back to what every other check expects of this service. Left for the
  # next rebuild to reach the container, since nothing looks at it before then
  run "$BIN" set "$PLUGIN" "$SERVICE" service-memory "$before"
  assert_success
}

@test "($DEFINITION) a service memory reaches a running redis or valkey without a rebuild" {
  [[ "$PLUGIN" == redis || "$PLUGIN" == valkey ]] || skip "only redis and valkey are told a service memory while they run"

  local id
  id="$(service_id)"

  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" service-memory 256
  assert_success
  refute_stderr --partial "takes effect the next time the container is built"

  run running_maxmemory
  assert_success
  assert_output "$((256 * 1024 * 1024))"

  # told rather than rebuilt
  run service_id
  assert_success
  assert_output "$id"

  # cleared, it goes back to what the config file says, which is nothing
  run "$BIN" set "$PLUGIN" "$SERVICE" service-memory
  assert_success

  run running_maxmemory
  assert_success
  assert_output "0"

  # a stopped service has nothing to tell, and takes the value when it starts
  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" service-memory 128
  assert_success
  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success

  run running_maxmemory
  assert_success
  assert_output "$((128 * 1024 * 1024))"

  # and back to what every other check expects of this service. Left for the
  # next rebuild to reach the container, since nothing looks at it before then
  run "$BIN" set "$PLUGIN" "$SERVICE" service-memory
  assert_success
}

@test "($DEFINITION) a service memory the definition cannot take is refused by set" {
  declares_service_memory && skip "$DEFINITION has a service memory"

  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" service-memory 256
  assert_failure
  assert_stderr --partial -- "--service-memory"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --service-memory
  assert_success
  assert_output ""
}

@test "($DEFINITION) the config options are set, read back and unset" {
  # not rebuilt with, since what the process accepts is the datastore's own. The
  # value follows -- so that set does not read it as a flag of its own
  run "$BIN" set "$PLUGIN" "$SERVICE" config-options -- "--some-option value"
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --config-options
  assert_success
  assert_output "--some-option value"

  run "$BIN" set "$PLUGIN" "$SERVICE" config-options
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --config-options
  assert_success
  assert_output ""
}

@test "($DEFINITION) a container setting docker would refuse is refused first" {
  local value
  for value in 512m -1; do
    run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" memory -- "$value"
    assert_failure
    assert_stderr --partial "invalid memory value"
  done

  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" shm-size lots
  assert_failure
  assert_stderr --partial "invalid shm-size value"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --shm-size
  assert_success
  assert_output ""
}

@test "($DEFINITION) a setting another command owns is refused with its name" {
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" image-version 1.0
  assert_failure
  assert_stderr --partial "image-version cannot be changed with set"
  assert_stderr --partial "upgrade"
}

@test "($DEFINITION) the expose settings are set, read back and unset" {
  run "$BIN" set "$PLUGIN" "$SERVICE" port-bind-address 10.0.0.5
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" port-source-range 203.0.113.7
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host db.example.com
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --port-bind-address
  assert_success
  assert_output "10.0.0.5"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --expose-host
  assert_success
  assert_output "db.example.com"

  # and in the full report, as the value that was set
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE"
  assert_success
  assert_output --regexp "Expose host: +db\.example\.com"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --port-source-range
  assert_success
  assert_output "203.0.113.7"

  # and back to what every other check expects of this service
  run "$BIN" set "$PLUGIN" "$SERVICE" port-bind-address
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" port-source-range
  assert_success
  run "$BIN" set "$PLUGIN" "$SERVICE" expose-host
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --port-bind-address
  assert_success
  assert_output ""

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --port-source-range
  assert_success
  assert_output ""

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --expose-host
  assert_success
  assert_output ""
}

@test "($DEFINITION) --allow-restart leaves a service that is not exposed alone for an expose setting" {
  local service_before
  service_before="$(service_id)"

  run --separate-stderr "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" port-bind-address 10.0.0.5
  assert_success
  assert_output --partial "is not exposed, so port-bind-address takes effect the next time it is exposed"
  [[ "$(service_id)" == "$service_before" ]] || fail "expected a service that is not exposed to be left alone"

  # and back to what every other check expects of this service
  run "$BIN" set --allow-restart "$PLUGIN" "$SERVICE" port-bind-address
  assert_success
}

@test "($DEFINITION) the expose mode is set, read back and unset" {
  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --expose-mode
  assert_success
  assert_output "ambassador"

  run "$BIN" set "$PLUGIN" "$SERVICE" expose-mode direct
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --expose-mode
  assert_success
  assert_output "direct"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE"
  assert_success
  assert_output --regexp "Expose mode: +direct"

  # docker has no way to hold a port it publishes to a range of clients
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" port-source-range 203.0.113.7
  assert_failure
  assert_stderr --partial "cannot be enforced"

  run "$BIN" set "$PLUGIN" "$SERVICE" expose-mode
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --expose-mode
  assert_success
  assert_output "ambassador"

  # and the other way round
  run "$BIN" set "$PLUGIN" "$SERVICE" port-source-range 203.0.113.7
  assert_success
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" expose-mode direct
  assert_failure
  assert_stderr --partial "cannot be enforced"
  run "$BIN" set "$PLUGIN" "$SERVICE" port-source-range
  assert_success
}

@test "($DEFINITION) an expose mode that is not one is refused" {
  run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" expose-mode host
  assert_failure
  assert_stderr --partial "expose-mode"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --expose-mode
  assert_success
  assert_output "ambassador"
}

@test "($DEFINITION) an expose setting docker or socat would refuse is refused first" {
  local value
  # docker publishes on an address, not a name, and without a port's brackets
  for value in localhost "[::1]" 10.0.0.5:6379; do
    run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" port-bind-address "$value"
    assert_failure
    assert_stderr --partial "port-bind-address"
  done

  # socat honors a single range for each port it listens on
  for value in 10.0.0.0/33 "10.0.0.0/8,192.168.0.0/16" example.com; do
    run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" port-source-range "$value"
    assert_failure
    assert_stderr --partial "port-source-range"
  done

  # the port comes from the exposed ports, so the host is a host alone
  for value in db.example.com:5432 "postgres://db.example.com" bad_host "[::1]"; do
    run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" expose-host "$value"
    assert_failure
    assert_stderr --partial "expose-host"
  done

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --expose-host
  assert_success
  assert_output ""

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --port-bind-address
  assert_success
  assert_output ""

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --port-source-range
  assert_success
  assert_output ""
}

@test "($DEFINITION) a mount reaches the container it is rebuilt with" {
  local source target="/opt/dokku-mount"
  source="$(mount_source properties)"

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:$target:ro"
  assert_success
  assert_output --partial "mounted at $target"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --mounts
  assert_success
  assert_output "$source:$target:ro"

  # nothing reaches the running container: like a restart policy, it is read
  # when a container is made
  run mount_of "$(service_container)" "$target"
  assert_success
  assert_output ""

  run rebuild_service
  assert_success

  run mount_of "$(service_container)" "$target"
  assert_success
  assert_output "$source:false"

  # the same mount again rewrites its options rather than being refused
  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:$target"
  assert_success
  assert_output --partial "updated"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --mounts
  assert_success
  assert_output "$source:$target"

  # and it goes away the same way it arrived
  run --separate-stderr "$BIN" unmount "$PLUGIN" "$SERVICE" "$source:$target"
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --mounts
  assert_success
  assert_output ""

  run rebuild_service
  assert_success

  run mount_of "$(service_container)" "$target"
  assert_success
  assert_output ""
}

@test "($DEFINITION) mount --replace swaps every mount and unmount --all removes them" {
  local first second
  first="$(mount_source first)"
  second="$(mount_source second)"

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$first:/opt/first"
  assert_success

  run --separate-stderr "$BIN" mount --replace "$PLUGIN" "$SERVICE" "$second:/opt/second:ro" "$first:/opt/other"
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --mounts
  assert_success
  assert_output "$second:/opt/second:ro $first:/opt/other"

  # an empty replacement is refused rather than read as removing everything
  run --separate-stderr "$BIN" mount --replace "$PLUGIN" "$SERVICE"
  assert_failure
  assert_stderr --partial "unmount --all"

  run --separate-stderr "$BIN" unmount --all "$PLUGIN" "$SERVICE"
  assert_success

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --mounts
  assert_success
  assert_output ""

  # nothing left to remove is not an error
  run --separate-stderr "$BIN" unmount --all "$PLUGIN" "$SERVICE"
  assert_success
}

@test "($DEFINITION) a mount docker would refuse or mishandle is refused first" {
  local source data_target
  source="$(mount_source refused)"

  # the directory docker would create, empty and owned by root, if asked to
  # mount one that is not there
  if [[ "$DOKKU_LIB_HOST_ROOT" == "$DOKKU_LIB_ROOT" ]]; then
    run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source/missing:/opt/missing"
    assert_failure
    assert_stderr --partial "does not exist"
  fi

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:opt/relative"
  assert_failure
  assert_stderr --partial "must be absolute"

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:/opt/noexec:noexec"
  assert_failure
  assert_stderr --partial "noexec"

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:/opt/twice:ro" --volume-readonly
  assert_failure
  assert_stderr --partial -- "--volume-readonly"

  # a directory the definition already mounts is one docker would refuse to
  # mount a second thing at. Found from the running container, since each
  # definition keeps its data somewhere else
  data_target="$(container_inspect "$(service_container)" "{{ range .Mounts }}{{ if eq .Source \"$(service_root)/data\" }}{{ .Destination }}{{ end }}{{ end }}")"
  if [[ -n "$data_target" ]]; then
    run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:$data_target"
    assert_failure
    assert_stderr --partial "already mounted by the"
  fi

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --mounts
  assert_success
  assert_output ""
}

@test "($DEFINITION) a host path is mounted from its subpath" {
  local source target="/opt/dokku-subpath"
  source="$(mount_source subpath)"
  mkdir -p "$source/inner"

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:$target:volume-subpath=inner"
  assert_success

  run rebuild_service
  assert_success

  run mount_of "$(service_container)" "$target"
  assert_success
  assert_output "$source/inner:true"

  # a subpath that is not there is one docker would create, empty and owned by
  # root, so it is refused the way a missing host path is
  if [[ "$DOKKU_LIB_HOST_ROOT" == "$DOKKU_LIB_ROOT" ]]; then
    run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:/opt/dokku-missing:volume-subpath=missing"
    assert_failure
    assert_stderr --partial "$source/missing does not exist"
  fi

  # left for the next rebuild to take away, since the mounts the next check
  # makes are at other targets
  run --separate-stderr "$BIN" unmount --all "$PLUGIN" "$SERVICE"
  assert_success
}

@test "($DEFINITION) a docker volume is mounted from its subpath" {
  local api volume="dokku-datastore-$SERVICE-subpath" target="/opt/dokku-volume-subpath"
  api="$(docker version --format '{{ .Server.APIVersion }}')"
  if [[ "$(printf '%s\n' "1.45" "$api" | sort -V | head -n 1)" != "1.45" ]]; then
    skip "the daemon speaks api $api, older than the 1.45 a volume subpath needs"
  fi

  # docker requires the subpath to exist inside the volume already
  docker volume create "$volume" >/dev/null
  docker container run --rm --volume "$volume:/volume" busybox:1.37.0-uclibc mkdir -p /volume/inner

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$volume:$target:volume-subpath=inner"
  assert_success

  run rebuild_service
  assert_success

  run container_inspect "$(service_container)" "{{ range .HostConfig.Mounts }}{{ if eq .Target \"$target\" }}{{ .Source }}:{{ .VolumeOptions.Subpath }}{{ end }}{{ end }}"
  assert_success
  assert_output "$volume:inner"

  # a bind mount's options mean nothing to a volume, and are refused rather
  # than handed to a --mount that would not take them
  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$volume:/opt/dokku-relabelled:volume-subpath=inner,z"
  assert_failure
  assert_stderr --partial "only takes nocopy"

  run --separate-stderr "$BIN" unmount --all "$PLUGIN" "$SERVICE"
  assert_success

  run rebuild_service
  assert_success

  docker volume rm "$volume" >/dev/null
}

@test "($DEFINITION) a mounted directory inside the service is chowned before the container is made" {
  [[ "$DOKKU_LIB_HOST_ROOT" == "$DOKKU_LIB_ROOT" ]] || skip "dockerd sees another host root, so the owner is not readable from here"

  local directory target="/opt/dokku-chown"
  directory="$(service_root)/chowned"
  mkdir -p "$directory"

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$directory:$target:volume-chown=4321"
  assert_success

  run rebuild_service
  assert_success

  run stat -c %u "$directory"
  assert_success
  assert_output "4321"

  run --separate-stderr "$BIN" unmount --all "$PLUGIN" "$SERVICE"
  assert_success

  run rebuild_service
  assert_success
}

@test "($DEFINITION) a chown outside the service is refused" {
  local source
  source="$(mount_source chown)"

  # anything outside the service's own directory belongs to somebody else
  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "$source:/opt/dokku-chown:volume-chown=heroku"
  assert_failure
  assert_stderr --partial "only supported on a host path inside"

  run --separate-stderr "$BIN" mount "$PLUGIN" "$SERVICE" "some-volume:/opt/dokku-chown:volume-chown=heroku"
  assert_failure
  assert_stderr --partial "not supported on docker volume"

  run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" --mounts
  assert_success
  assert_output ""
}

@test "($DEFINITION) the export and import arguments are set, read back and unset" {
  local key verb
  for verb in export import; do
    key="$verb-args"

    # refused for a definition whose tools would ignore them, and nothing kept
    if [[ -z "$(extra_arg "$verb")" ]]; then
      run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" "$key" -- --anything
      assert_failure
      assert_stderr --partial "does not take extra arguments"
    else
      # the value follows -- so that set does not read it as a flag of its own
      run "$BIN" set "$PLUGIN" "$SERVICE" "$key" -- "$(extra_arg "$verb") --where=\"id > 1\""
      assert_success

      run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" "--$key"
      assert_success
      assert_output "$(extra_arg "$verb") --where=\"id > 1\""

      # a value that does not split into arguments is refused before it is kept
      run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" "$key" -- "--where=\"id > 1"
      assert_failure
      assert_stderr --partial "invalid $key value"

      run --separate-stderr "$BIN" set "$PLUGIN" "$SERVICE" "$key" -- "--where=\$ID"
      assert_failure
      assert_stderr --partial "invalid $key value"
    fi

    # clearing is always allowed
    run "$BIN" set "$PLUGIN" "$SERVICE" "$key"
    assert_success

    run --separate-stderr "$BIN" info "$PLUGIN" "$SERVICE" "--$key"
    assert_success
    assert_output ""
  done
}

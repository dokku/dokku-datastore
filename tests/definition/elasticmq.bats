#!/usr/bin/env bats
# What elasticmq has that no other datastore does: no credentials at all, queue
# urls made from the host a request was sent to, an h2 database that keeps the
# queues across a restart, and a dump that is a tar of that database made with
# the service down.

load ../test_helper

setup_file() {
  datastore_setup_file
  if [[ "$PLUGIN" == "elasticmq" ]]; then
    create_service "$SERVICE"
  fi
}

teardown_file() {
  datastore_teardown_file "$SERVICE"
}

setup() {
  [[ "$PLUGIN" == "elasticmq" ]] || skip "$DEFINITION is not elasticmq"
}

# an sqs request made inside the service, whose image ships busybox wget, with
# any further arguments given to wget. It waits for the server first, since
# the port answers before the queues are loaded
sqs() {
  local query="$1"
  shift
  local _
  for _ in $(seq 1 60); do
    docker container exec "$(service_container)" wget -q -O /dev/null "http://127.0.0.1:9324/?Action=ListQueues" 2>/dev/null && break
    sleep 1
  done
  docker container exec "$(service_container)" wget -q -O - "$@" "http://127.0.0.1:9324/?$query"
}

queue_url() {
  echo "http://127.0.0.1:9324/000000000000/$1"
}

# the server answers a moment before it has restored its queues from its
# database, so a read straight after a start waits for the queue to be back
wait_for_queue() {
  local _
  for _ in $(seq 1 30); do
    sqs "Action=GetQueueUrl&QueueName=$1" >/dev/null 2>&1 && return 0
    sleep 1
  done
  return 1
}

# the body of the message a queue holds, received with no visibility timeout so
# that it is left for the next read
message_in() {
  wait_for_queue "$1" || return 1
  sqs "Action=ReceiveMessage&QueueUrl=$(queue_url "$1")&VisibilityTimeout=0" | sed -n 's/.*<Body>\(.*\)<\/Body>.*/\1/p'
}

visibility_timeout_of() {
  wait_for_queue "$1" || return 1
  sqs "Action=GetQueueAttributes&QueueUrl=$(queue_url "$1")&AttributeName.1=VisibilityTimeout" |
    sed -n '/<Name>VisibilityTimeout<\/Name>/{n;s/.*<Value>\(.*\)<\/Value>.*/\1/p;}'
}

import_dump() {
  "$BIN" import "$PLUGIN" "$SERVICE" <"$1"
}

# what the scripts leave in the data volume, which is nothing once a command is
# done with it
work_left() {
  find "$(service_root)/data" -mindepth 1 -maxdepth 1 -name '.dokku-elasticmq-*' -print
}

@test "($DEFINITION) a linked app is handed a url with no credentials" {
  run cat "$(service_root)/PASSWORD"
  assert_failure

  run "$BIN" info "$PLUGIN" "$SERVICE" --dsn
  assert_success
  assert_output "http://dokku-elasticmq-$SERVICE:9324"
}

@test "($DEFINITION) a queue url names the host the request was sent to" {
  run sqs "Action=CreateQueue&QueueName=hosted" --header "Host: dokku-elasticmq-$SERVICE:9324"
  assert_success
  assert_output --partial "<QueueUrl>http://dokku-elasticmq-$SERVICE:9324/000000000000/hosted</QueueUrl>"
}

@test "($DEFINITION) the credentials a request is signed with are never checked" {
  run sqs "Action=ListQueues" --header "Authorization: AWS4-HMAC-SHA256 Credential=not-a-key/20260101/elasticmq/sqs/aws4_request, SignedHeaders=host, Signature=0"
  assert_success
  assert_output --partial "<ListQueuesResponse"
}

@test "($DEFINITION) queues and their messages outlive a restart" {
  sqs "Action=CreateQueue&QueueName=kept&Attribute.1.Name=VisibilityTimeout&Attribute.1.Value=42" >/dev/null
  sqs "Action=SendMessage&QueueUrl=$(queue_url kept)&MessageBody=held" >/dev/null

  run "$BIN" stop "$PLUGIN" "$SERVICE"
  assert_success
  run "$BIN" start "$PLUGIN" "$SERVICE"
  assert_success

  run message_in kept
  assert_output "held"
  run visibility_timeout_of kept
  assert_output "42"
}

@test "($DEFINITION) an export carries every queue with its messages and attributes" {
  local dump="$BATS_TEST_TMPDIR/dump"
  sqs "Action=CreateQueue&QueueName=paintings&Attribute.1.Name=VisibilityTimeout&Attribute.1.Value=17" >/dev/null
  sqs "Action=SendMessage&QueueUrl=$(queue_url paintings)&MessageBody=easel" >/dev/null
  run "$(probe_path)" write "$SERVICE"
  assert_success

  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run work_left
  assert_output ""

  # the export stopped and started the service, which restores its queues a
  # moment after it answers
  wait_for_queue paintings
  sqs "Action=DeleteQueue&QueueUrl=$(queue_url paintings)" >/dev/null
  sqs "Action=CreateQueue&QueueName=later" >/dev/null
  run "$(probe_path)" clobber "$SERVICE"
  assert_success

  run import_dump "$dump"
  assert_success

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_output "known"
  run message_in paintings
  assert_output "easel"
  run visibility_timeout_of paintings
  assert_output "17"

  # what was not in the archive is gone, and nothing is left of the import
  run sqs "Action=ListQueues"
  refute_output --partial "/later<"
  run work_left
  assert_output ""
}

@test "($DEFINITION) an archive that cannot be restored leaves the data as it was" {
  local dump="$BATS_TEST_TMPDIR/dump"
  run "$(probe_path)" clobber "$SERVICE"
  assert_success
  "$BIN" export "$PLUGIN" "$SERVICE" >"$dump"
  run "$(probe_path)" write "$SERVICE"
  assert_success

  # cut short, so that it is refused before anything is replaced
  head -c 4096 "$dump" >"$dump.short"
  run import_dump "$dump.short"
  assert_failure

  # whole, but with a database elasticmq cannot read
  docker container run --rm -i --entrypoint python3 dokku/s3backup:0.20.0 -c '
import io, sys, tarfile
source = tarfile.open(fileobj=sys.stdin.buffer, mode="r|")
target = tarfile.open(fileobj=sys.stdout.buffer, mode="w|")
for entry in source:
    data = source.extractfile(entry).read() if entry.isfile() else b""
    if entry.name.endswith(".mv.db"):
        data = bytes(len(data))
    target.addfile(entry, io.BytesIO(data))
target.close()
' <"$dump" >"$dump.corrupt"
  run import_dump "$dump.corrupt"
  assert_failure
  assert_output --partial "elasticmq could not read the data in the archive"

  # an archive that is not an export at all
  tar -cf "$dump.foreign" -C "$BATS_TEST_TMPDIR" dump
  run import_dump "$dump.foreign"
  assert_failure
  assert_output --partial "not a whole elasticmq export"

  run --separate-stderr "$(probe_path)" read "$SERVICE"
  assert_success
  assert_output "known"
  run work_left
  assert_output ""
}

@test "($DEFINITION) reset deletes every queue and brings back the ones the config declares, empty" {
  local config
  config="$(service_root)/config/elasticmq.conf"
  cp "$config" "$BATS_TEST_TMPDIR/elasticmq.conf"
  printf '\nqueues {\n  declared {}\n}\n' >>"$config"
  "$BIN" stop "$PLUGIN" "$SERVICE"
  "$BIN" start "$PLUGIN" "$SERVICE"

  sqs "Action=SendMessage&QueueUrl=$(queue_url declared)&MessageBody=stale" >/dev/null
  sqs "Action=CreateQueue&QueueName=sketches" >/dev/null

  run "$BIN" reset "$PLUGIN" "$SERVICE" --force
  assert_success

  run sqs "Action=ListQueues"
  assert_output --partial "/declared<"
  refute_output --partial "/sketches<"
  run message_in declared
  assert_output ""
  run work_left
  assert_output ""

  cp "$BATS_TEST_TMPDIR/elasticmq.conf" "$config"
}

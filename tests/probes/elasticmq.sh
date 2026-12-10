#!/usr/bin/env bash
# Writes and reads back a known message, so the round trip proves the data
# survived rather than only that the service came back up.
set -eo pipefail

ACTION="${1:?usage: $0 <write|clobber|read> <service>}"
SERVICE="${2:?usage: $0 <write|clobber|read> <service>}"
CONTAINER="dokku.elasticmq.$SERVICE"
QUEUE="http://127.0.0.1:9324/000000000000/probe"

# from inside the service, whose image ships busybox wget. elasticmq checks no
# credentials, so the request carries none
sqs() {
  docker container exec "$CONTAINER" wget -q -O - "http://127.0.0.1:9324/?$1"
}

# the port answers before the server is ready, so every action waits for it
# first
for _ in $(seq 1 60); do
  sqs "Action=ListQueues" >/dev/null 2>&1 && break
  sleep 1
done

# the server answers a moment before it has restored its queues from its
# database, so anything straight after a start waits for the queue to be back,
# for as long as it can be sure the queue was there
wait_for_probe() {
  for _ in $(seq 1 "$1"); do
    sqs "Action=GetQueueUrl&QueueName=probe" >/dev/null 2>&1 && return 0
    sleep 1
  done
  return 0
}

# the queue is made on first use, and making it again with the same attributes
# is answered with the queue it already is. The queue is emptied first, so it
# only ever holds the one message a read finds
put() {
  wait_for_probe 5
  sqs "Action=CreateQueue&QueueName=probe" >/dev/null
  sqs "Action=PurgeQueue&QueueUrl=$QUEUE" >/dev/null
  sqs "Action=SendMessage&QueueUrl=$QUEUE&MessageBody=$1" >/dev/null
}

case "$ACTION" in
write)
  put known
  ;;
clobber)
  put clobbered
  ;;
read)
  wait_for_probe 30
  # received with no visibility timeout, so the message is left for the next
  # read rather than hidden from it
  sqs "Action=ReceiveMessage&QueueUrl=$QUEUE&VisibilityTimeout=0" | sed -n 's/.*<Body>\(.*\)<\/Body>.*/\1/p'
  ;;
*)
  echo "unknown action $ACTION" >&2
  exit 1
  ;;
esac

# Triggers

A Dokku plugin can add scripts, called triggers, that run when something happens. This page covers two that a plugin of your own can implement to change how services behave: one to be told about backups, and one to hide services from some users.

## Backup notifications

Every `backup` runs the `service-action` trigger when it ends, whether cron or a person started it. Implement it to be alerted when one fails, rather than reading every log or email.

The trigger is given `post-backup`, the datastore, the service, the bucket, and `success` or `failure`. Save this as an executable file named `service-action` in your plugin:

```shell
#!/usr/bin/env bash
# posts every failed backup to a webhook
main() {
  declare ACTION="$1" SERVICE_TYPE="$2" SERVICE="$3" BUCKET="$4" STATUS="$5"
  [[ "$ACTION" == "post-backup" ]] || return 0
  [[ "$STATUS" == "failure" ]] || return 0
  curl -fsS -X POST -d "the $SERVICE_TYPE service $SERVICE failed to back up to $BUCKET" https://example.com/hooks/backups
}

main "$@"
```

- A backup refused before it starts, such as for an invalid bucket, runs the trigger with `failure`. The bucket is empty when none was named.
- A backup of a service that does not exist runs nothing.
- A trigger that fails is warned about, and does not change whether the backup succeeded.
- What the trigger prints is part of the backup's output, so it reaches the [backup log](scheduled-backups.md#reading-the-backup-log).

`create`, `destroy`, `link` and `unlink` run `service-action` too, which is why the script checks the action first.

## Hiding services from users

On a host that several people share, implement `user-auth-service` to choose which services each of them sees. It is given the ssh user, the name of their ssh key, the datastore and every service, and prints the services that user may see, one per line:

```shell
#!/usr/bin/env bash
# hides any service whose name starts with admin- from everybody but root
main() {
  declare SSH_USER="$1" SSH_NAME="$2" COMMAND_PREFIX="$3"
  for service in "${@:4}"; do
    [[ "$service" == admin-* ]] && [[ "$SSH_USER" != "root" ]] && [[ "$SSH_NAME" != "root" ]] && continue
    echo "$service"
  done
}

main "$@"
```

> This filters what is listed: `list`, `info` with no service named, `app-links` and the triggers that list services.

- The user is `SSH_USER`, or `USER` without one.
- The key's name is `SSH_NAME`, or the `NAME` sshcommand sets for the key, or `default`.
- Anything printed on stderr, and any service that was not asked about, is ignored.
- A trigger in Dokku's own `20_events` plugin is not counted.

## See also

- [Scheduled backups](scheduled-backups.md) - logs and email for scheduled backups
- [Command reference](command-reference.md#trigger-commands) - the triggers `dokku-datastore` implements itself
- [Shipping plugins](shipping-plugins.md) - the files a datastore plugin is made of

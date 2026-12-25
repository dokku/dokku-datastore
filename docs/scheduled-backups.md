# Scheduled backups

`backup-schedule` runs a [backup](backups.md) from Dokku's crontab. A service can have one schedule, or several with their own buckets and settings.

## Scheduling a backup

Give a cron expression and a bucket:

```shell
dokku-datastore backup-schedule redis lollipop "0 3 * * *" my-bucket
```

Calling it again replaces the schedule. Pass `--use-iam` to authenticate with an AWS instance role. Print the crontab line, or remove the schedule:

```shell
dokku-datastore backup-schedule-cat redis lollipop
dokku-datastore backup-unschedule redis lollipop
```

## Running several schedules

Name each schedule with `--id` when one is not enough, such as a frequent backup to one bucket and a monthly one to another:

```shell
dokku-datastore backup-schedule redis lollipop "*/15 * * * *" bucket-a --id frequent
dokku-datastore backup-schedule redis lollipop "@monthly" bucket-c --id monthly --use-iam
```

- An id is made of letters, numbers, dashes and underscores.
- A schedule made without `--id` is named `default`.
- With several schedules, `backup-unschedule` needs `--id` or `--all`.
- Destroying a service removes its schedules, and a clone does not copy them.

The crontab line names the schedule, so you can run the same backup by hand:

```shell
dokku-datastore backup redis lollipop bucket-a --id frequent
```

The bucket and `--use-iam` come from the command, and everything else from the schedule.

## Settings for one schedule

A schedule uses the service's backup settings unless it has its own. Pass `--id` to `set` to record one, and an empty value to inherit the service's again:

```shell
dokku-datastore set redis lollipop backup-storage-class GLACIER --id monthly
dokku-datastore set redis lollipop backup-storage-class --id monthly
```

A schedule can have its own storage class, object name, timestamp, mailto, keyserver, export arguments, every-database setting, passphrase, public key, region, signature version and endpoint. It has to exist already.

The bucket and instance role belong to the schedule itself. `set backup-bucket` and `set backup-use-iam` only work when the default schedule is the only one. Otherwise use `backup-schedule --id`.

### Credentials for one schedule

The encryption commands, `backup-auth` and `backup-deauth` take `--id` too, for a schedule that ships to another account:

```shell
# credentials every schedule uses, unless it has its own or uses an instance role
dokku-datastore backup-auth redis lollipop AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY

# the monthly schedule ships to a different account
dokku-datastore backup-auth redis lollipop OTHER_ACCESS_KEY_ID OTHER_SECRET_ACCESS_KEY us-east-1 --id monthly
```

- A region, signature version or endpoint left out of `backup-auth --id` is inherited from the service. Left out of `backup-auth` without `--id`, it is removed.
- `backup-deauth --id` clears the schedule's own values, and it uses the service's again. `backup-deauth` without `--id` leaves credentials stored on a schedule.
- `set --id` can change one key of a pair once `backup-auth --id` has stored both. It refuses to set the first key alone, or to clear one while the other remains.
- A backup run with `--use-iam` uses no stored keys. Run by hand without that flag, the same schedule uses credentials.
- A schedule with its own passphrase or public key uses those instead of the service's.

## Listing schedules

`backup-schedule-cat` prints one crontab line for a service with one schedule. With several it prints a line for each, as the id, a tab, and the crontab line. `--id` prints one of them.

`--format json` prints one schedule as an object, and several as `{"schedules":[...]}`. Each has the settings its backup runs with, with secrets as fingerprints, and `overrides` lists what the schedule set itself.

`info --backup-schedules` reports every schedule on one line, as `id|cron|bucket|use-iam` records separated by semicolons:

```text
default|0 3 * * *|my-bucket|false;frequent|*/15 * * * *|bucket-a|false;monthly|@monthly|bucket-c|true
```

The other backup keys `info` reports are the service's own. `--backup-schedule`, `--backup-bucket` and `--backup-use-iam` describe the default schedule. A passphrase or credentials stored only on a schedule do not make `--backup-encrypted` or `--backup-authenticated` true.

## Reading the backup log

Each service's scheduled backups are logged to a file of their own, `/var/log/dokku/<datastore>.<service>.backup.log`:

```shell
# the last 100 lines
dokku-datastore backup-logs redis lollipop

# followed, starting from the last 50 lines
dokku-datastore backup-logs redis lollipop --tail=50
```

Each run starts with a line naming the service, bucket and time, and ends with one saying whether it finished or failed. Times are in utc.

The log is kept under `DOKKU_LOGS_DIR` when Dokku keeps its logs elsewhere, is rotated by the logrotate configuration Dokku installs, and is removed along with the service.

## Getting backup output by email

Name who cron should mail a scheduled backup's output to:

```shell
# mail the output of each scheduled backup to two people
dokku-datastore set redis lollipop backup-mailto ops@example.com,dba@example.com

# and back to the global MAILTO
dokku-datastore set redis lollipop backup-mailto
```

Without one, the backup uses the global `MAILTO` set with `dokku cron:set --global mailto`. Cron mails the output whether the backup succeeded or failed. To hear only about failures, use a [backup notification](triggers.md#backup-notifications).

- The value is a comma-separated list of addresses or local users, without spaces.
- The host needs a mail transfer agent for mail to be delivered.
- Dokku has to include [dokku/dokku#9104](https://github.com/dokku/dokku/pull/9104) to read it. On an older one the recipients are ignored, with a warning.

## Where schedules are stored

You only need this to inspect a host by hand. Under `$DOKKU_LIB_ROOT/config/<datastore>/<service>/`:

- `backup-schedule`, `backup-bucket` and `backup-use-iam` hold the default schedule.
- `backup-schedules` is a json array, mode `0600`, of every other schedule and any setting a schedule has of its own, including passphrases and credentials. It is absent when there is nothing to hold.

The service's own credentials are in the `backup/` directory of the service.

## See also

- [Backups](backups.md) - credentials, encryption, naming and restoring
- [Triggers](triggers.md) - running a script when a backup ends
- [Command reference](command-reference.md#backup-schedule) - the arguments each command takes

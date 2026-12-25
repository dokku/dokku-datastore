# Output formats

Every command prints text meant for people. This page covers the flags that make the output suit a script, or show what a command is doing.

## Quiet output

`--quiet` leaves out headers and progress messages, and keeps errors, warnings and whatever the command was asked to print:

```shell
dokku-datastore list redis --quiet
```

## Json output

Parsing text breaks when the wording changes, so use `--format json` in a script. The result is printed as json on stdout. Everything else, including progress, warnings and errors, goes to stderr, so stdout can be handed straight to a json reader:

```shell
dokku-datastore info redis lollipop --format json
dokku-datastore backup-schedule-cat redis lollipop --format json
```

These commands have a json result: `create`, `info`, `list`, `links`, `app-links`, `backup-schedule-cat`, `trigger-cron-entries` and `trigger-service-list`.

- `backup-schedule-cat` prints one schedule as an object, and several as `{"schedules":[...]}`.
- `info` reports every schedule on the `backup-schedules` key as one line, the same one `--backup-schedules` prints.
- `readme` and `trigger-help` only print text, and refuse `--format json`.

To read a single value, a flag on `info` avoids json altogether:

```shell
dokku-datastore info redis lollipop --status
```

## Tracing commands

When a command fails and the error does not say why, `--trace` echoes every command it runs to stderr:

```shell
dokku-datastore start redis lollipop --trace
```

## Setting these for every command

Dokku passes its own `--quiet` and `--trace` on as environment variables, which `dokku-datastore` reads and hands to any trigger or `dokku` command it runs:

| Variable | Same as |
| --- | --- |
| `DOKKU_QUIET_OUTPUT=1` | `--quiet` |
| `DOKKU_TRACE=1` | `--trace` |

## See also

- [Command reference](command-reference.md#flags-every-command-takes) - the other flags every command takes
- [Command reference](command-reference.md#info) - every value `info` reports

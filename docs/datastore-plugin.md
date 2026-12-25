# Datastore plugin

Dokku ships a plugin named `datastore` that serves every datastore, with the datastore type as the first argument. Use it instead of installing a plugin for each datastore. This page covers how it differs, how to move to it, and how it is built.

## Using the plugin

```shell
dokku datastore:create postgres lollipop
dokku datastore:link postgres lollipop playground
dokku datastore:help
dokku datastore:help postgres
dokku datastore:help postgres create
dokku datastore:version
```

It differs from the per-datastore plugins in a few ways:

- It runs the definitions built into it, and reads none from a plugin's checkout.
- Hints, crontab lines and help name its own commands, so a scheduled backup runs as `dokku datastore:backup postgres lollipop my-bucket --id default`.
- Installing it does not pull the image of a datastore with no services. The image is fetched when a command needs it.
- A datastore whose own plugin is enabled is left to that plugin by every trigger, so the two never both act on one event. A plugin serves a datastore when it is named after it, or when its `config` exports `PLUGIN_COMMAND_PREFIX` as that datastore.

## Migrating from a per-datastore plugin

Both kinds of plugin keep services in the same place, so moving leaves services, data, settings and links where they are. Running services and linked apps are not stopped. Using postgres as the example:

1. Upgrade Dokku to a release that ships the `datastore` plugin. While dokku-postgres is enabled, the new plugin leaves postgres to it.

2. Check that the new plugin is at least as new as the old one, so that services are never read by an older binary than the one that last wrote them. If it is older, wait for a Dokku release that catches up.

   ```shell
   dokku datastore:version
   /var/lib/dokku/data/postgres/dokku-datastore version
   ```

3. Uninstall the old plugin. It has no uninstall step, so nothing it set up on the host is removed.

   ```shell
   dokku plugin:uninstall postgres
   ```

4. Run every plugin's install step. The new plugin sets the host up for postgres, brings its services up to date, pulls its images and has Dokku write its crontab again.

   ```shell
   dokku plugin:install
   ```

5. Change anything that runs `dokku postgres:<command> <service>` to run `dokku datastore:<command> postgres <service>`.

To go back, install dokku-postgres again from a release running at least the version `dokku datastore:version` prints. Its install step moves scheduled backups back to its own commands.

> Keep a plugin that ships definitions of its own in `datastore/<name>/`, since the new plugin does not read them. While both are enabled, `dokku datastore:<command> postgres` runs with the built-in definitions rather than the plugin's, and is best left alone until the move is done.

## Building a plugin on the sdk package

The plugin is a Go plugin built on this repository's `sdk` package. You only need this to build one like it. Each of its binaries is a thin wrapper around an entry point:

| Binary | Entry point | What it is handed |
| --- | --- | --- |
| `commands` | `sdk.RunCommands(os.Args[1:])` | The help Dokku asks every plugin for, and commands it found no subcommand for, such as a datastore's own `connect-admin`. |
| `subcommands/<name>` | `sdk.RunSubcommand(name, os.Args[2:])` | A command every datastore may implement, with the datastore type first. |
| `<trigger>` | `sdk.RunTrigger(name, os.Args[1:])` | A Dokku trigger, run for each datastore in turn and stopping at the first that fails. |

- `sdk.SubcommandNames()` and `sdk.TriggerNames()` list what such a plugin links, so that its tests can check every one is there.
- `sdk.Run` is what the `dokku-datastore` binary itself runs.
- `sdk.Version()` reports the version of this module the plugin was built with.

## See also

- [Shipping plugins](shipping-plugins.md) - plugins that serve one datastore
- [Getting started](getting-started.md#the-two-ways-to-run-a-command) - how plugin commands map to the binary's
- [Development](development.md) - testing the sdk package

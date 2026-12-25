# Documentation

Complete documentation for `dokku-datastore`, a tool that runs datastores such as Postgres and Redis as services for Dokku apps.

These docs assume you are comfortable with Docker and the command line, but new to Dokku and its datastore plugins.

## Getting started

- [Getting started](getting-started.md) - why `dokku-datastore`, installation, and your first service

## Reference

- [Command reference](command-reference.md) - every command, argument and flag
- [Datastores](datastores/README.md) - what each datastore supports, with a page for each that needs one

## Guides

- [Service settings](service-settings.md) - changing a setting, and when the change takes effect
- [Container settings](container-settings.md) - logs, restart policy, labels, timeouts and memory
- [Volumes and mounts](volumes-and-mounts.md) - mounting host paths, and moving a definition's volumes
- [Versions and images](versions-and-images.md) - how a service keeps its version, and running an image of your own
- [Definitions and flavors](definitions-and-flavors.md) - datastores split by major version, and images such as pgvector
- [Upgrading services](upgrading-services.md) - moving to a new version, and how data is migrated
- [Linking apps](linking-apps.md) - giving an app the url of a service, and choosing the variable
- [Link networks](link-networks.md) - how an app reaches a service, and running out of address pools
- [Exposing services](exposing-services.md) - publishing a service on the host, and limiting who can reach it
- [Connecting to services](connecting-to-services.md) - clients on the host, over ssh and from other machines
- [Single container usage](single-container-usage.md) - sharing one service between several apps
- [Databases and users](databases-and-users.md) - adding databases and users to a service, and what each datastore supports
- [Passwords](passwords.md) - choosing, changing and checking passwords
- [Cloning and resetting](cloning-and-resetting.md) - copying a service, and emptying one
- [Exporting and importing](exporting-and-importing.md) - moving data in and out of a service
- [Backups](backups.md) - shipping dumps to s3, with encryption and naming
- [Scheduled backups](scheduled-backups.md) - running backups from cron, with logs and email
- [Dokku backups](dokku-backups.md) - services in `dokku backup:export` and `dokku backup:import`
- [Triggers](triggers.md) - backup notifications, and hiding services from users
- [Output formats](output-formats.md) - quiet, json and trace output
- [Writing definitions](writing-definitions.md) - describing a datastore to `dokku-datastore`
- [Shipping plugins](shipping-plugins.md) - generating the files of a datastore plugin
- [Datastore plugin](datastore-plugin.md) - the plugin that serves every datastore, and moving to it
- [Upgrading from older releases](upgrading-from-older-releases.md) - what an existing service needs after an upgrade
- [Development](development.md) - building, testing and releasing

# Command reference

Every `dokku-datastore` command, with its arguments and flags. Reach for this page when you know which command you want and need its exact spelling; the [guides](README.md#guides) explain when to use each one.

Most commands take the datastore type first and the service name second:

```text
dokku-datastore <command> <datastore-type> <service-name> [arguments...] [flags]
```

- `<datastore-type>` is the datastore, such as `redis` or `postgres`.
- `<service-name>` is the service the command acts on.

Those two mean the same thing everywhere, so the tables below leave them out. In a Dokku plugin the same command is written `dokku redis:set lollipop ...` rather than `dokku-datastore set redis lollipop ...`, as [the two ways to run a command](getting-started.md#the-two-ways-to-run-a-command) explains.

## Flags every command takes

These work on every command, so they are listed once here. The exceptions are `completion`, `examples` and `version`, which take neither `--format` nor `--trace`.

| Flag | Description |
| --- | --- |
| `-q`, `--quiet` | Leave out headers and progress messages, and keep errors, warnings and what the command was asked to print. On `link`, `-q` is short for `--querystring`, so spell `--quiet` out there. |
| `--trace` | Echo every command run on the way to stderr. |
| `--format <value>` | `text`, the default, or `json`. See [output formats](output-formats.md) for the commands that have a json result. |
| `-d`, `--debug` | Print debugging output. `DEBUG` or `DOKKU_DATASTORE_DEBUG` turn it on too. |
| `--no-color` | Disable colored output. `NO_COLOR` or `DOKKU_DATASTORE_NO_COLOR` do the same. |
| `--no-input` | Never prompt, and fail instead when input is required. |
| `--no-pager` | Do not page long output. |

Running `dokku-datastore --help` lists the commands, and `dokku-datastore --version` prints the version.

## Exit codes

A script that calls `dokku-datastore` can tell a mistake in the command line from a command that failed.

| Code | Meaning |
| --- | --- |
| `0` | The command succeeded. |
| `1` | The command failed. |
| `2` | The command line was wrong, such as an unknown flag or no command at all. |
| `10` | The datastore does not implement the command. This is the code Dokku expects of a plugin that does not handle a command, and `DOKKU_NOT_IMPLEMENTED_EXIT` changes it. |

## Service commands

These create, change and remove a service.

### create

Creates a service and starts it. Everything it is created with can be changed later with [`set`](#set), [`upgrade`](#upgrade), [`mount`](#mount) or [`label`](#label), other than the backend.

```text
dokku-datastore create <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--backend <value>` | The execution backend to create the service with, docker or compose (default: docker). |
| `-c`, `--config-options <value>` | Extra arguments for the process the service container runs, not docker flags; use [`mount`](#mount) for mounts. |
| `-C`, `--custom-env <value>` | Semi-colon delimited environment variables to start the service with. |
| `--definition <value>` | The definition to run the service on, instead of the one its image and version resolve to. |
| `--enabled-plugins <value>` | A comma-separated list of the plugins the datastore runs, or `all` for every plugin its image ships, for datastores that choose their plugins (default: the datastore's default list). |
| `-i`, `--image <value>` | The image name to start the service with. |
| `-I`, `--image-version <value>` | The image version to start the service with. |
| `-N`, `--initial-network <value>` | The initial network to attach the service to. |
| `--label <value>` | A docker label to put on the service container, as `<key>=<value>`, repeatable. |
| `--log-driver <value>` | The docker logging driver to run the service container with (default: the daemon's own). |
| `--log-opt <list>` | A comma-separated list of `key=value` docker log options for the service container. |
| `-m`, `--memory <number>` | Container memory limit in megabytes (default: unlimited). |
| `-p`, `--password <value>` | Override the user-level service password, for datastores that have one. |
| `-P`, `--post-create-network <list>` | A comma-separated list of networks to attach the service container to after service creation. |
| `-S`, `--post-start-network <list>` | A comma-separated list of networks to attach the service container to after service start. |
| `--restart <value>` | The docker restart policy to run the service container with (default: always). |
| `-r`, `--root-password <value>` | Override the root-level service password, for datastores that have one. |
| `--service-memory <value>` | Memory in megabytes the datastore itself is told to use, such as a cache size or a heap, for datastores that support it (default: the datastore's own). |
| `-s`, `--shm-size <value>` | Override shared memory size for the service docker container. |
| `--volume <value>` | A host path or docker volume to mount into the service container, as `<source>:<container-dir>[:<options>]`, repeatable. |
| `--volume-target <value>` | Mount one of the definition's volumes at another container path, as `<volume>=<container-dir>`, repeatable. |
| `--wait-timeout <value>` | Seconds to wait for the service to become ready (default: the datastore's own). |

```shell
dokku-datastore create redis lollipop
```

### clone

Creates a new service from an existing one, with its settings and its data. See [cloning and resetting](cloning-and-resetting.md) for what is and is not copied. A setting that is not passed is taken from the source, not from the defaults `create` has.

```text
dokku-datastore clone <datastore-type> <service-name> [new-service-name]
```

| Argument | Description |
| --- | --- |
| `[new-service-name]` | The name of the service to create. |

| Flag | Description |
| --- | --- |
| `-c`, `--config-options <value>` | Extra arguments for the process the service container runs, not docker flags; use [`mount`](#mount) for mounts. |
| `-C`, `--custom-env <value>` | Semi-colon delimited environment variables to start the service with. |
| `--enabled-plugins <value>` | A comma-separated list of the plugins the datastore runs, or `all` for every plugin its image ships (default: the source's). |
| `-i`, `--image <value>` | The image name to start the service with (default: the source's). |
| `-I`, `--image-version <value>` | The image version to start the service with (default: the source's). |
| `-N`, `--initial-network <value>` | The initial network to attach the service to. |
| `--label <value>` | A docker label to put on the service container, as `<key>=<value>`, repeatable; replaces every label the source has. |
| `--log-driver <value>` | The docker logging driver to run the service container with (default: the daemon's own). |
| `--log-opt <list>` | A comma-separated list of `key=value` docker log options for the service container. |
| `-m`, `--memory <number>` | Container memory limit in megabytes (default: unlimited). |
| `-p`, `--password <value>` | Override the user-level service password, for datastores that have one. |
| `-P`, `--post-create-network <list>` | A comma-separated list of networks to attach the service container to after service creation. |
| `-S`, `--post-start-network <list>` | A comma-separated list of networks to attach the service container to after service start. |
| `--restart <value>` | The docker restart policy to run the service container with (default: always). |
| `-r`, `--root-password <value>` | Override the root-level service password, for datastores that have one. |
| `--service-memory <value>` | Memory in megabytes the datastore itself is told to use, such as a cache size or a heap (default: the source's). |
| `-s`, `--shm-size <value>` | Override shared memory size for the service docker container. |
| `--volume <value>` | A host path or docker volume to mount into the service container, as `<source>:<container-dir>[:<options>]`, repeatable. |
| `--volume-target <value>` | Mount one of the definition's volumes at another container path, as `<volume>=<container-dir>`, repeatable. |
| `--wait-timeout <value>` | Seconds to wait for the service to become ready (default: the datastore's own). |

```shell
dokku-datastore clone redis lollipop lollipop-2
```

### upgrade

Moves a service to another image, version or definition. Without a version it moves to the newest one its own major version ships. See [upgrading services](upgrading-services.md).

```text
dokku-datastore upgrade <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--ambassador-image <value>` | The image to make the ambassador from, with a tag or digest, overriding the `ambassador-image` global property. |
| `-c`, `--config-options <value>` | Extra arguments for the process the service container runs, not docker flags; use [`mount`](#mount) for mounts. |
| `-C`, `--custom-env <value>` | Semi-colon delimited environment variables to start the service with. |
| `--definition <value>` | The definition to move the service onto, instead of the one its image and version resolve to. |
| `-f`, `--force` | Export and import the data without asking when the upgrade cannot migrate it in place, and fall back to that when an in-place migration fails. |
| `-i`, `--image <value>` | The image to upgrade the service to. |
| `-I`, `--image-version <value>` | The image version to upgrade the service to. |
| `-N`, `--initial-network <value>` | The initial network to attach the service to. |
| `--label <value>` | A docker label to put on the service container, as `<key>=<value>`, repeatable; replaces every label the service has. |
| `--log-driver <value>` | The docker logging driver to run the service container with (default: the daemon's own). |
| `--log-opt <list>` | A comma-separated list of `key=value` docker log options for the service container. |
| `-m`, `--memory <number>` | Container memory limit in megabytes, `0` for unlimited. |
| `--no-migrate` | Place the service on the `--definition` named with its data left where it is, for a service whose data that definition already reads. |
| `-P`, `--post-create-network <list>` | A comma-separated list of networks to attach the service container to after service creation. |
| `-S`, `--post-start-network <list>` | A comma-separated list of networks to attach the service container to after service start. |
| `--restart <value>` | The docker restart policy to run the service container with (default: always). |
| `-R`, `--restart-apps` | Whether to stop and start the linked apps around the upgrade, required for one that migrates the data. |
| `--service-memory <value>` | Memory in megabytes the datastore itself is told to use, such as a cache size or a heap, empty for the datastore's own. |
| `-s`, `--shm-size <value>` | Override shared memory size for the service docker container. |
| `--volume <value>` | A host path or docker volume to mount into the service container, as `<source>:<container-dir>[:<options>]`, repeatable. |
| `--volume-target <value>` | Mount one of the definition's volumes at another container path, as `<volume>=<container-dir>`, repeatable. |
| `--wait-timeout <value>` | Seconds to wait for the service to become ready (default: the datastore's own). |

```shell
dokku-datastore upgrade redis lollipop
```

### destroy

Removes a service, its container and its data. A service still linked to an app is refused, and the apps are named. It asks for confirmation unless `--force` is given.

```text
dokku-datastore destroy <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `-f`, `--force` | Force the destruction of the service. |

```shell
dokku-datastore destroy redis lollipop
```

### start

Starts a service, making its container again if there is none.

```text
dokku-datastore start <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--ambassador-image <value>` | The image to make the ambassador from, with a tag or digest, overriding the `ambassador-image` global property. |

```shell
dokku-datastore start redis lollipop
```

### stop

Stops a service and removes its container. The data is kept. Following it with `start` is how a setting read when the container is made reaches the service.

```text
dokku-datastore stop <datastore-type> <service-name>
```

```shell
dokku-datastore stop redis lollipop
```

### restart

Restarts the container a service already has. Since the container is kept, settings read when a container is made do not reach it this way.

```text
dokku-datastore restart <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--ambassador-image <value>` | The image to make the ambassador from, with a tag or digest, overriding the `ambassador-image` global property. |

```shell
dokku-datastore restart redis lollipop
```

### pause

Stops a service and keeps its container.

```text
dokku-datastore pause <datastore-type> <service-name>
```

```shell
dokku-datastore pause redis lollipop
```

### reset

Deletes all data in a service, keeping the service, its credentials and its links. See [resetting a service](cloning-and-resetting.md#resetting-a-service).

```text
dokku-datastore reset <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--database <value>` | The database in the service to reset, in place of the one named for the service. |
| `-f`, `--force` | Reset the service without asking for its name first. |

```shell
dokku-datastore reset postgres lollipop
```

### exists

Checks whether a service exists, and reports it through the exit code.

```text
dokku-datastore exists <datastore-type> <service-name>
```

```shell
dokku-datastore exists redis lollipop
```

### list

Lists every service of a datastore.

```text
dokku-datastore list <datastore-type>
```

```shell
dokku-datastore list redis
```

### info

Reports a service's settings and state. With no flags it prints all of them, and with one of the flags below it prints that value alone, which suits a script. With no service name it reports every service.

```text
dokku-datastore info <datastore-type> [service-name]
```

| Argument | Description |
| --- | --- |
| `[service-name]` | The name of the service to get information about, or empty for every service. |

| Flag | Description |
| --- | --- |
| `--backend` | Show the execution backend the service was created with. |
| `--backup-access-key-id-fingerprint` | Show a sha256 fingerprint of the stored backup access key id. |
| `--backup-all-databases` | Show whether backups hold every database in the service rather than only the one named for it. |
| `--backup-auth-fingerprint` | Show a sha256 fingerprint of the stored backup access key id and secret. |
| `--backup-authenticated` | Show whether backup credentials are stored for the service. |
| `--backup-bucket` | Show the bucket scheduled backups are shipped to. |
| `--backup-default-region` | Show the region backups authenticate against. |
| `--backup-encrypted` | Show whether scheduled backups are encrypted with a passphrase. |
| `--backup-encryption-fingerprint` | Show a sha256 fingerprint of the stored backup passphrase. |
| `--backup-endpoint-url` | Show the s3-compatible endpoint backups are shipped to. |
| `--backup-keyserver` | Show the keyserver backup public keys are fetched from. |
| `--backup-mailto` | Show who cron mails the output of scheduled backups to in place of the global MAILTO. |
| `--backup-object-name` | Show the name backups are uploaded under in place of the default. |
| `--backup-public-key-id` | Show the gpg public key id backups are encrypted with. |
| `--backup-schedule` | Show the cron schedule backups run on. |
| `--backup-schedules` | Show every scheduled backup, as id, schedule, bucket and use-iam. |
| `--backup-secret-access-key-fingerprint` | Show a sha256 fingerprint of the stored backup secret access key. |
| `--backup-signature-version` | Show the signature version backups authenticate with. |
| `--backup-storage-class` | Show the s3 storage class backups are uploaded with. |
| `--backup-timestamp` | Show whether backups are uploaded under a key ending in the time they started. |
| `--backup-use-iam` | Show whether scheduled backups authenticate with an instance role. |
| `--config-dir` | Show the service configuration directory. |
| `--config-options` | Show the config options the service container is run with. |
| `--custom-env` | Show the custom environment the service container is run with. |
| `--data-dir` | Show the service data directory. |
| `--database-name` | Show the name of the database inside the service. |
| `--databases` | Show the databases an app can be linked to in the service, space separated. |
| `--definition` | Show the definition the service was created with. |
| `--dsn` | Show the service DSN. |
| `--enabled-plugins` | Show the plugins the service runs, all when it runs every plugin its image ships. |
| `--export-args` | Show the extra arguments every export of the service is run with. |
| `--expose-host` | Show the host the exposed DSN names. |
| `--expose-mode` | Show whether exposed ports are published through an ambassador or directly by the service container. |
| `--exposed-dsn` | Show the DSN the service is reached at through its exposed ports. |
| `--exposed-ports` | Show service exposed ports. |
| `--id` | Show the service container id. |
| `--image` | Show the image the service runs. |
| `--image-version` | Show the image version the service was created with. |
| `--import-args` | Show the extra arguments every import into the service is run with. |
| `--initial-network` | Show the initial network being connected to. |
| `--internal-ip` | Show the service internal ip. |
| `--labels` | Show the docker labels the service container is made with beyond dokku's own, as a json object. |
| `--links` | Show the service app links. |
| `--log-driver` | Show the docker logging driver the service container is run with. |
| `--log-opt` | Show the docker log options the service container is run with. |
| `--memory` | Show the memory limit the service container is run with. |
| `--mounts` | Show the host paths and docker volumes mounted into the service container. |
| `--password-fingerprint` | Show a sha256 fingerprint of the service password. |
| `--port-bind-address` | Show the address exposed ports without one of their own are bound on. |
| `--port-source-range` | Show the only range of client addresses the exposed ports accept. |
| `--post-create-network` | Show the networks to attach to after service container creation. |
| `--post-start-network` | Show the networks to attach to after service container start. |
| `--restart-policy` | Show the restart policy the service container is run with. |
| `--root-password-fingerprint` | Show a sha256 fingerprint of the service root password. |
| `--service` | Show the name of the service. |
| `--service-memory` | Show the memory in megabytes the datastore itself is told to use. |
| `--service-root` | Show the service root directory. |
| `--shm-size` | Show the shared memory size the service container is run with. |
| `--status` | Show the service running status. |
| `--users` | Show the users an app can be linked as in the service, space separated. |
| `--version` | Show the service image version. |
| `--volume-targets` | Show the container paths the service's volumes are mounted at in place of the definition's. |
| `--wait-timeout` | Show the seconds the service is waited on to become ready. |

```shell
dokku-datastore info redis lollipop
dokku-datastore info redis lollipop --dsn
```

### logs

Prints the container log of a service.

```text
dokku-datastore logs <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `-t`, `--tail <number>` | Tail the logs, optionally showing this many lines (default 100). |

```shell
dokku-datastore logs redis lollipop --tail
```

### enter

Opens a shell in the service container, or runs a command in it. Put `--` before a command that has flags of its own, so that they are not read as flags of `enter`.

```text
dokku-datastore enter <datastore-type> <service-name> [command...]
```

| Argument | Description |
| --- | --- |
| `[command...]` | The command to run in the service container, a shell when omitted. |

```shell
dokku-datastore enter mariadb lollipop -- mariabackup --version
```

### connect

Opens the datastore's own client against a service. See [connecting to services](connecting-to-services.md).

```text
dokku-datastore connect <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--database <value>` | The database in the service to connect to, in place of the one named for the service. |
| `--user <value>` | The user in the service to connect as, in place of the one the service was created with. |

```shell
dokku-datastore connect postgres lollipop
```

### invoke

Runs a command only one datastore has, such as `certificate` on postgres or `connect-admin` on mongo.

```text
dokku-datastore invoke <datastore-type> <command-name> <service-name> [command-arguments...]
```

| Argument | Description |
| --- | --- |
| `<command-name>` | The command the datastore declares. |
| `[command-arguments...]` | The arguments the command declares, in order. |

```shell
dokku-datastore invoke postgres certificate lollipop > server.crt
```

## Settings commands

These change a service after it is created. See [service settings](service-settings.md) and [container settings](container-settings.md).

### set

Sets a property of a service, or clears it when no value is given. Put `--` before a value that starts with a dash.

```text
dokku-datastore set <datastore-type> <service-name> [key] [value]
```

| Argument | Description |
| --- | --- |
| `[key]` | The property to set. |
| `[value]` | The value to set, or empty to unset the property. |

| Flag | Description |
| --- | --- |
| `--allow-restart` | Restart or reexpose the service when the property only takes effect that way and its value changed. |
| `--ambassador-image <value>` | The image to make the ambassador from, with a tag or digest, overriding the `ambassador-image` global property. |
| `--global` | Set the property for every service of the datastore, taking `<datastore-type>` `<key>` `[<value>]` with no service name. |
| `--id <value>` | Record the property on this backup schedule instead of on the service. |
| `--no-restart` | Do not restart the linked apps when a password change updates the url they hold. |

```shell
dokku-datastore set redis lollipop restart-policy unless-stopped
dokku-datastore set --allow-restart redis lollipop memory 512
dokku-datastore set --global redis wait-timeout 120
dokku-datastore set redis lollipop config-options -- "--maxmemory-policy allkeys-lru"
```

The keys `set` takes are below, with when a change reaches the service. A key the datastore has no use for is refused. The image, definition, mounts, labels and backup schedule belong to other commands, and `set` names the one to use.

| Key | Description | Takes effect |
| --- | --- | --- |
| `initial-network` | The network the service container is attached to when it is made | After a `stop` and a `start`. |
| `post-create-network` | A comma-separated list of networks the container is attached to once it is made | After a `stop` and a `start`. |
| `post-start-network` | A comma-separated list of networks the container is attached to once it is started | After a `stop` and a `start`. |
| `backup-keyserver` | The keyserver a public key for backup encryption is fetched from | The next time it is used. |
| `backup-storage-class` | The s3 storage class backups are uploaded with | The next time it is used. |
| `backup-object-name` | The name backups are uploaded under | The next time it is used. |
| `backup-timestamp` | `false` to upload every backup to the same key, without a timestamp | The next time it is used. |
| `backup-all-databases` | `true` to back up every database in the service rather than only the one named for it | The next time it is used. |
| `backup-mailto` | Who cron mails the output of scheduled backups to | The next time it is used. |
| `backup-access-key-id` | The access key id backups authenticate with | The next time it is used. |
| `backup-secret-access-key` | The secret access key backups authenticate with | The next time it is used. |
| `backup-default-region` | The region backups authenticate against | The next time it is used. |
| `backup-signature-version` | The signature version backups authenticate with | The next time it is used. |
| `backup-endpoint-url` | The endpoint of an s3 compatible service backups are shipped to | The next time it is used. |
| `backup-encryption-passphrase` | The passphrase backups are encrypted with | The next time it is used. |
| `backup-public-key-id` | The gpg public key id backups are encrypted with | The next time it is used. |
| `backup-bucket` | The bucket the scheduled backup is shipped to | The next time it is used. |
| `backup-use-iam` | `true` to have the scheduled backup authenticate with an instance role | The next time it is used. |
| `log-driver` | The docker logging driver the container is run with | After a `stop` and a `start`. |
| `log-opt` | A comma-separated list of docker log options the container is run with | After a `stop` and a `start`. |
| `restart-policy` | The docker restart policy the container is run with | After a `stop` and a `start`. |
| `wait-timeout` | The seconds the service is waited on to become ready | The next time it is used. |
| `port-bind-address` | The address exposed ports without one of their own are published on | After a `reexpose`. |
| `port-source-range` | The only IP address or CIDR the exposed ports accept clients from | After a `reexpose`. |
| `expose-host` | The host the exposed dsn names | The next time it is used. On kafka, after a `reexpose`. |
| `expose-mode` | `direct` to publish the exposed ports on the service container rather than through an ambassador | After a `reexpose`. |
| `export-args` | Extra arguments every export of the service is run with | The next time it is used. |
| `import-args` | Extra arguments every import into the service is run with | The next time it is used. |
| `volume-targets` | The container paths the definition's volumes are mounted at in place of its own | After a `stop` and a `start`. |
| `config-options` | Extra arguments for the process the service container runs | After a `stop` and a `start`. |
| `custom-env` | Semicolon-delimited environment variables the container is run with | After a `stop` and a `start`. |
| `memory` | The container memory limit in megabytes, `0` for no limit | After a `stop` and a `start`. |
| `service-memory` | The memory in megabytes the datastore itself is told to use, such as a cache size or a heap, empty for its own default | After a `stop` and a `start`. On redis and valkey, straight away. |
| `enabled-plugins` | The plugins the service runs, comma-separated, `all` for every plugin the image ships, empty for the ones a new service runs | After a `stop` and a `start`. |
| `shm-size` | The shared memory size of the container, such as `64m` | After a `stop` and a `start`. |
| `password` | The password the service and its linked apps use, changed in the datastore and in the url every linked app holds | Straight away, or after a restart that needs `--allow-restart`. |
| `root-password` | The password of the datastore's own administrator, changed in the datastore | Straight away, or after a restart that needs `--allow-restart`. |

With `--global` a property is set for every service of the datastore, and no service name is given.

| Global key | Description |
| --- | --- |
| `disable-pull` | `true` to stop `dokku-datastore` pulling any image the host does not already have |
| `wait-timeout` | How long, in seconds, every service of the datastore is waited on, unless it sets its own |
| `ambassador-image` | The image the ambassador of an exposed service is made from, with a tag or digest |

### mount

Mounts a host path or docker volume into the service container. See [volumes and mounts](volumes-and-mounts.md).

```text
dokku-datastore mount <datastore-type> <service-name> [mounts...]
```

| Argument | Description |
| --- | --- |
| `[mounts...]` | The mounts, as `<source>:<container-dir>[:<options>]`; one, or the whole set with `--replace`. |

| Flag | Description |
| --- | --- |
| `--replace` | Replace the service's entire set of mounts with the ones given. |
| `--volume-chown <value>` | Who to hand the mounted directory to, for a host path inside the service's directory; not valid with `--replace`. |
| `--volume-options <value>` | Comma-separated docker mount options, such as `z` or `nocopy`; not valid with `--replace`. |
| `--volume-readonly` | Mount the volume read only; not valid with `--replace`. |
| `--volume-subpath <value>` | A subpath within the source to mount rather than the source itself; not valid with `--replace`. |

```shell
dokku-datastore mount elasticsearch lollipop /srv/hunspell:/usr/share/elasticsearch/config/hunspell:ro
```

### unmount

Removes one mount, or all of them.

```text
dokku-datastore unmount <datastore-type> <service-name> [mounts...]
```

| Argument | Description |
| --- | --- |
| `[mounts...]` | The mounts to remove, as `<source>:<container-dir>`. |

| Flag | Description |
| --- | --- |
| `--all` | Remove every mount the service has. |

```shell
dokku-datastore unmount elasticsearch lollipop /srv/hunspell:/usr/share/elasticsearch/config/hunspell
```

### label

Adds docker labels to the service container. See [container labels](container-settings.md#labels).

```text
dokku-datastore label <datastore-type> <service-name> [labels...]
```

| Argument | Description |
| --- | --- |
| `[labels...]` | The labels, as `<key>=<value>`. |

```shell
dokku-datastore label redis lollipop traefik.enable=true
```

### unlabel

Removes labels by key, or all of them.

```text
dokku-datastore unlabel <datastore-type> <service-name> [keys...]
```

| Argument | Description |
| --- | --- |
| `[keys...]` | The keys of the labels to remove. |

| Flag | Description |
| --- | --- |
| `--all` | Remove every label the service has. |

```shell
dokku-datastore unlabel redis lollipop traefik.enable
```

## Link commands

A link gives an app the url of a service and a network to reach it over. See [linking apps](linking-apps.md).

### link

Links a service to an app.

```text
dokku-datastore link <datastore-type> <service-name> [app-name]
```

| Argument | Description |
| --- | --- |
| `[app-name]` | The name of the app to link the service to. |

| Flag | Description |
| --- | --- |
| `-a`, `--alias <value>` | The prefix of the config variable the service url is set as on the app, which is suffixed with `_URL`. |
| `--database <value>` | The database in the service to link the app to, in place of the one named for the service. |
| `-e`, `--env-var <value>` | The full name of the config variable the service url is set as on the app, used instead of an alias and not suffixed with `_URL`. |
| `-j`, `--jdbc` | Whether to also set the jdbc url, username and password on the app, as `JDBC_` prefixed config variables named after the service url's. |
| `-n`, `--no-restart` | Whether to skip restarting the app. |
| `-q`, `--querystring <value>` | Ampersand delimited querystring arguments to append to the service url after a `?`. |
| `--user <value>` | The user in the service to link the app as, in place of the one the service was created with. |

```shell
dokku-datastore link postgres lollipop playground
```

### unlink

Removes a link, its network and the variables it set.

```text
dokku-datastore unlink <datastore-type> <service-name> [app-name]
```

| Argument | Description |
| --- | --- |
| `[app-name]` | The name of the app to unlink the service from. |

| Flag | Description |
| --- | --- |
| `-n`, `--no-restart` | Whether to skip restarting the app. |

```shell
dokku-datastore unlink postgres lollipop playground
```

### promote

Makes a linked service the one the datastore's default variable names, such as `DATABASE_URL`, for an app linked to more than one service.

```text
dokku-datastore promote <datastore-type> <service-name> [app-name]
```

| Argument | Description |
| --- | --- |
| `[app-name]` | The name of the app to promote the service on. |

```shell
dokku-datastore promote postgres lollipop playground
```

### linked

Checks whether a service is linked to an app, and reports it through the exit code.

```text
dokku-datastore linked <datastore-type> <service-name> [app-name]
```

| Argument | Description |
| --- | --- |
| `[app-name]` | The name of the app to check if the service is linked to. |

```shell
dokku-datastore linked postgres lollipop playground
```

### links

Lists the apps linked to a service.

```text
dokku-datastore links <datastore-type> <service-name>
```

```shell
dokku-datastore links postgres lollipop
```

### app-links

Lists the services an app is linked to.

```text
dokku-datastore app-links <datastore-type> [app-name]
```

| Argument | Description |
| --- | --- |
| `[app-name]` | The name of the app to list the app links for. |

```shell
dokku-datastore app-links postgres playground
```

### link-migrate

Moves apps off the deprecated docker link and onto a network, without restarting them. See [moving a docker link onto a network](link-networks.md#moving-a-docker-link-onto-a-network).

```text
dokku-datastore link-migrate <datastore-type> <service-name> [app-name]
```

| Argument | Description |
| --- | --- |
| `[app-name]` | The name of the one app to move, every linked app when not given. |

```shell
dokku-datastore link-migrate postgres lollipop
```

## Expose commands

These publish a service on the host's ports. See [exposing services](exposing-services.md).

### expose

Publishes a service's ports, on random host ports when none are given.

```text
dokku-datastore expose <datastore-type> <service-name> [ports...]
```

| Argument | Description |
| --- | --- |
| `[ports...]` | The ports to expose on the host. |

| Flag | Description |
| --- | --- |
| `--ambassador-image <value>` | The image to make the ambassador from, with a tag or digest, overriding the `ambassador-image` global property. |
| `-f`, `--force` | Stop and start a running service without asking when its container has to publish other ports. |

```shell
dokku-datastore expose redis lollipop 6380
```

### unexpose

Stops publishing a service's ports.

```text
dokku-datastore unexpose <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `-f`, `--force` | Stop and start a running service without asking when its container has to publish other ports. |

```shell
dokku-datastore unexpose redis lollipop
```

### reexpose

Applies changed expose settings to a service on the ports it is already exposed on.

```text
dokku-datastore reexpose <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--ambassador-image <value>` | The image to make the ambassador from, with a tag or digest, overriding the `ambassador-image` global property. |
| `-f`, `--force` | Stop and start a running service without asking when its container has to publish other ports. |

```shell
dokku-datastore reexpose redis lollipop
```

## Database and user commands

A service can hold databases and users beside its own. See [databases and users](databases-and-users.md), and [single container usage](single-container-usage.md) for sharing a service between apps.

### create-database

Creates a database in a service.

```text
dokku-datastore create-database <datastore-type> <service-name> <database-name>
```

| Argument | Description |
| --- | --- |
| `<database-name>` | The name of the database to create. |

```shell
dokku-datastore create-database postgres lollipop paintshop
```

### destroy-database

Destroys a database made with `create-database`. It is refused while an app is linked to it.

```text
dokku-datastore destroy-database <datastore-type> <service-name> <database-name>
```

| Argument | Description |
| --- | --- |
| `<database-name>` | The name of the database to destroy. |

| Flag | Description |
| --- | --- |
| `-f`, `--force` | Destroy it without asking for confirmation. |

```shell
dokku-datastore destroy-database postgres lollipop paintshop
```

### create-user

Creates a user in a service.

```text
dokku-datastore create-user <datastore-type> <service-name> <user-name> [password]
```

| Argument | Description |
| --- | --- |
| `<user-name>` | The name of the user to create. |
| `[password]` | The password to give the user, generated when left out. |

```shell
dokku-datastore create-user postgres lollipop painter
```

### destroy-user

Destroys a user made with `create-user`. It is refused while an app is linked as it.

```text
dokku-datastore destroy-user <datastore-type> <service-name> <user-name>
```

| Argument | Description |
| --- | --- |
| `<user-name>` | The name of the user to destroy. |

| Flag | Description |
| --- | --- |
| `-f`, `--force` | Destroy it without asking for confirmation. |

```shell
dokku-datastore destroy-user postgres lollipop painter
```

### set-user-password

Changes the password of a user made with `create-user`, and the url of every app linked as it.

```text
dokku-datastore set-user-password <datastore-type> <service-name> <user-name> [password]
```

| Argument | Description |
| --- | --- |
| `<user-name>` | The name of the user whose password is changed. |
| `[password]` | The new password, generated when left out. |

| Flag | Description |
| --- | --- |
| `-n`, `--no-restart` | Whether to skip restarting the apps linked as the user. |

```shell
dokku-datastore set-user-password postgres lollipop painter
```

## Data commands

These move data in and out of a service. See [exporting and importing](exporting-and-importing.md).

### export

Writes a service's data to stdout or a file. Whatever follows `--` is passed to the datastore's own dump tool.

```text
dokku-datastore export <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--all-databases` | Export every database in the service rather than only the one named for it. |
| `--database <value>` | The database in the service to export, in place of the one named for the service. |
| `-f`, `--file <value>` | A file on the dokku host to export to instead of writing stdout. |
| `--force` | Replace the file named with `--file` if it already exists. |

```shell
dokku-datastore export postgres lollipop > data.dump
```

### import

Loads data into a service from stdin or a file. Whatever follows `--` is passed to the datastore's own load tool.

```text
dokku-datastore import <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--all-databases` | Load a dump of every database in the service, as written by export `--all-databases` or backup `--all-databases`. |
| `--database <value>` | The database in the service to import into, in place of the one named for the service. |
| `-f`, `--file <value>` | A file on the dokku host to import instead of reading stdin. |

```shell
dokku-datastore import postgres lollipop < data.dump
```

## Backup commands

These ship exports to s3. See [backups](backups.md) and [scheduled backups](scheduled-backups.md).

### backup

Backs a service up to a bucket.

```text
dokku-datastore backup <datastore-type> <service-name> [bucket-name]
```

| Argument | Description |
| --- | --- |
| `[bucket-name]` | The name of the s3 bucket to upload the backup to. |

| Flag | Description |
| --- | --- |
| `--all-databases` | Back up every database in the service rather than only the one named for it, in place of the `backup-all-databases` property. |
| `--id <value>` | Run with the settings of this schedule. |
| `-u`, `--use-iam` | Use the IAM profile associated with the current server. |

```shell
dokku-datastore backup redis lollipop my-bucket
```

### backup-auth

Stores the credentials backups are shipped with. Each call replaces every stored value, so an argument left out is removed.

```text
dokku-datastore backup-auth <datastore-type> <service-name> [aws-access-key-id] [aws-secret-access-key] [aws-default-region] [aws-signature-version] [endpoint-url]
```

| Argument | Description |
| --- | --- |
| `[aws-access-key-id]` | An amazon access key id. |
| `[aws-secret-access-key]` | An amazon secret access key. |
| `[aws-default-region]` | The region of the bucket. |
| `[aws-signature-version]` | The signature version to sign s3 requests with. |
| `[endpoint-url]` | The endpoint of an s3 compatible service, such as `https://nyc3.digitaloceanspaces.com`. |

| Flag | Description |
| --- | --- |
| `--id <value>` | Record the credentials on this backup schedule. |

```shell
dokku-datastore backup-auth redis lollipop AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY
```

### backup-deauth

Removes the stored credentials.

```text
dokku-datastore backup-deauth <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--id <value>` | Clear the credentials recorded on this backup schedule. |

```shell
dokku-datastore backup-deauth redis lollipop
```

### backup-set-encryption

Encrypts future backups with a passphrase.

```text
dokku-datastore backup-set-encryption <datastore-type> <service-name> [passphrase]
```

| Argument | Description |
| --- | --- |
| `[passphrase]` | A gpg compatible passphrase. |

| Flag | Description |
| --- | --- |
| `--id <value>` | Record the passphrase on this backup schedule. |

```shell
dokku-datastore backup-set-encryption redis lollipop "<passphrase>"
```

### backup-unset-encryption

Removes the passphrase.

```text
dokku-datastore backup-unset-encryption <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--id <value>` | Clear the passphrase recorded on this backup schedule. |

```shell
dokku-datastore backup-unset-encryption redis lollipop
```

### backup-set-public-key-encryption

Encrypts future backups with a gpg public key. The public key wins when a passphrase is set as well.

```text
dokku-datastore backup-set-public-key-encryption <datastore-type> <service-name> [public-key-id]
```

| Argument | Description |
| --- | --- |
| `[public-key-id]` | A gpg public key id or fingerprint. |

| Flag | Description |
| --- | --- |
| `--id <value>` | Record the public key on this backup schedule. |

```shell
dokku-datastore backup-set-public-key-encryption redis lollipop KEYID
```

### backup-unset-public-key-encryption

Removes the public key.

```text
dokku-datastore backup-unset-public-key-encryption <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--id <value>` | Clear the public key recorded on this backup schedule. |

```shell
dokku-datastore backup-unset-public-key-encryption redis lollipop
```

### backup-schedule

Schedules a recurring backup.

```text
dokku-datastore backup-schedule <datastore-type> <service-name> [schedule] [bucket-name]
```

| Argument | Description |
| --- | --- |
| `[schedule]` | A cron schedule to run the backup on. |
| `[bucket-name]` | The name of the s3 bucket to upload the backup to. |

| Flag | Description |
| --- | --- |
| `--id <value>` | The schedule to record, in place of the default schedule. |
| `-u`, `--use-iam` | Use the IAM profile associated with the current server. |

```shell
dokku-datastore backup-schedule redis lollipop "0 3 * * *" my-bucket
```

### backup-schedule-cat

Prints the crontab line of each scheduled backup.

```text
dokku-datastore backup-schedule-cat <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--id <value>` | The schedule to print. |

```shell
dokku-datastore backup-schedule-cat redis lollipop
```

### backup-unschedule

Removes a scheduled backup. With several schedules it needs `--id` or `--all`.

```text
dokku-datastore backup-unschedule <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `--all` | Remove every scheduled backup. |
| `--id <value>` | The schedule to remove. |

```shell
dokku-datastore backup-unschedule redis lollipop
```

### backup-logs

Prints the log of a service's scheduled backups.

```text
dokku-datastore backup-logs <datastore-type> <service-name>
```

| Flag | Description |
| --- | --- |
| `-t`, `--tail <number>` | Follow the log, optionally showing this many lines (default 100). |

```shell
dokku-datastore backup-logs redis lollipop --tail=50
```

## Plugin commands

These are for the maintainer of a datastore plugin. See [shipping plugins](shipping-plugins.md).

### generate

Writes the definitions, trigger scripts and subcommands a plugin ships.

```text
dokku-datastore generate <datastore-type>
```

| Flag | Description |
| --- | --- |
| `--plugin-dir <value>` | The plugin checkout to write into (default "."). |

```shell
dokku-datastore generate --plugin-dir . postgres
```

### readme

Writes a plugin's readme to stdout.

```text
dokku-datastore readme <datastore-type>
```

| Flag | Description |
| --- | --- |
| `--plugin-dir <value>` | The plugin checkout to generate the readme for (default "."). |

```shell
dokku-datastore readme redis
```

### trigger

Runs a dokku trigger that a definition declares for itself.

```text
dokku-datastore trigger <trigger-name> <datastore-type> [trigger-arguments...]
```

| Argument | Description |
| --- | --- |
| `<trigger-name>` | The dokku trigger being handled. |
| `[trigger-arguments...]` | The arguments dokku passed the trigger, the first of which is the app. |

```shell
dokku-datastore trigger post-extract solr lollipop /tmp/build
```

## Trigger commands

Dokku runs a plugin's trigger scripts at fixed points, such as before an app starts, and the scripts of a datastore plugin run these commands. You do not normally run them by hand. Each accepts any further arguments Dokku passes and ignores them.

### trigger-backup-service-export

Writes a service into the scope directory of a `dokku backup:export`. See [Dokku backups](dokku-backups.md).

```text
dokku-datastore trigger-backup-service-export <datastore-type> [service-type] [service-name] [scope-dir] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[service-type]` | The datastore type of the service being backed up, which every other datastore ignores. |
| `[service-name]` | The name of the service. |
| `[scope-dir]` | The directory the backup gives the service. |

```shell
dokku-datastore trigger-backup-service-export redis redis lollipop /tmp/backup/services/redis/lollipop
```

### trigger-backup-service-import

Restores a service from the scope directory of a `dokku backup:import`.

```text
dokku-datastore trigger-backup-service-import <datastore-type> [service-type] [service-name] [scope-dir] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[service-type]` | The datastore type of the service being restored, which every other datastore ignores. |
| `[service-name]` | The name of the service. |
| `[scope-dir]` | The directory the backup gives the service. |

```shell
dokku-datastore trigger-backup-service-import redis redis lollipop /tmp/backup/services/redis/lollipop
```

### trigger-cron-entries

Lists the scheduled backups Dokku writes into its crontab.

```text
dokku-datastore trigger-cron-entries <datastore-type> [scheduler] [entry-format] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[scheduler]` | The scheduler dokku is writing cron tasks for, which does not change the output. |
| `[entry-format]` | The entry format dokku reads, where json has each entry printed as a json object on its own line. |

```shell
dokku-datastore trigger-cron-entries redis docker-local
```

### trigger-help

Prints the help a plugin's commands script is asked for.

```text
dokku-datastore trigger-help <datastore-type> [help-arguments...]
```

| Argument | Description |
| --- | --- |
| `[help-arguments...]` | The command line dokku is asking about. |

```shell
dokku-datastore trigger-help redis redis:help create
```

### trigger-install

Prepares the host for a datastore plugin.

```text
dokku-datastore trigger-install <datastore-type> [additional-arguments...]
```

```shell
dokku-datastore trigger-install redis
```

### trigger-namespace-help

Prints the help of the [plugin serving every datastore](datastore-plugin.md).

```text
dokku-datastore trigger-namespace-help [help-arguments...]
```

| Argument | Description |
| --- | --- |
| `[help-arguments...]` | The command line dokku is asking about. |

```shell
dokku-datastore trigger-namespace-help datastore:help redis create
```

### trigger-post-app-clone-setup

Copies an app's links onto its clone.

```text
dokku-datastore trigger-post-app-clone-setup <datastore-type> [old-app-name] [new-app-name] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[old-app-name]` | The name the app had before. |
| `[new-app-name]` | The name the app has now. |

```shell
dokku-datastore trigger-post-app-clone-setup redis old-app new-app
```

### trigger-post-app-rename-setup

Carries an app's links across a rename.

```text
dokku-datastore trigger-post-app-rename-setup <datastore-type> [old-app-name] [new-app-name] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[old-app-name]` | The name the app had before. |
| `[new-app-name]` | The name the app has now. |

```shell
dokku-datastore trigger-post-app-rename-setup redis old-app new-app
```

### trigger-post-container-create

Attaches a new app container to the networks of its links.

```text
dokku-datastore trigger-post-container-create <datastore-type> [container-type] [container-id] [app-name] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[container-type]` | The type of container dokku made, which is app for an app's own. |
| `[container-id]` | The id of the container dokku made. |
| `[app-name]` | The name of the app the container was made for. |

```shell
dokku-datastore trigger-post-container-create redis app 0123abcd my-app deploy web
```

### trigger-pre-build

Starts the services and link networks an app needs before it is built.

```text
dokku-datastore trigger-pre-build <datastore-type> [builder-type] [app-name] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[builder-type]` | The builder dokku is building the app with. |
| `[app-name]` | The name of the app the trigger is running for. |

```shell
dokku-datastore trigger-pre-build redis herokuish my-app
```

### trigger-pre-delete

Unlinks an app from every service before it is deleted.

```text
dokku-datastore trigger-pre-delete <datastore-type> [app-name] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[app-name]` | The name of the app the trigger is running for. |

```shell
dokku-datastore trigger-pre-delete redis my-app
```

### trigger-pre-release-builder

Starts the services and link networks an app needs before it is released.

```text
dokku-datastore trigger-pre-release-builder <datastore-type> [builder-type] [app-name] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[builder-type]` | The builder dokku is building the app with. |
| `[app-name]` | The name of the app the trigger is running for. |

```shell
dokku-datastore trigger-pre-release-builder redis herokuish my-app
```

### trigger-pre-restore

Starts every linked service and its link networks, and checks the ambassador of every exposed service, before apps are restored.

```text
dokku-datastore trigger-pre-restore <datastore-type> [additional-arguments...]
```

```shell
dokku-datastore trigger-pre-restore redis
```

### trigger-pre-start

Starts the services and link networks an app needs before it starts.

```text
dokku-datastore trigger-pre-start <datastore-type> [app-name] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[app-name]` | The name of the app the trigger is running for. |

```shell
dokku-datastore trigger-pre-start redis my-app
```

### trigger-service-list

Lists the services other Dokku plugins can see.

```text
dokku-datastore trigger-service-list <datastore-type> [service-type] [additional-arguments...]
```

| Argument | Description |
| --- | --- |
| `[service-type]` | Restricts the output to a single datastore type. |

```shell
dokku-datastore trigger-service-list redis
```

## Binary commands

These act on the `dokku-datastore` binary itself.

### completion

Prints or installs the shell completion script.

```text
dokku-datastore completion [shell]
```

| Argument | Description |
| --- | --- |
| `[shell]` | The shell to complete for: bash, zsh or fish; defaults to $SHELL. |

| Flag | Description |
| --- | --- |
| `-f`, `--force` | Skip confirmation prompts. |
| `--install` | Write the completion script to the completion directory of the shell. |
| `--uninstall` | Remove the installed completion script. |

```shell
dokku-datastore completion --install
```

### examples

Prints the examples of every command.

```text
dokku-datastore examples
```

```shell
dokku-datastore examples
```

### version

Prints the version of the binary.

```text
dokku-datastore version
```

| Flag | Description |
| --- | --- |
| `--json` | Output JSON. |

```shell
dokku-datastore version
```

## See also

- [Getting started](getting-started.md) - installing `dokku-datastore` and creating a first service
- [Service settings](service-settings.md) - how `set` behaves, and when a change reaches a service
- [Output formats](output-formats.md) - quiet, trace and json output

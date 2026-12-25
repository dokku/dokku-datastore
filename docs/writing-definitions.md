# Writing definitions

A definition describes a datastore to `dokku-datastore`: the container to run, and how to export, back up and manage it. Read this if you maintain a datastore plugin or are adding a datastore. You do not need it to run services.

## What a definition is

A definition is a directory with a `Dockerfile`, whose `FROM` line pins the image and version, and a `docker-compose.yml`. The compose file describes one service, and its `x-dokku` block holds everything compose has no words for. The ones built into `dokku-datastore` are in [`internal/registry/definitions`](https://github.com/dokku/dokku-datastore/tree/main/internal/registry/definitions), and are the best examples to start from.

```yaml
services:
  thing:
    image: "{{ .Image }}:{{ .ImageVersion }}"
    volumes:
      - type: bind
        source: "{{ .HostRoot }}/data"
        target: /data
    ports:
      - name: native
        target: 1234
        primary: true

x-dokku:
  plugin: thing
  title: Thing
  scheme: thing
  alias: THING
  dsn: "{{ .Scheme }}://{{ .Host }}:{{ .Port.native }}"
  wait: native
```

- Values are templates, rendered for each service.
- A definition cannot set `restart:`. The [restart policy](container-settings.md#restart-policy) belongs to the service.
- Several definitions with the same `plugin` are versions or [flavors](definitions-and-flavors.md) of one datastore. Name a flavor `<plugin>-<flavor>-<major>`, such as `postgres-pgvector-pg17`.

## Readiness

`dokku-datastore` waits for a service to answer on its port, for 30 seconds unless the definition sets `wait_timeout`. Some servers accept connections before they can serve them. `hooks.ready` is a command run once the port answers, every half second until it succeeds, within the same timeout:

```yaml
x-dokku:
  wait_timeout: 60
  hooks:
    ready:
      exec: ["sh", "-c", "thing-admin status | grep -q ready"]
```

It runs inside the service's container, or beside it with `mode: sidecar`. Vernemq uses one, since it listens before it can log clients in.

## Secrets

`secrets` declares the passwords a service is created with. `env` ties one to a flag: `SERVICE_PASSWORD` to `--password`, and `SERVICE_ROOT_PASSWORD` to `--root-password`. `change` is the command that [changes it](passwords.md#changing-a-password):

```yaml
x-dokku:
  secrets:
    password:
      file: PASSWORD
      length: 16
      env: SERVICE_PASSWORD
      change:
        exec: ["thing-passwd"]
        env:
          OLD_PASSWORD: "{{ .Secret.password }}"
          NEW_PASSWORD: "{{ .NewSecret }}"
```

- `{{ .NewSecret }}` may only be named in a `change`.
- A datastore that reads the secret as its container is made declares `rebuild: true` instead.
- A rebuild, or a change with `mode: offline`, stops the service, so `set` needs `--allow-restart`.
- A secret with neither cannot be changed.

Never render a secret into an argument, since every user on the host can read those. Pass it through `env`, or a config file. A test holds every built-in definition to this.

### Configs that hold a secret

A config file is written once, when the service is created, and is the operator's to edit from then on. One that holds a secret has to follow it when it changes, so declare `rewrite: true` to have it written each time the container is made:

```yaml
services:
  nats:
    configs:
      - source: credentials
        target: /etc/nats/dokku.conf
        mode: "0600"
        rewrite: true
```

## Service memory

`service_memory` lets an operator set the [datastore's own memory](container-settings.md#datastore-memory). Templates read it as `{{ .ServiceMemory }}`, which is empty when the service has none:

```yaml
x-dokku:
  service_memory:
    default: 64
```

- `default` is what a service is created with.
- `change` is a command run against a running service with the new value. Without one, a new value waits for the container to be made again.

## Commands

`commands` declares how each command, such as `export`, `import`, `connect` and `reset`, is run. Fields that change what it accepts:

| Field | Meaning |
| --- | --- |
| `extra_args: true` | On `export` or `import`, the tool takes what follows `--`, and the `export-args` or `import-args` property. |
| `all_databases` | On `export` or `import`, the command run for `--all-databases`. |
| `image` | Another image to run the command in. |
| `image_from` | Another definition whose image the command runs in, so that a bump of its `Dockerfile` carries this along. |

`custom_commands` declares commands only this datastore has, and `triggers` the Dokku triggers only it needs. Neither may use a name `dokku-datastore` implements itself.

## Preparing volumes

`hooks.pre_create` fills what the service mounts before its container is made, such as configuration copied out of the image. It runs when the service is created, and again the next time the container is made after the hook or the image changes. The hook that last ran is recorded in the service's `PRE_CREATE` file.

Write it to leave alone what is already there, since it runs on services that hold data and edited configuration.

## Adding a port

Add a new port at the end of the definition's list. A service records its host ports in that order, so a port added in the middle would shift the ones after it. A service exposed before the port was added keeps its ports, and the new one is left unexposed until the service is exposed again.

## Reserved names

List the databases the server keeps for itself in `reserved_names`, and the starts of names it keeps for its own accounts in `users.reserved_prefixes`. `create`, `clone` and `create-user` [refuse them](databases-and-users.md#reserved-names):

```yaml
x-dokku:
  reserved_names: [information_schema, mysql, performance_schema, sys]
  users:
    reserved_prefixes: [thing_]
```

## Image license

A definition whose image will not start until its license is accepted accepts it, and has to name it in `license` so that `create` can tell the operator. A test checks this for the built-in definitions.

```yaml
x-dokku:
  license:
    name: Thing EULA
    url: https://thing.example.com/eula
    notice: It allows personal and non-commercial use only.
```

The `notice` is optional.

## Migrating data

A definition that cannot read the data of its datastore's other definitions declares `upgrade.migrate`, and an [upgrade](upgrading-services.md#how-data-is-migrated) onto it carries the data across. One that says nothing leaves the data where it is, which suits a datastore whose next major reads the last one's data.

| Field under `upgrade` | Meaning |
| --- | --- |
| `migrate` | `true` when data has to be carried across. The definition then has to implement `export` and `import`. |
| `from.<definition>` | An in-place step for a service moved off that definition. It is given the old data directory, relative to the service's directory, as `{{ .PreviousData }}`, which nothing else may name. |
| `export`, `import` | Commands used instead of the usual ones when those dump less than everything. Used when the old definition declares the first and the new one the second. |
| `remake_accounts` | `true` when an export holds none of the service's accounts, so that they are made again before the import. |
| `requires`, `check` | `requires` runs against the old service and prints what its data needs. `check` runs in the new image, reads that on stdin, and fails when the image cannot hold it. Used when the old definition declares the first and the new one the second. |

## Readme sections

A plugin's readme is [generated](shipping-plugins.md#generating-documentation). Add a section for what no command's documentation explains:

```yaml
x-dokku:
  documentation:
    - title: Encrypting connections with TLS
      body: |
        every {{.Title}} service is created with a self-signed certificate.
        to refuse an unencrypted connection, add 'sslmode=require' to the dsn the service is exposed at:
        dokku {{.Command "info"}} lollipop --exposed-dsn
            postgres://postgres:PASSWORD@db.example.com:5432/lollipop?sslmode=require
```

The body has a format of its own:

- Write a command as `{{.Command "info"}}` rather than `{{.CommandPrefix}}:info`, so that it is right for both a plugin of its own and the [plugin serving every datastore](datastore-plugin.md).
- A line starting with `dokku` or `export` becomes a shell block, one indented by four spaces a literal block, and one opening with `>` a note.
- Every other line is prose. Lines run together into one paragraph up to the next block, so end each sentence with a period.
- Inline code goes in single quotes, which become backticks, so leave contractions out.
- A word in all caps is quoted as though it were a variable, so write "tls" and "dsn" in lowercase.

Both `title` and `body` are required, and two sections cannot share a title. Where several definitions of a datastore declare the same title, the newest one's is used.

## See also

- [Shipping plugins](shipping-plugins.md) - putting a definition in a plugin
- [Development](development.md) - testing a definition
- [Definitions and flavors](definitions-and-flavors.md) - how a service picks its definition

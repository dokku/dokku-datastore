# Shipping plugins

A datastore plugin is a Dokku plugin that runs the `dokku-datastore` binary. This page is for its maintainer, and covers the files `dokku-datastore` generates for it.

## Generating a plugin's files

`generate` writes the files a plugin derives from its datastore's definitions, so that they do not have to be kept in step by hand. Run it in the plugin's checkout after moving to a new version of `dokku-datastore`:

```shell
dokku-datastore generate --plugin-dir . postgres
```

It writes three things:

- **Definitions**, in `datastore/<name>/`, one directory for each version and flavor.
- **Triggers**, at the plugin root: a script for each one `dokku-datastore` implements, such as `pre-start` and `cron-entries`, and each one a definition declares, such as solr's `post-extract`.
- **Subcommands**, in `subcommands/`: a script for each command `dokku-datastore` implements, such as `create`, and each one a definition declares, such as mongo's `connect-admin`.

A trigger or command added in a new release reaches the plugin the next time it is generated. A command the datastore does not implement exits the way Dokku expects of a command a plugin does not handle.

`install` and `update` are not written, since a plugin's own files for those do more than run one command. A definition that declares a trigger or command under a name `dokku-datastore` implements is refused.

## Shipping your own definitions

A plugin can carry definitions of its own in `datastore/<name>/`, laid out as the built-in ones are. Edit them there to change how the plugin runs its datastore without waiting for a release.

A plugin that ships any definition supplies all of them. They replace the built-in ones for that datastore rather than being merged, so keep the definitions of older majors, or services pinned to them cannot run. Every one has to name the same datastore in its `plugin:` field.

[Writing definitions](writing-definitions.md) describes the format.

### Trusting a plugin

A definition is trusted as far as the plugin that carries it. Installing a Dokku plugin is a root action, and its install script runs as root, so a definition can do nothing the plugin could not do directly. It may declare a command that runs on the host, or install a privileged script.

Install only plugins you trust, and treat write access to a plugin's directory as membership of the `dokku` group.

## Generating documentation

`readme` and `trigger-help` render a plugin's readme and its help from the same source, so the two cannot drift apart:

```shell
# the plugin readme, generated from the plugin checkout in the working directory
dokku-datastore readme redis

# the help a plugin's commands script is asked for
dokku-datastore trigger-help redis redis:help
dokku-datastore trigger-help redis redis:help create
```

The readme says how several apps can [share a single container](single-container-usage.md), with the commands and urls of its own datastore, or that the datastore does not support it.

To add to the readme, put text about one command in the plugin's `docs/<command>.md`, or a [section](writing-definitions.md#readme-sections) in the definition.

## See also

- [Writing definitions](writing-definitions.md) - the format of a definition
- [Datastore plugin](datastore-plugin.md) - serving every datastore from one plugin
- [Command reference](command-reference.md#plugin-commands) - the flags each command takes

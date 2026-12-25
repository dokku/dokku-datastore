# Neo4j

Neo4j is a graph database. A service runs the community edition, since the enterprise edition needs a license.

## Creating and linking a service

```shell
dokku-datastore create neo4j lollipop
dokku-datastore link neo4j lollipop playground
```

The app is given a `bolt://` url with the `neo4j` account's credentials in `NEO4J_URL`. Most neo4j drivers take the user and password apart from the url, so take them out of it.

Keep the scheme as `bolt://`. A driver given a `neo4j://` url asks the server where to connect, and is answered with an address the app cannot reach.

- Bolt is on port 7687, and the http api and browser on 7474.
- The bolt port serves TLS to a client that asks for it. See [certificates](README.md#certificates).
- The community edition has one database and no roles, so `neo4j` is the only account, and there are no databases or users to make.

`connect` runs `cypher-shell`, which reads all of its input before running anything when it has no terminal.

## Exporting and importing

```shell
dokku-datastore export neo4j lollipop > data.dump
dokku-datastore import neo4j lollipop < data.dump
```

The community edition only dumps a stopped database, so `export`, `import` and `reset` stop the service while they run and start it again afterwards.

An export holds the data, indexes and constraints, and not the accounts. An import that fails puts the old data back.

## Configuring the server

Config options are neo4j settings, each given as `setting=value`:

```shell
dokku-datastore create neo4j lollipop --config-options "server.memory.pagecache.size=512m"
```

They win over the ones the service is started with, two of which turn off reporting to neo4j. `dbms.usage_report.enabled=true` turns usage data back on, and `server.fleet_discovery.enabled=true` fleet manager discovery.

## See also

- [Datastore memory](../container-settings.md#datastore-memory) - sizing the heap
- [Passwords](../passwords.md) - changing the password while neo4j runs
- [Scheduled backups](../scheduled-backups.md) - choosing when the service is stopped

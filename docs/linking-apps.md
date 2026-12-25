# Linking apps

A link connects a service to a Dokku app. It gives the app a config variable holding the service's url, and a [network](link-networks.md) to reach the service over.

## Linking and unlinking

Link a service instead of copying its url into the app by hand. A link keeps the url up to date when the password changes, starts the service before the app needs it, and stops you destroying a service that is in use.

```shell
dokku-datastore link postgres lollipop playground
```

The app is restarted to pick up the new variable. Pass `--no-restart` to do that later yourself. Unlinking removes the variable and the network:

```shell
dokku-datastore unlink postgres lollipop playground
```

Each service keeps a list of its linked apps, which every command goes by:

```shell
dokku-datastore links postgres lollipop
dokku-datastore app-links postgres playground
```

`destroy` refuses while the list is not empty, and names the apps on it.

### When the app's config was changed by hand

- If you point the variable at something else, `unlink` still unlinks the app, but leaves the variable alone, does not restart the app, and warns you.
- If the app already holds the service's url because you set it by hand, `link` adds the app to the list and to the network, and leaves its config as it is. `--alias`, `--env-var` and `--querystring` do not apply, the app is not restarted, and a warning says so.
- Linking an app that is already on the list is refused. Unlink it first.

## Choosing the variable

The variable is named after the datastore, such as `DATABASE_URL` for Postgres or `REDIS_URL` for Redis. When that name is already set on the app, the link uses one such as `DOKKU_POSTGRES_AQUA_URL` instead.

`--alias` changes the part before `_URL`, and `--env-var` names the whole variable, for an app that reads its url from somewhere else:

```shell
# sets BLUE_DATABASE_URL
dokku-datastore link postgres lollipop playground --alias BLUE_DATABASE

# sets MB_DB_CONNECTION_URI
dokku-datastore link postgres lollipop metabase --env-var MB_DB_CONNECTION_URI
```

- The two flags cannot be combined, and a name already set on the app is refused.
- `--querystring` appends arguments to the url after a `?`.
- `link` records the variables it sets, so `unlink` and `promote` still find one after you change its scheme or querystring.

For an app linked to more than one service of a datastore, `promote` makes one of them the default:

```shell
dokku-datastore promote postgres lollipop playground
```

## Changing the url's scheme

Some clients expect another scheme than the one the service hands over. Set it on the app before linking:

```shell
# a redis:// url in VALKEY_URL rather than a valkey:// one
dokku config:set playground VALKEY_DATABASE_SCHEME=redis
dokku-datastore link valkey lollipop playground
```

## JDBC urls

A Java app that connects through a JDBC driver cannot read a url such as `postgres://user:password@host:port/database`. `--jdbc` sets a JDBC url beside it, with the username and password in variables of their own:

```shell
# sets DATABASE_URL, JDBC_DATABASE_URL, JDBC_DATABASE_USERNAME and JDBC_DATABASE_PASSWORD
dokku-datastore link postgres lollipop spring-app --jdbc

# unsets all four
dokku-datastore unlink postgres lollipop spring-app
```

Postgres, MySQL and MariaDB support it. Every other datastore refuses the flag.

- The names follow the variable that holds the service url. `--env-var MB_DB_CONNECTION_URI` gives `JDBC_MB_DB_CONNECTION_URI`, `JDBC_MB_DB_CONNECTION_URI_USERNAME` and `JDBC_MB_DB_CONNECTION_URI_PASSWORD`.
- A `--querystring` is appended to the JDBC url as well.
- `promote` moves the JDBC variables with the service url. Promoting a service that was linked without `--jdbc` leaves them alone and warns that they do not point at it.
- Changing the service's password updates them.
- An app that is already linked has to be unlinked and linked again to be given them.

## Starting linked services before an app

Dokku starts the services an app is linked to before the app needs them, so an app never comes up against a datastore that is not there:

- `ps:start` and `ps:restore` start them before each app.
- A deploy, including `ps:rebuild`, starts them before the build and again before the release.
- `ps:restore`, which runs when the host boots, first starts every linked service one at a time, so that apps restored in parallel find them running.

A service with no container is made again on the version it recorded, and its image is fetched if it is missing. That covers a host restored from a backup, which has the services' data but none of their containers:

```shell
dokku ps:rebuild --all
```

A service that cannot be started stops the app from being started, built or released, and the error names both.

Dokku has no trigger before it restarts an image it has already released. `ps:restart` of a deployed app, `ps:scale` and the restart after `config:set` therefore do not start linked services.

## See also

- [Link networks](link-networks.md) - how the app reaches the service
- [Single container usage](single-container-usage.md) - linking several apps to one service
- [Databases and users](databases-and-users.md) - linking an app to its own database in a shared service
- [Passwords](passwords.md) - how a new password reaches linked apps
- [Command reference](command-reference.md#link) - every flag `link` takes

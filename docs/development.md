# Development

This page is for contributors to `dokku-datastore`. It assumes you know Go, and covers building, testing and how CI picks what to run.

## Running the unit tests

The unit tests need nothing but Go:

```shell
go test ./...
```

They also check that [the command reference](command-reference.md) documents every command and flag, so add yours there when you change one.

## Running the integration tests

The integration tests run a definition's services against a real Docker daemon, with no Dokku installed. They are written in [bats](https://github.com/bats-core/bats-core), and load [bats-support](https://github.com/bats-core/bats-support) and [bats-assert](https://github.com/bats-core/bats-assert) from `BATS_LIB_PATH`.

Build the binary they run, then test one definition at a time:

```shell
go build -o dokku-datastore .

# one definition through the backend the host defaults to
DEFINITION=redis bats tests/definition

# or through the compose backend
DEFINITION=redis BACKEND=compose bats tests/definition

# the same definition through both backends, compared as docker sees it
DEFINITION=redis bats tests/backends.bats

# one definition through a plugin serving every datastore, built on the sdk package
DEFINITION=redis bats tests/sdk.bats
```

## What CI tests

Testing every definition takes a long time, so a pull request, or a push to main, only tests what it changes:

| Change | What is tested |
| --- | --- |
| A definition | That definition in full, the previous major where upgrading from it migrates the data, and every definition that takes an image from it. |
| The tests | One definition per datastore. |
| Code they share | Everything. |
| Documentation | None of the integration tests. |

Every definition is also tested once a day, and whenever the `test` workflow is run by hand. `tests/matrix` decides, and prints what a branch would run:

```shell
git diff --name-only --no-renames origin/main... | go run ./tests/matrix
```

## Updating images

Each definition's `Dockerfile` pins its image, and dependabot keeps it up to date. A definition for an older major has to stay inside it, and how depends on the image's tags:

- A tag with the major as a suffix, such as `0.8.6-pg17`, is only moved to one with the same suffix, so it needs nothing more.
- A tag that leads with the major, such as `17-3.5`, needs its semver-major updates ignored in `.github/dependabot.yml`, as `postgres-17` does.

`go test` checks both, and that every definition has an entry.

## Releases

Releases are tagged `v<version>`, such as `v0.11.0`. Go resolves a module version from that form, which lets Dokku require this repository as a module. The binary reports the tag as its version. Debian packages drop the `v`, since a Debian version starts with a digit. Releases before `v0.11.0` were tagged without it.

## See also

- [Writing definitions](writing-definitions.md) - adding or changing a datastore
- [Shipping plugins](shipping-plugins.md) - the plugins that run the binary
- [Getting started](getting-started.md#installation) - building a binary with a version

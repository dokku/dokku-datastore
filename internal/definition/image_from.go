package definition

import (
	"fmt"
	"sort"
)

// ResolveImages fills in the Image of every command that takes its image from
// another definition, with the image that definition pins. It needs every
// definition to be known, so the registry calls it once all are loaded rather
// than Parse calling it on one alone.
//
// ImageFrom is kept, so that what the image was taken from can still be read.
func (d *Definition) ResolveImages(lookup func(string) (Definition, bool)) error {
	return editCommands(d, func(name string, command *Command) error {
		if command.ImageFrom == "" {
			return nil
		}

		// the definition's own image is what a sidecar runs when it names none,
		// so naming itself says nothing a missing image would not
		if command.ImageFrom == d.Name {
			return fmt.Errorf("%s: command %q takes its image from its own definition; leave image_from out to run in the service's image", d.Name, name)
		}

		source, ok := lookup(command.ImageFrom)
		if !ok {
			return fmt.Errorf("%s: command %q takes its image from %q, which is not a definition", d.Name, name, command.ImageFrom)
		}

		command.Image = source.DefaultImage + ":" + source.DefaultImageVersion
		return nil
	})
}

// EveryCommand is every command the definition declares, keyed the way the
// validation errors name them, such as hooks.pre_create or
// export.all_databases. The commands are copies.
func (d Definition) EveryCommand() map[string]Command {
	return allCommands(d)
}

// ImageSources are the definitions this one takes an image from, sorted. A
// change to one of them changes what this definition runs.
func (d Definition) ImageSources() []string {
	seen := map[string]bool{}
	for _, command := range allCommands(d) {
		if command.ImageFrom != "" {
			seen[command.ImageFrom] = true
		}
	}

	sources := make([]string, 0, len(seen))
	for source := range seen {
		sources = append(sources, source)
	}

	sort.Strings(sources)
	return sources
}

// editCommands calls edit on every command a definition declares, addressed as
// allCommands names them, and keeps what edit changes. allCommands hands back
// copies, which is right for reading them and no use for changing them.
func editCommands(d *Definition, edit func(string, *Command) error) error {
	one := func(name string, command *Command) error {
		if command == nil {
			return nil
		}

		return edit(name, command)
	}

	// only the commands and custom_commands maps are read for an every-database
	// form, the way allCommands reads them, since nothing else may declare one
	inMap := func(prefix string, commands map[string]Command, allDatabases bool) error {
		for name, command := range commands {
			if err := one(prefix+name, &command); err != nil {
				return err
			}

			if allDatabases {
				if err := one(prefix+name+AllDatabasesSuffix, command.AllDatabases); err != nil {
					return err
				}
			}

			commands[name] = command
		}

		return nil
	}

	for name, command := range map[string]*Command{
		"hooks.pre_create":      d.Dokku.Hooks.PreCreate,
		"hooks.post_create":     d.Dokku.Hooks.PostCreate,
		"hooks.ready":           d.Dokku.Hooks.Ready,
		"upgrade.export":        d.Dokku.Upgrade.Export,
		"upgrade.import":        d.Dokku.Upgrade.Import,
		"upgrade.requires":      d.Dokku.Upgrade.Requires,
		"upgrade.check":         d.Dokku.Upgrade.Check,
		ServiceMemoryChangeName: serviceMemoryChange(d),
		DatabasesCreateName:     databasesCommand(d, func(c *Databases) *Command { return c.Create }),
		DatabasesDestroyName:    databasesCommand(d, func(c *Databases) *Command { return c.Destroy }),
		UsersCreateName:         usersCommand(d, func(c *Users) *Command { return c.Create }),
		UsersDestroyName:        usersCommand(d, func(c *Users) *Command { return c.Destroy }),
		UsersChangeName:         usersCommand(d, func(c *Users) *Command { return c.Change }),
	} {
		if err := one(name, command); err != nil {
			return err
		}
	}

	if err := inMap("", d.Dokku.Commands, true); err != nil {
		return err
	}

	if err := inMap("", d.Dokku.CustomCommands, true); err != nil {
		return err
	}

	if err := inMap("triggers.", d.Dokku.Triggers, false); err != nil {
		return err
	}

	if err := inMap("upgrade.from.", d.Dokku.Upgrade.From, false); err != nil {
		return err
	}

	for name, secret := range d.Dokku.Secrets {
		if err := one(SecretChangeName(name), secret.Change); err != nil {
			return err
		}
	}

	return nil
}

func serviceMemoryChange(d *Definition) *Command {
	if d.Dokku.ServiceMemory == nil {
		return nil
	}

	return d.Dokku.ServiceMemory.Change
}

func databasesCommand(d *Definition, pick func(*Databases) *Command) *Command {
	if d.Dokku.Databases == nil {
		return nil
	}

	return pick(d.Dokku.Databases)
}

func usersCommand(d *Definition, pick func(*Users) *Command) *Command {
	if d.Dokku.Users == nil {
		return nil
	}

	return pick(d.Dokku.Users)
}

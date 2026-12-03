package commands

import (
	"fmt"

	"github.com/dokku/dokku-datastore/internal"

	"github.com/josegonzalez/cli-skeleton/command"
	"github.com/posener/complete"
	flag "github.com/spf13/pflag"
)

// CreateDatabaseCommand is the command for creating a database in a service
type CreateDatabaseCommand struct {
	// Meta is the command meta
	command.Meta
	// GlobalFlagCommand is the global flag command
	GlobalFlagCommand
}

// Name returns the name of the command
func (c *CreateDatabaseCommand) Name() string {
	return "create-database"
}

// Synopsis returns the synopsis of the command
func (c *CreateDatabaseCommand) Synopsis() string {
	return "Creates a database in a service"
}

// Help returns the help text for the command
func (c *CreateDatabaseCommand) Help() string {
	return command.CommandHelp(c)
}

// Examples returns the examples for the command
func (c *CreateDatabaseCommand) Examples() []command.Example {
	appName := c.AppName()
	return []command.Example{
		{
			Description: "Creates a database named paintshop in a postgres service named lollipop",
			Command:     fmt.Sprintf("%s %s postgres lollipop paintshop", appName, c.Name()),
		},
	}
}

// Arguments returns the arguments for the command
func (c *CreateDatabaseCommand) Arguments() []command.Argument {
	args := accountArguments("database")
	args = append(args, command.Argument{
		Name:        "database-name",
		Description: "the name of the database to create",
		Optional:    false,
		Type:        command.ArgumentString,
	})
	return args
}

// AutocompleteArgs returns the autocomplete arguments for the command
func (c *CreateDatabaseCommand) AutocompleteArgs() complete.Predictor {
	return complete.PredictSet("postgres")
}

// FlagSet returns the flag set for the command
func (c *CreateDatabaseCommand) FlagSet() *flag.FlagSet {
	f := c.Meta.FlagSet(c.Name(), command.FlagSetClient)
	c.GlobalFlags(f)
	return f
}

// AutocompleteFlags returns the autocomplete flags for the command
func (c *CreateDatabaseCommand) AutocompleteFlags() complete.Flags {
	return command.MergeAutocompleteFlags(
		c.Meta.AutocompleteFlags(command.FlagSetClient),
		c.AutocompleteGlobalFlags(),
	)
}

// Run runs the command
func (c *CreateDatabaseCommand) Run(args []string) int {
	return execute(c, c.Ui, args, c.run)
}

// run runs the command once its flags and arguments are parsed
func (c *CreateDatabaseCommand) run(flags *flag.FlagSet, arguments map[string]command.Argument) int {
	ctx := cancelOnSignal()

	logger := c.Logger(c.Ui)

	datastore, serviceName, code, ok := resolveAccountService(ctx, c, logger, arguments, c.Name())
	if !ok {
		return code
	}

	name := arguments["database-name"].StringValue()
	if name == "" {
		logger.Error(internal.ErrorInput{
			Message: command.CommandErrorText(c),
			Error:   fmt.Errorf("database-name is required"),
		})
		return 1
	}

	if err := internal.CreateDatabase(ctx, internal.AccountInput{
		Datastore:   datastore,
		ServiceName: serviceName,
		Name:        name,
		Logger:      logger,
	}); err != nil {
		logger.Error(internal.ErrorInput{Error: err})
		return 1
	}

	logger.Info(fmt.Sprintf("Database %s created in %s", name, serviceName))
	return 0
}

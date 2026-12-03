package commands

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/dokku/dokku-datastore/internal"
	"github.com/dokku/dokku-datastore/internal/service"

	"github.com/josegonzalez/cli-skeleton/command"
	"github.com/posener/complete"
	flag "github.com/spf13/pflag"
)

// EnterCommand is the command for entering a service
type EnterCommand struct {
	// Meta is the command meta
	command.Meta
	// GlobalFlagCommand is the global flag command
	GlobalFlagCommand
}

// Name returns the name of the command
func (c *EnterCommand) Name() string {
	return "enter"
}

// Synopsis returns the synopsis of the command
func (c *EnterCommand) Synopsis() string {
	return "Enters a service or runs a command in it"
}

// Help returns the help text for the command
func (c *EnterCommand) Help() string {
	return command.CommandHelp(c)
}

// Examples returns the examples for the command
func (c *EnterCommand) Examples() []command.Example {
	appName := c.AppName()
	return []command.Example{
		{
			Description: "Enters a redis service named test",
			Command:     fmt.Sprintf("%s %s redis test", appName, c.Name()),
		},
		{
			Description: "Runs a command in a redis service named test",
			Command:     fmt.Sprintf("%s %s redis test redis-cli --version", appName, c.Name()),
		},
	}
}

// Arguments returns the arguments for the command
func (c *EnterCommand) Arguments() []command.Argument {
	args := []command.Argument{}
	args = append(args, command.Argument{
		Name:        "datastore-type",
		Description: "the type of datastore to enter",
		Optional:    false,
		Type:        command.ArgumentString,
	})
	args = append(args, command.Argument{
		Name:        "service-name",
		Description: "the name of the service to enter",
		Optional:    false,
		Type:        command.ArgumentString,
	})
	args = append(args, command.Argument{
		Name:        "command",
		Description: "the command to run in the service container, a shell when omitted",
		Optional:    true,
		Type:        command.ArgumentList,
	})
	return args
}

// AutocompleteArgs returns the autocomplete arguments for the command
func (c *EnterCommand) AutocompleteArgs() complete.Predictor {
	return complete.PredictSet("redis")
}

// FlagSet returns the flag set for the command
func (c *EnterCommand) FlagSet() *flag.FlagSet {
	f := c.Meta.FlagSet(c.Name(), command.FlagSetClient)
	c.GlobalFlags(f)

	// flags are only read before the datastore type: everything after the
	// service name belongs to the command run in the container
	f.SetInterspersed(false)
	return f
}

// containerCommand is the command to run in the service container. A caller
// may fence it off with a leading --, which flag parsing keeps once it stops
// at the first argument, so that is dropped rather than run.
func containerCommand(arguments map[string]command.Argument) []string {
	containerCommand := arguments["command"].ListValue()
	if len(containerCommand) > 0 && containerCommand[0] == "--" {
		return containerCommand[1:]
	}

	return containerCommand
}

// AutocompleteFlags returns the autocomplete flags for the command
func (c *EnterCommand) AutocompleteFlags() complete.Flags {
	return command.MergeAutocompleteFlags(
		c.Meta.AutocompleteFlags(command.FlagSetClient),
		c.AutocompleteGlobalFlags(),
		complete.Flags{},
	)
}

// Run runs the command
func (c *EnterCommand) Run(args []string) int {
	return execute(c, c.Ui, args, c.run)
}

// run runs the command once its flags and arguments are parsed
func (c *EnterCommand) run(flags *flag.FlagSet, arguments map[string]command.Argument) int {
	ctx, cancel := context.WithCancel(context.Background())
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGHUP,
		syscall.SIGINT,
		syscall.SIGQUIT,
		syscall.SIGTERM)
	go func() {
		<-signals
		cancel()
	}()

	logger := c.Logger(c.Ui)
	var err error

	datastoreType := arguments["datastore-type"].StringValue()
	if datastoreType == "" {
		logger.Error(internal.ErrorInput{
			Message: command.CommandErrorText(c),
			Error:   fmt.Errorf("datastore type is required"),
		})
		return 1
	}

	datastore, ok := lookupDatastore(logger, datastoreType)
	if !ok {
		return 1
	}

	serviceName := arguments["service-name"].StringValue()
	if serviceName == "" {
		logger.Error(internal.ErrorInput{
			Message: command.CommandErrorText(c),
			Error:   service.ErrMissingServiceName,
		})
		return 1
	}

	if err := service.ValidateServiceName(serviceName); err != nil {
		logger.Error(internal.ErrorInput{
			Error: err,
		})
		return 1
	}

	// a service runs the definition it was created with, which for a datastore
	// split by major version is not always the newest one
	datastore, unresolved := datastore.ForService(serviceName)
	if unresolved != nil {
		logger.Error(internal.ErrorInput{Error: unresolved})
		return 1
	}

	if !service.Exists(ctx, datastore, serviceName) {
		logger.Error(internal.ErrorInput{
			Error: fmt.Errorf("service %s does not exist", serviceName),
		})
		return 1
	}

	err = internal.EnterService(ctx, internal.EnterServiceInput{
		Datastore:   datastore,
		ServiceName: serviceName,
		Command:     containerCommand(arguments),
	})
	if err != nil {
		logger.Error(internal.ErrorInput{
			Error: err,
		})
		return 1
	}

	return 0
}

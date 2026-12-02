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

// RestartCommand is the command for restarting a service
type RestartCommand struct {
	// Meta is the command meta
	command.Meta
	// GlobalFlagCommand is the global flag command
	GlobalFlagCommand
	// AmbassadorImageFlagCommand is the ambassador image flag command
	AmbassadorImageFlagCommand
}

// Name returns the name of the command
func (c *RestartCommand) Name() string {
	return "restart"
}

// Synopsis returns the synopsis of the command
func (c *RestartCommand) Synopsis() string {
	return "Restarts a service"
}

// Help returns the help text for the command
func (c *RestartCommand) Help() string {
	return command.CommandHelp(c)
}

// Examples returns the examples for the command
func (c *RestartCommand) Examples() []command.Example {
	appName := c.AppName()
	return []command.Example{
		{
			Description: "Restarts a redis service named test",
			Command:     fmt.Sprintf("%s %s redis test", appName, c.Name()),
		},
	}
}

// Arguments returns the arguments for the command
func (c *RestartCommand) Arguments() []command.Argument {
	args := []command.Argument{}
	args = append(args, command.Argument{
		Name:        "datastore-type",
		Description: "the type of datastore to restart the service",
		Optional:    false,
		Type:        command.ArgumentString,
	})
	args = append(args, command.Argument{
		Name:        "service-name",
		Description: "the name of the service to restart",
		Optional:    false,
		Type:        command.ArgumentString,
	})
	return args
}

// AutocompleteArgs returns the autocomplete arguments for the command
func (c *RestartCommand) AutocompleteArgs() complete.Predictor {
	return complete.PredictSet("redis")
}

// FlagSet returns the flag set for the command
func (c *RestartCommand) FlagSet() *flag.FlagSet {
	f := c.Meta.FlagSet(c.Name(), command.FlagSetClient)
	c.GlobalFlags(f)
	c.AmbassadorImageFlags(f)
	return f
}

// AutocompleteFlags returns the autocomplete flags for the command
func (c *RestartCommand) AutocompleteFlags() complete.Flags {
	return command.MergeAutocompleteFlags(
		c.Meta.AutocompleteFlags(command.FlagSetClient),
		c.AutocompleteGlobalFlags(),
		c.AutocompleteAmbassadorImageFlags(),
		complete.Flags{},
	)
}

// Run runs the command
func (c *RestartCommand) Run(args []string) int {
	return execute(c, c.Ui, args, c.run)
}

// run runs the command once its flags and arguments are parsed
func (c *RestartCommand) run(flags *flag.FlagSet, arguments map[string]command.Argument) int {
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
	if err := c.ApplyAmbassadorImage(); err != nil {
		logger.Error(internal.ErrorInput{Error: err})
		return 1
	}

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

	err = service.PauseServiceContainer(ctx, service.PauseServiceContainerInput{
		Datastore:   datastore,
		ServiceName: serviceName,
	})
	if err != nil {
		logger.Error(internal.ErrorInput{
			Error: err,
		})
		return 1
	}

	err = service.Start(ctx, service.StartInput{
		Datastore:   datastore,
		ServiceName: serviceName,
	})
	if err != nil {
		logger.Error(internal.ErrorInput{
			Error: err,
		})
		return 1
	}

	// a container that exists is not a datastore that answers, and the caller
	// asked for a service it can use
	if err := internal.WaitForService(ctx, internal.WaitForServiceInput{
		Datastore:   datastore,
		ServiceName: serviceName,
		Logger:      logger,
	}); err != nil {
		logger.Error(internal.ErrorInput{
			Error: err,
		})
		return 1
	}

	logger.Info(fmt.Sprintf("Service %s restarted", serviceName))

	return 0
}

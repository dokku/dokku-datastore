package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/dokku/dokku-datastore/internal"
	"github.com/dokku/dokku-datastore/internal/service"

	"github.com/josegonzalez/cli-skeleton/command"
	"github.com/posener/complete"
	flag "github.com/spf13/pflag"
)

// ImportCommand is the command for unexposing a service
type ImportCommand struct {
	// Meta is the command meta
	command.Meta
	// GlobalFlagCommand is the global flag command
	GlobalFlagCommand

	// file is a path on the dokku host to import instead of stdin
	file string
	// allDatabases loads a dump of every database in the service
	allDatabases bool
	// database is the database to import into in place of the service's own
	database string
}

// Name returns the name of the command
func (c *ImportCommand) Name() string {
	return "import"
}

// Synopsis returns the synopsis of the command
func (c *ImportCommand) Synopsis() string {
	return "Imports data into a service from stdin or a file"
}

// Help returns the help text for the command
func (c *ImportCommand) Help() string {
	return command.CommandHelp(c)
}

// Examples returns the examples for the command
func (c *ImportCommand) Examples() []command.Example {
	appName := c.AppName()
	return []command.Example{
		{
			Description: "Imports into a redis service named test",
			Command:     fmt.Sprintf("%s %s redis test", appName, c.Name()),
		},
		{
			Description: "Imports a file on the dokku host into a redis service",
			Command:     fmt.Sprintf("%s %s redis test --file /var/lib/dokku/data/storage/data.dump", appName, c.Name()),
		},
		{
			Description: "Imports into a mysql service named test with a larger packet size",
			Command:     fmt.Sprintf("%s %s mysql test -- --max-allowed-packet=1G", appName, c.Name()),
		},
		{
			Description: "Imports a dump of every database into a postgres service",
			Command:     fmt.Sprintf("%s %s postgres test --all-databases", appName, c.Name()),
		},
	}
}

// Arguments returns the arguments for the command
func (c *ImportCommand) Arguments() []command.Argument {
	args := []command.Argument{}
	args = append(args, command.Argument{
		Name:        "datastore-type",
		Description: "the type of datastore to import into",
		Optional:    false,
		Type:        command.ArgumentString,
	})
	args = append(args, command.Argument{
		Name:        "service-name",
		Description: "the name of the service to import into",
		Optional:    false,
		Type:        command.ArgumentString,
	})
	return args
}

// AutocompleteArgs returns the autocomplete arguments for the command
func (c *ImportCommand) AutocompleteArgs() complete.Predictor {
	return complete.PredictSet("redis")
}

// FlagSet returns the flag set for the command
func (c *ImportCommand) FlagSet() *flag.FlagSet {
	f := c.Meta.FlagSet(c.Name(), command.FlagSetClient)
	c.GlobalFlags(f)
	f.StringVarP(&c.file, "file", "f", "", "a file on the dokku host to import instead of reading stdin")
	f.BoolVar(&c.allDatabases, "all-databases", false, "load a dump of every database in the service, as written by export --all-databases or backup --all-databases")
	f.StringVar(&c.database, "database", "", "the database in the service to import into, in place of the one named for the service")
	return f
}

// AutocompleteFlags returns the autocomplete flags for the command
func (c *ImportCommand) AutocompleteFlags() complete.Flags {
	return command.MergeAutocompleteFlags(
		c.Meta.AutocompleteFlags(command.FlagSetClient),
		c.AutocompleteGlobalFlags(),
		complete.Flags{
			"--file":          complete.PredictFiles("*"),
			"--all-databases": complete.PredictNothing,
			"--database":      complete.PredictAnything,
		},
	)
}

// Run runs the command
func (c *ImportCommand) Run(args []string) int {
	return executeRaw(c, args, c.run)
}

// run runs the command once its flags are parsed. It checks its positional
// arguments itself.
func (c *ImportCommand) run(flags *flag.FlagSet, _ map[string]command.Argument) int {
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

	positional, extraArgs := splitExtraArgs(flags.Args(), flags.ArgsLenAtDash())
	arguments, err := internal.ParseArguments(positional, c.Arguments())
	if err != nil {
		logger.Error(internal.ErrorInput{
			Message: command.CommandErrorText(c),
			Error:   err,
		})
		return argumentsExitCode(err)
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

	if code, unimplemented := requireImplemented(datastore, "import"); unimplemented {
		return code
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

	if code, refused := refuseAllDatabases(logger, datastore, c.allDatabases); refused {
		return code
	}

	reader, err := importSource(c.file, os.Stdin)
	if err != nil {
		logger.Error(internal.ErrorInput{Error: err})
		return 1
	}
	defer reader.Close() //nolint:errcheck

	if err := datastore.ImportService(ctx, service.ImportServiceInput{
		Datastore:    datastore,
		Reader:       reader,
		ServiceName:  serviceName,
		ExtraArgs:    extraArgs,
		AllDatabases: c.allDatabases,
		Database:     c.database,
	}); err != nil {
		logger.Error(internal.ErrorInput{Error: err})
		return 1
	}

	if err := internal.WaitAfterImport(ctx, internal.WaitForServiceInput{
		Datastore:   datastore,
		ServiceName: serviceName,
		Logger:      logger,
	}); err != nil {
		logger.Error(internal.ErrorInput{Error: err})
		return 1
	}

	return 0
}

// importSource is what an import reads from: the file when one is named, and
// stdin otherwise.
//
// The file is opened by this process, so it is a path on the dokku host rather
// than on the machine running ssh. A redirection inside a quoted ssh command is
// never run through a shell there, which is why a dump already on the host has
// to be named instead.
func importSource(path string, stdin *os.File) (io.ReadCloser, error) {
	if path != "" {
		stat, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("unable to read %s on the dokku host: %w", path, err)
		}
		if !stat.Mode().IsRegular() {
			return nil, fmt.Errorf("unable to import %s: not a regular file on the dokku host", path)
		}

		file, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("unable to read %s on the dokku host: %w", path, err)
		}

		return file, nil
	}

	// refuse to truncate the service when nothing was piped in
	stat, err := stdin.Stat()
	if err != nil {
		return nil, fmt.Errorf("unable to inspect stdin: %w", err)
	}
	if stat.Mode()&os.ModeCharDevice != 0 {
		return nil, errors.New("No data provided on stdin.") //nolint:staticcheck // matches the bash datastore plugins
	}

	return io.NopCloser(stdin), nil
}

// DocumentsFlag reports whether a flag is described for a datastore
func (c *ImportCommand) DocumentsFlag(name string, data internal.DocumentationData) bool {
	return documentsAllDatabases(name, data) && documentsDatabase(name, data)
}

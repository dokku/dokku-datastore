package commands

import (
	"io"

	"github.com/dokku/dokku-datastore/internal"
	"github.com/dokku/dokku-datastore/internal/service"

	"github.com/josegonzalez/cli-skeleton/command"
	"github.com/mitchellh/cli"
	flag "github.com/spf13/pflag"
)

// runFunc runs a command once its flags and arguments are parsed, returning
// its exit code. The command reports its own errors.
type runFunc func(flags *flag.FlagSet, arguments map[string]command.Argument) int

// loggedCommand is a command that reports through the global flags' logger
type loggedCommand interface {
	command.Command
	Logger(ui cli.Ui) internal.Ui
}

// parsedCommand is a command whose flag set is kept once the framework has
// parsed it, so that the command can ask which flags were given
type parsedCommand struct {
	command.Command

	// flags is the flag set the framework parsed
	flags *flag.FlagSet

	// arguments replace the command's own when set, for a command that
	// checks its positional arguments itself
	arguments []command.Argument
}

// FlagSet returns the command's flag set, keeping it
func (c *parsedCommand) FlagSet() *flag.FlagSet {
	c.flags = c.Command.FlagSet()
	return c.flags
}

// Arguments returns the arguments the framework checks
func (c *parsedCommand) Arguments() []command.Argument {
	if c.arguments != nil {
		return c.arguments
	}

	return c.Command.Arguments()
}

// Help returns the command's own help
func (c *parsedCommand) Help() string {
	if h, ok := c.Command.(interface{ Help() string }); ok {
		return h.Help()
	}

	return command.CommandHelp(c.Command)
}

// execute runs a command through the framework, which parses its flags and
// arguments and turns a usage error into its exit code. A missing service name
// is reported the way the bash datastore plugins report it, with exit code 1,
// since dokku's plugin tests look for that message.
func execute(c loggedCommand, ui cli.Ui, args []string, run runFunc) int {
	if missingServiceName(c, args) {
		logger := c.Logger(ui)
		logger.Error(internal.ErrorInput{
			Message: command.CommandErrorText(c),
			Error:   service.ErrMissingServiceName,
		})
		return 1
	}

	parsed := &parsedCommand{Command: c}
	return runParsed(parsed, args, run)
}

// executeRaw runs a command that checks its positional arguments itself, as
// one whose arguments change with a flag or that takes extra arguments after
// --. The framework parses only its flags.
func executeRaw(c loggedCommand, args []string, run runFunc) int {
	arguments := []command.Argument{}
	for _, argument := range c.Arguments() {
		argument.Optional = true
		arguments = append(arguments, argument)
	}
	arguments = append(arguments, command.Argument{
		Name:     "extra-arguments",
		Optional: true,
		Type:     command.ArgumentList,
	})

	parsed := &parsedCommand{Command: c, arguments: arguments}
	return runParsed(parsed, args, run)
}

// runParsed runs a command through the framework with its flag set kept
func runParsed(parsed *parsedCommand, args []string, run runFunc) int {
	return command.Execute(parsed, args, func(arguments map[string]command.Argument) error {
		return exitCode(run(parsed.flags, arguments))
	})
}

// missingServiceName reports whether args parse as flags but leave out the
// service name, which is the first missing required argument
func missingServiceName(c command.Command, args []string) bool {
	flags := c.FlagSet()
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	if err := flags.Parse(args); err != nil {
		return false
	}

	return internal.MissingArgument(flags.Args(), c.Arguments()) == internal.ServiceNameArgument
}

// argumentsExitCode is the exit code for arguments a command checked itself
// and found wanting: 1 for a missing service name, as the bash datastore
// plugins exit, and the framework's usage code for anything else
func argumentsExitCode(err error) int {
	if err == service.ErrMissingServiceName {
		return 1
	}

	return command.ExitCodeUsage
}

// exitCode is the error the framework turns into code. The command has
// already reported the problem, so nothing more is printed.
func exitCode(code int) error {
	if code == 0 {
		return nil
	}

	return &command.ExitStatus{Code: code}
}

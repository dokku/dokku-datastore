package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/dokku/dokku-datastore/internal/definition"
	"github.com/dokku/dokku-datastore/internal/hostenv"
	"github.com/dokku/dokku/plugins/common"
)

const (
	// EnabledPluginsProperty names the plugins a service runs
	EnabledPluginsProperty = "enabled-plugins"

	// AllPlugins is the enabled-plugins value that runs every plugin the image
	// ships, which is what a service made before there was a setting runs
	AllPlugins = "all"
)

// EnabledPlugins is the enabled-plugins value a service has: all, or the
// plugins it runs, comma separated. A service made before its definition
// chose plugins has no file, and runs every plugin. A definition that does
// not choose them has no value at all.
func EnabledPlugins(s *Datastore, serviceName string) string {
	if s.Definition.Dokku.Plugins == nil {
		return ""
	}

	filename := Files(s, serviceName).EnabledPlugins
	if _, err := os.Stat(filename); errors.Is(err, fs.ErrNotExist) {
		return AllPlugins
	}

	return common.ReadFirstLine(filename)
}

// DefaultEnabledPlugins are the plugins a new service runs, comma separated,
// and empty for a definition that does not choose them
func DefaultEnabledPlugins(d definition.Definition) string {
	if d.Dokku.Plugins == nil {
		return ""
	}

	return strings.Join(d.Dokku.Plugins.Enabled, ",")
}

// ResolveEnabledPlugins is the enabled-plugins value a service is given for
// one asked for: the definition's default list when nothing is asked for, and
// otherwise the value itself
func ResolveEnabledPlugins(d definition.Definition, value string) string {
	if value == "" {
		return DefaultEnabledPlugins(d)
	}

	return value
}

// ValidateEnabledPlugins reports whether a value is one the enabled-plugins
// setting takes for a definition: empty for the default list, all, or a
// comma-separated list of plugin names
func ValidateEnabledPlugins(d definition.Definition, value string) error {
	if d.Dokku.Plugins == nil {
		return fmt.Errorf("the %s datastore has no plugins for %s to choose", d.Dokku.Plugin, EnabledPluginsProperty)
	}

	if value == "" || value == AllPlugins {
		return nil
	}

	seen := map[string]bool{}
	for _, plugin := range strings.Split(value, ",") {
		if plugin == AllPlugins {
			return fmt.Errorf("invalid %s value %q, %s cannot be listed beside other plugins", EnabledPluginsProperty, value, AllPlugins)
		}
		if !definition.IsPluginName(plugin) {
			return fmt.Errorf("invalid %s value %q, %q is not the name of a plugin", EnabledPluginsProperty, value, plugin)
		}
		if seen[plugin] {
			return fmt.Errorf("invalid %s value %q, %s is listed more than once", EnabledPluginsProperty, value, plugin)
		}
		seen[plugin] = true
	}

	return nil
}

// TemplateEnabledPlugins are the plugins a service with an enabled-plugins
// value runs, as templates are given them: space separated, and empty when it
// runs every plugin
func TemplateEnabledPlugins(d definition.Definition, enabled string) string {
	if d.Dokku.Plugins == nil || enabled == AllPlugins {
		return ""
	}

	return strings.Join(slices.DeleteFunc(strings.Split(enabled, ","), func(plugin string) bool {
		return plugin == ""
	}), " ")
}

// WriteEnabledPlugins stores a service's enabled-plugins value
func WriteEnabledPlugins(s *Datastore, serviceName string, value string) error {
	filename := Files(s, serviceName).EnabledPlugins
	err := common.WriteStringToFile(common.WriteStringToFileInput{
		Content:   value,
		Filename:  filename,
		GroupName: hostenv.SystemGroup(),
		Mode:      0644,
		Username:  hostenv.SystemUser(),
	})
	if err != nil {
		return fmt.Errorf("failed to write the enabled plugins to %s: %w", filename, err)
	}

	return nil
}

package service

import (
	"os"
	"strings"
	"testing"
)

// A service made before opensearch chose its plugins has no file, and runs
// every plugin. A value written is read back as it was written.
func TestEnabledPluginsReadsAMissingFileAsEveryPlugin(t *testing.T) {
	opensearch := datastoreNamed(t, "opensearch")
	withServiceRoot(t, opensearch, "lollipop")

	if actual := EnabledPlugins(opensearch, "lollipop"); actual != AllPlugins {
		t.Errorf("expected a service with no file to run every plugin, got %q", actual)
	}

	if err := WriteEnabledPlugins(opensearch, "lollipop", "opensearch-knn,opensearch-security"); err != nil {
		t.Fatalf("failed to write the plugins: %s", err)
	}
	if _, err := os.Stat(Files(opensearch, "lollipop").EnabledPlugins); err != nil {
		t.Fatalf("expected the plugins to be written: %s", err)
	}
	if actual := EnabledPlugins(opensearch, "lollipop"); actual != "opensearch-knn,opensearch-security" {
		t.Errorf("expected the plugins as they were written, got %q", actual)
	}

	// a datastore that does not choose its plugins has no value at all
	redis := datastoreNamed(t, "redis")
	if actual := EnabledPlugins(redis, "lollipop"); actual != "" {
		t.Errorf("expected redis to have no enabled plugins, got %q", actual)
	}
}

// Nothing asked for is the definition's default list, written out in full so
// that a later release changing the list leaves the service as it was
func TestResolveEnabledPlugins(t *testing.T) {
	opensearch := datastoreNamed(t, "opensearch").Definition
	defaults := strings.Join(opensearch.Dokku.Plugins.Enabled, ",")

	if actual := ResolveEnabledPlugins(opensearch, ""); actual != defaults {
		t.Errorf("expected the default list, got %q", actual)
	}
	if !strings.Contains(defaults, "opensearch-security") || strings.Contains(defaults, "opensearch-ml") {
		t.Errorf("expected the default list to keep security and leave ml out, got %q", defaults)
	}

	for _, value := range []string{AllPlugins, "opensearch-knn"} {
		if actual := ResolveEnabledPlugins(opensearch, value); actual != value {
			t.Errorf("expected %q to be kept, got %q", value, actual)
		}
	}
}

// Templates are given the plugins space separated, and nothing at all for a
// service that runs every plugin, which the start script reads as removing
// none
func TestTemplateEnabledPlugins(t *testing.T) {
	opensearch := datastoreNamed(t, "opensearch").Definition

	if actual := TemplateEnabledPlugins(opensearch, "opensearch-knn,opensearch-ml"); actual != "opensearch-knn opensearch-ml" {
		t.Errorf("expected the plugins space separated, got %q", actual)
	}
	if actual := TemplateEnabledPlugins(opensearch, AllPlugins); actual != "" {
		t.Errorf("expected every plugin to run, got %q", actual)
	}
	if actual := TemplateEnabledPlugins(datastoreNamed(t, "redis").Definition, "opensearch-knn"); actual != "" {
		t.Errorf("expected redis to choose no plugins, got %q", actual)
	}
}

// Any plugin name may be listed, since the image decides which there are, but
// not one the start script would read as a path or a list, all stands alone,
// and a datastore that does not choose its plugins refuses the setting
func TestValidateEnabledPlugins(t *testing.T) {
	opensearch := datastoreNamed(t, "opensearch").Definition
	for _, value := range []string{"", AllPlugins, "opensearch-ml", "opensearch-ml,opensearch-skills", "opensearch-security"} {
		if err := ValidateEnabledPlugins(opensearch, value); err != nil {
			t.Errorf("expected %q to be accepted, got %s", value, err)
		}
	}

	for value, message := range map[string]string{
		"opensearch-ml,":                  "is not the name of a plugin",
		"../opensearch-ml":                "is not the name of a plugin",
		"opensearch-ml opensearch-skills": "is not the name of a plugin",
		"all,opensearch-ml":               "cannot be listed beside other plugins",
		"opensearch-ml,opensearch-ml":     "is listed more than once",
	} {
		err := ValidateEnabledPlugins(opensearch, value)
		if err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("expected %q to be refused with %q, got %v", value, message, err)
		}
	}

	if err := ValidateEnabledPlugins(datastoreNamed(t, "redis").Definition, ""); err == nil || !strings.Contains(err.Error(), "has no plugins") {
		t.Errorf("expected redis to refuse the setting, got %v", err)
	}
}

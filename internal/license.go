package internal

import (
	"fmt"
	"strings"

	"github.com/dokku/dokku-datastore/internal/definition"
)

// LicenseNotice is what a user is told when making a service, or moving one
// onto a definition, accepts the license the datastore's image runs under: what
// the license is called, what it allows and where to read it. The action is
// what accepts it, such as creating or upgrading. A definition with no license
// has nothing to say.
func LicenseNotice(d definition.Definition, action string, serviceName string) []string {
	license := d.Dokku.License
	if license == nil {
		return nil
	}

	lines := []string{fmt.Sprintf("%s runs under the %s, which %s %s accepts", d.Dokku.Title, license.Name, action, serviceName)}
	for _, line := range strings.Split(strings.TrimSpace(license.Notice), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}

	return append(lines, "Read it in full at "+license.URL)
}

// LicenseChanges reports whether moving a service from one definition onto
// another has it run under a license it did not already run under, which is
// when the user is told of it again
func LicenseChanges(from definition.Definition, to definition.Definition) bool {
	if to.Dokku.License == nil {
		return false
	}

	return from.Dokku.License == nil || *from.Dokku.License != *to.Dokku.License
}

// noticeLicense tells the user what is accepted. It is a warning, so that it is
// shown however quiet the command was asked to be: the terms are accepted
// either way. A caller with nowhere to report to, such as a test, is told
// nothing
func noticeLicense(logger Ui, lines []string) {
	if logger.Ui == nil && logger.Format != "json" {
		return
	}

	for _, line := range lines {
		logger.Warn(WarnInput{Warning: line})
	}
}

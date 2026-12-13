package internal

import (
	"reflect"
	"strings"
	"testing"

	"github.com/dokku/dokku-datastore/internal/definition"
)

func licensed(license *definition.License) definition.Definition {
	return definition.Definition{Dokku: definition.Dokku{Title: "Thing", License: license}}
}

// The user is told what the license is called, what it allows and where to read
// it, a line at a time, and nothing for a datastore whose image asks for nothing.
func TestLicenseNotice(t *testing.T) {
	license := &definition.License{
		Name:   "Thing EULA",
		URL:    "https://thing.example/eula",
		Notice: "Things only.\n  Nothing else.\n",
	}

	expected := []string{
		"Thing runs under the Thing EULA, which creating lollipop accepts",
		"Things only.",
		"Nothing else.",
		"Read it in full at https://thing.example/eula",
	}
	if actual := LicenseNotice(licensed(license), "creating", "lollipop"); !reflect.DeepEqual(actual, expected) {
		t.Errorf("expected %q, got %q", expected, actual)
	}

	bare := &definition.License{Name: "Thing EULA", URL: "https://thing.example/eula"}
	expected = []string{
		"Thing runs under the Thing EULA, which upgrading lollipop accepts",
		"Read it in full at https://thing.example/eula",
	}
	if actual := LicenseNotice(licensed(bare), "upgrading", "lollipop"); !reflect.DeepEqual(actual, expected) {
		t.Errorf("expected %q, got %q", expected, actual)
	}

	if actual := LicenseNotice(licensed(nil), "creating", "lollipop"); actual != nil {
		t.Errorf("expected nothing for a datastore with no license, got %q", actual)
	}
}

// A service already running under a license accepted it when it was made, so an
// upgrade only tells the user again when it lands on terms it did not run under.
func TestLicenseChanges(t *testing.T) {
	eula := &definition.License{Name: "Thing EULA", URL: "https://thing.example/eula"}
	revised := &definition.License{Name: "Thing EULA", URL: "https://thing.example/eula-2"}

	tests := []struct {
		name     string
		from     *definition.License
		to       *definition.License
		expected bool
	}{
		{name: "neither", expected: false},
		{name: "the same license", from: eula, to: &definition.License{Name: "Thing EULA", URL: "https://thing.example/eula"}, expected: false},
		{name: "onto a license", to: eula, expected: true},
		{name: "onto another license", from: eula, to: revised, expected: true},
		{name: "off a license", from: eula, expected: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if actual := LicenseChanges(licensed(test.from), licensed(test.to)); actual != test.expected {
				t.Errorf("expected %t, got %t", test.expected, actual)
			}
		})
	}
}

// The terms are accepted however quiet the command was asked to be, so the
// notice is shown however quiet it is too.
func TestNoticeLicenseIsShownWhenQuiet(t *testing.T) {
	ui, mock, _, _ := testUi("text", true)

	noticeLicense(ui, []string{"Thing runs under the Thing EULA, which creating lollipop accepts"})

	if output := mock.ErrorWriter.String(); !strings.Contains(output, "Thing EULA") {
		t.Errorf("expected the notice to be shown however quiet, got %q", output)
	}
}

// A caller with nowhere to report to is told nothing rather than panicking.
func TestNoticeLicenseWithNoUi(t *testing.T) {
	noticeLicense(Ui{}, []string{"anything"})
}

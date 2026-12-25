package definition

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"text/template"
)

// Scope is what a definition's templates are rendered against. Nothing in it is
// computed by a template: it is assembled in Go from the service's files on disk
// and the datastore's own metadata, so that a value four things read off disk
// cannot differ between them.
type Scope struct {
	// identity
	ServiceName   string
	ContainerName string
	Host          string
	Database      string
	Plugin        string
	Title         string
	Variable      string

	// the account a template is rendered for. Database above is the database
	// it addresses, and DefaultDatabase the one named for the service, which
	// is the same unless a link or a command named another. Username and
	// Password are the account, and DefaultUsername the one the service was
	// created with. A dsn leaves out what is the default, so that a url made
	// before a service could hold more than one of each is the url it has now.
	DefaultDatabase string
	Username        string
	Password        string
	DefaultUsername string

	// image
	Image        string
	ImageVersion string
	TaggedImage  string

	// paths. ServiceRoot is what the tool reads; HostRoot is what dockerd sees.
	// They differ on a docker-in-docker install, which is why bind sources must
	// use HostRoot and hook scripts must use ServiceRoot.
	ServiceRoot string
	HostRoot    string

	// Target is the container path each of the service's volumes is mounted
	// at, keyed by the volume's source relative to the service root: the
	// definition's own, unless the service's volume-targets property moved it.
	// A definition that names one of its volumes' paths anywhere else reads it
	// from here, so that moving the volume moves the path too. A key with a
	// slash or a dot in it is read with {{ index .Target "data/grafana" }}.
	Target map[string]string

	// values
	Secret         map[string]string
	Port           map[string]int
	Scheme         string
	Memory         string
	ServiceMemory  string
	ShmSize        string
	InitialNetwork string

	// EnabledPlugins are the plugins the service runs, space separated, and
	// empty when it runs every one its image ships
	EnabledPlugins string

	// LogDriver and LogOptions are the docker logging a container is made
	// with, already resolved. Empty means the daemon's own default, which is
	// what every container had before there was anything to say here.
	LogDriver  string
	LogOptions map[string]string

	// Labels are the docker labels the service was given beyond the plugin's
	// own. Empty for one given none.
	Labels map[string]string

	// Publish are the docker --publish specs a service exposed directly
	// publishes its ports with, already rendered. Empty for one that is not
	// exposed, or that is exposed through an ambassador.
	Publish []string

	// ExposedAddress is the host:port clients off the host reach an exposed
	// service at, for a datastore that has to tell them. Only the service's own
	// container is given it, and only when the definition has a port with an
	// x-exposed-target. Empty for a service that is not exposed.
	ExposedAddress string

	// RestartPolicy is the docker restart policy a container is made with, as
	// the service set it. Empty means the default, which the renderer applies.
	RestartPolicy string

	// Mounts are the docker -v arguments for the mounts the service was given
	// beyond the definition's own, already rendered. They follow the
	// definition's volumes, so one may sit inside a directory those mount.
	Mounts []string

	// VolumeMounts are the mounts the service was given that docker's -v
	// cannot express, a docker volume mounted from a subpath within it. They
	// are handed to docker's --mount instead, and follow the ones above.
	VolumeMounts []VolumeMount

	// Args are the positional arguments of an extra subcommand.
	Args map[string]string

	// PreviousData is the directory, relative to the service root, an upgrade
	// moved the service's old data to. Only an upgrade's own steps are given
	// it, and nothing else may name it.
	PreviousData string

	// NewSecret is the value a secret is being changed to, while .Secret still
	// holds the one in use. Only a secret's change command is given it, and
	// nothing else may name it.
	NewSecret string
}

// templateFuncs are the functions a definition may call. Deliberately tiny:
// sprig's full map exposes env and expandenv, and a definition is a file a plugin
// checkout may override, so a third-party definition must not be able to
// interpolate a host credential into a connection string.
var templateFuncs = template.FuncMap{
	// urlescape percent-encodes a value for a url userinfo field, so a password
	// containing a colon or an at sign cannot reshape the dsn
	"urlescape": url.QueryEscape,

	// fields splits a space separated argument, such as the users a database
	// is granted to, so that a command run without a shell can still act on
	// each of them. It reads nothing but the value it is given.
	"fields": strings.Fields,
}

// Render fills one template in against a scope.
//
// text/template, never html/template. Contextual escaping would rewrite a
// password containing an ampersand or a quote on its way into a connection
// string, and emits the sentinel ZgotmplZ for a substitution it decides is an
// unsafe url, so a perfectly good dsn can render as that literal string.
func Render(body string, scope Scope) (string, error) {
	parsed, err := template.New("definition").Funcs(templateFuncs).Option("missingkey=error").Parse(body)
	if err != nil {
		return "", fmt.Errorf("unable to parse template %q: %w", body, err)
	}

	rendered := bytes.Buffer{}
	if err := parsed.Execute(&rendered, scope); err != nil {
		return "", fmt.Errorf("unable to render template %q: %w", body, err)
	}

	return rendered.String(), nil
}

// RenderAll fills in a list of templates, dropping any that render empty. An
// element that renders to nothing is an element the bash plugins guarded with
// [[ -n "$X" ]], so dropping it is what reproduces their behaviour.
func RenderAll(bodies []string, scope Scope) ([]string, error) {
	rendered := make([]string, 0, len(bodies))
	for _, body := range bodies {
		value, err := Render(body, scope)
		if err != nil {
			return nil, err
		}

		if value == "" {
			continue
		}

		rendered = append(rendered, value)
	}

	return rendered, nil
}

// TemplateNames returns the scope fields a template refers to, so that a
// definition naming a field that does not exist fails at load rather than at
// create time.
func TemplateNames(body string) []string {
	names := []string{}
	for _, fragment := range strings.Split(body, "{{") {
		field, _, found := strings.Cut(fragment, "}}")
		if !found {
			continue
		}

		field = strings.TrimSpace(field)
		if strings.HasPrefix(field, ".") {
			names = append(names, field)
		}
	}

	return names
}

// VolumeMount is a docker volume mounted from a subpath within it, which only
// docker's --mount and compose's long volume syntax can say.
type VolumeMount struct {
	// Source is the name of the docker volume
	Source string

	// Target is where the subpath appears inside the container
	Target string

	// Subpath is the directory within the volume that is mounted
	Subpath string

	// Readonly mounts the subpath read only
	Readonly bool

	// NoCopy leaves the image's content at the target out of a new volume
	NoCopy bool
}

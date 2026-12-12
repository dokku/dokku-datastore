package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dokku/docker-port-forward/portforward"
	"github.com/dokku/dokku-datastore/internal/definition"
)

func TestValidateServiceName(t *testing.T) {
	tests := []struct {
		name        string
		serviceName string
		expectedErr error
	}{
		{
			name:        "empty name",
			serviceName: "",
			expectedErr: ErrMissingServiceName,
		},
		{
			name:        "name with a period",
			serviceName: "d.erp",
			expectedErr: ErrInvalidServiceName,
		},
		{
			name:        "name with a space",
			serviceName: "my service",
			expectedErr: ErrInvalidServiceName,
		},
		{
			name:        "simple name",
			serviceName: "lollipop",
		},
		{
			name:        "name with dashes",
			serviceName: "service-with-dashes",
		},
		{
			name:        "name with underscores",
			serviceName: "service_with_underscores",
		},
		{
			name:        "name with digits",
			serviceName: "redis2",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateServiceName(test.serviceName)
			if test.expectedErr == nil {
				if err != nil {
					t.Fatalf("expected no error, got %q", err)
				}
				return
			}

			if !errors.Is(err, test.expectedErr) {
				t.Errorf("expected error %q, got %q", test.expectedErr, err)
			}
		})
	}
}

// The message is what someone with a refused name reads to find a name that
// works, so it has to name every character the validation accepts.
func TestInvalidServiceNameMessageNamesEveryValidCharacter(t *testing.T) {
	expected := "Please specify a valid name for the service. Valid characters are: [A-Za-z0-9_-]+"
	if InvalidServiceNameMessage != expected {
		t.Errorf("expected %q, got %q", expected, InvalidServiceNameMessage)
	}

	if err := ValidateServiceName("service-with_both"); err != nil {
		t.Errorf("expected a name using the dash and the underscore to be valid, got %q", err)
	}
}

func TestSanitizeDatabaseName(t *testing.T) {
	tests := map[string]string{
		"lollipop":           "lollipop",
		"information-schema": "information_schema",
		"d.erp":              "d_erp",
		"already_fine":       "already_fine",
	}

	for serviceName, expected := range tests {
		if actual := SanitizeDatabaseName(serviceName); actual != expected {
			t.Errorf("expected %s to be given %q, got %q", serviceName, expected, actual)
		}
	}
}

func TestCheckReservedServiceName(t *testing.T) {
	reserving := definition.Definition{Dokku: definition.Dokku{
		Title:         "MySQL",
		ReservedNames: []string{"sys", "mysql", "information_schema"},
	}}

	tests := []struct {
		name        string
		definition  definition.Definition
		serviceName string
		reserved    bool
	}{
		{name: "a reserved name", definition: reserving, serviceName: "mysql", reserved: true},
		{name: "a reserved name in another case", definition: reserving, serviceName: "MySQL", reserved: true},
		{name: "a name whose database is reserved", definition: reserving, serviceName: "information-schema", reserved: true},
		{name: "a name that only starts with a reserved one", definition: reserving, serviceName: "mysql-app"},
		{name: "a name nothing reserves", definition: reserving, serviceName: "lollipop"},
		{name: "a datastore reserving nothing", definition: definition.Definition{}, serviceName: "mysql"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := CheckReservedServiceName(test.definition, test.serviceName)
			if !test.reserved {
				if err != nil {
					t.Fatalf("expected no error, got %q", err)
				}
				return
			}

			if !errors.Is(err, ErrReservedServiceName) {
				t.Fatalf("expected %q, got %v", ErrReservedServiceName, err)
			}
		})
	}
}

// A datastore whose databases are s3 buckets refuses a service whose bucket,
// named after it, s3 would refuse, rather than create a service with no bucket
func TestCheckReservedServiceNameRefusesAnInvalidBucket(t *testing.T) {
	buckets := definition.Definition{Dokku: definition.Dokku{
		Title: "SeaweedFS",
		Databases: &definition.Databases{
			Naming:  definition.DatabaseNamingS3Bucket,
			Create:  &definition.Command{Exec: []string{"create"}},
			Destroy: &definition.Command{Exec: []string{"destroy"}},
		},
	}}

	tests := []struct {
		serviceName string
		refused     bool
	}{
		{serviceName: "ab", refused: true},
		{serviceName: "paint_", refused: true},
		{serviceName: "-paint", refused: true},
		{serviceName: "Paint_Shop"},
		{serviceName: "lollipop"},
	}

	for _, test := range tests {
		t.Run(test.serviceName, func(t *testing.T) {
			err := CheckReservedServiceName(buckets, test.serviceName)
			if !test.refused {
				if err != nil {
					t.Fatalf("expected no error, got %q", err)
				}
				return
			}

			if !errors.Is(err, ErrReservedServiceName) {
				t.Fatalf("expected %q, got %v", ErrReservedServiceName, err)
			}

			if !strings.Contains(err.Error(), "SeaweedFS cannot hold") {
				t.Errorf("expected the error to say the datastore cannot hold the database, got %q", err)
			}
		})
	}

	// a short name is fine for a datastore whose databases are identifiers
	if err := CheckReservedServiceName(definition.Definition{}, "ab"); err != nil {
		t.Errorf("expected no error under the default naming, got %q", err)
	}
}

// A datastore that names a service's account after it, and keeps some starts of
// names for accounts of its own, refuses a service whose account would have
// one, since that account could never be used.
func TestCheckReservedServiceNameRefusesAReservedAccount(t *testing.T) {
	prefixed := definition.Definition{Dokku: definition.Dokku{
		Title: "DocumentDB",
		Users: &definition.Users{
			Default:          "{{ .ServiceName }}",
			ReservedPrefixes: []string{"pg", "citus"},
		},
	}}

	tests := []struct {
		serviceName string
		reserved    bool
	}{
		{serviceName: "pgcache", reserved: true},
		{serviceName: "PGcache", reserved: true},
		{serviceName: "citus-app", reserved: true},
		{serviceName: "app-pg"},
		{serviceName: "lollipop"},
	}

	for _, test := range tests {
		t.Run(test.serviceName, func(t *testing.T) {
			err := CheckReservedServiceName(prefixed, test.serviceName)
			if !test.reserved {
				if err != nil {
					t.Fatalf("expected no error, got %q", err)
				}
				return
			}

			if !errors.Is(err, ErrReservedServiceName) {
				t.Fatalf("expected %q, got %v", ErrReservedServiceName, err)
			}
		})
	}

	// the account is named by the definition, so a service whose account is
	// not named after it is not refused for its name
	fixed := prefixed
	fixed.Dokku.Users = &definition.Users{Default: "app", ReservedPrefixes: []string{"pg"}}
	if err := CheckReservedServiceName(fixed, "pgcache"); err != nil {
		t.Errorf("expected no error for an account not named after the service, got %q", err)
	}

	expected := "service name pgcache would create the account pgcache, whose name DocumentDB reserves for accounts of its own. Account names may not start with: citus, pg"
	if err := CheckReservedServiceName(prefixed, "pgcache"); err == nil || err.Error() != expected {
		t.Errorf("expected %q, got %v", expected, err)
	}
}

// The message is what someone with a refused name reads to pick another, so it
// names the name, the datastore, and every name it reserves in a stable order.
func TestReservedServiceNameMessage(t *testing.T) {
	err := CheckReservedServiceName(definition.Definition{Dokku: definition.Dokku{
		Title:         "MySQL",
		ReservedNames: []string{"sys", "mysql", "information_schema"},
	}}, "mysql")

	expected := "service name mysql is reserved by MySQL for a database of its own. Reserved names are: information_schema, mysql, sys"
	if err == nil || err.Error() != expected {
		t.Errorf("expected %q, got %v", expected, err)
	}
}

// redisDatastore is the datastore the image tests are written against. Redis
// has one definition, so what it pins is unambiguous.
func redisDatastore(t *testing.T) *Datastore {
	t.Helper()

	redis, ok := Datastores["redis"]
	if !ok {
		t.Fatal("expected redis to be registered")
	}

	return redis
}

// writeRecord puts an IMAGE and an IMAGE_VERSION in a service root, writing
// only the halves it is given. The contents go in verbatim, because how a
// partly written or multi line file is read is exactly what is under test.
func writeRecord(t *testing.T, serviceRoot string, image string, imageVersion string) {
	t.Helper()

	files := map[string]string{"IMAGE": image, "IMAGE_VERSION": imageVersion}
	for name, content := range files {
		if content == "" {
			continue
		}

		if err := os.WriteFile(filepath.Join(serviceRoot, name), []byte(content), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}
}

// A service runs what it recorded. The definition's default only stands in for
// a half it did not record, and an override only for a caller that named one -
// which is create and upgrade, and nothing else.
//
// The default version is part of the default image rather than a half that can
// be drawn on alone: a tag belongs to the repository that published it, so
// there is nothing to fall back to for an image the definition does not ship.
func TestImageForService(t *testing.T) {
	redis := redisDatastore(t)
	defaultImage := redis.Definition.DefaultImage
	// read off the definition rather than written out, because an image bump
	// changes it and a copy here would fail every one of them
	defaultVersion := redis.Definition.DefaultImageVersion

	tests := []struct {
		name                 string
		image                string
		imageVersion         string
		imageOverride        string
		imageVersionOverride string
		expected             string
		expectedErr          bool
	}{
		{
			name:         "both halves recorded",
			image:        "redis",
			imageVersion: "8.9.0",
			expected:     "redis:8.9.0",
		},
		{
			// the definition ships no tag for somebody else's repository, and
			// pasting its own on named redis/redis-stack-server:<redis version>,
			// which failed saying an image nobody ever built was missing
			name:        "only a custom image recorded",
			image:       "redis/redis-stack-server",
			expectedErr: true,
		},
		{
			// a service created before the IMAGE file existed recorded only its
			// version, and the definition's image is the one it has been running
			// all along, so this half is still filled in
			name:         "only the version recorded",
			imageVersion: "8.9.0",
			expected:     defaultImage + ":8.9.0",
		},
		{
			name:     "the definition's own image recorded without a version",
			image:    defaultImage,
			expected: defaultImage + ":" + defaultVersion,
		},
		{
			name:     "nothing recorded",
			expected: defaultImage + ":" + defaultVersion,
		},
		{
			name:         "a trailing newline is not part of the version",
			image:        "redis\n",
			imageVersion: "8.9.0\n",
			expected:     "redis:8.9.0",
		},
		{
			// the reader this replaced trimmed the whole file, so a second line
			// ended up inside the reference and docker could not resolve it
			name:         "a second line is ignored",
			image:        "redis\nnonsense\n",
			imageVersion: "8.9.0\nnonsense\n",
			expected:     "redis:8.9.0",
		},
		{
			name:                 "an override beats the record",
			image:                "redis",
			imageVersion:         "8.9.0",
			imageOverride:        "redis/redis-stack-server",
			imageVersionOverride: "7.2.0",
			expected:             "redis/redis-stack-server:7.2.0",
		},
		{
			name:                 "an override beats the default",
			imageVersionOverride: "7.2.0",
			expected:             defaultImage + ":7.2.0",
		},
		{
			// create with --image and no --image-version, which is where the
			// false missing image was reached from
			name:          "a custom image override with no version",
			imageOverride: "redis/redis-stack-server",
			expectedErr:   true,
		},
		{
			name:                 "a custom image override with a version",
			imageOverride:        "redis/redis-stack-server",
			imageVersionOverride: "7.2.0-v10",
			expected:             "redis/redis-stack-server:7.2.0-v10",
		},
		{
			// the version the service already recorded is a version, so an
			// image override alone is only refused where there is none
			name:          "a custom image override over a recorded version",
			imageVersion:  "7.2.0-v10",
			imageOverride: "redis/redis-stack-server",
			expected:      "redis/redis-stack-server:7.2.0-v10",
		},
		{
			name:         "a private registry carries its port, not a tag",
			image:        "registry.example.com:5000/redis",
			imageVersion: "8.9.0",
			expected:     "registry.example.com:5000/redis:8.9.0",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			serviceRoot := withServiceRoot(t, redis, "lollipop")
			writeRecord(t, serviceRoot, test.image, test.imageVersion)

			actual, err := ImageForService(ImageForServiceInput{
				Datastore:            redis,
				ServiceName:          "lollipop",
				ImageOverride:        test.imageOverride,
				ImageVersionOverride: test.imageVersionOverride,
			})
			if test.expectedErr {
				if !errors.Is(err, ErrNoImageVersion) {
					t.Fatalf("expected a refusal, got %q and %v", actual, err)
				}
				return
			}

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}

			if actual != test.expected {
				t.Errorf("expected %q, got %q", test.expected, actual)
			}
		})
	}
}

// There used to be two answers to this question, read out of the same two files
// two different ways, and on a file with a second line they disagreed. One
// resolver now, and this is what keeps it that way.
func TestTaggedImageAgreesWithImageForService(t *testing.T) {
	redis := redisDatastore(t)

	records := []struct {
		name         string
		image        string
		imageVersion string
	}{
		{name: "both halves recorded", image: "redis", imageVersion: "8.9.0"},
		{name: "nothing recorded"},
		{name: "only the version recorded", imageVersion: "8.9.0"},
		{name: "a second line", image: "redis\nnonsense\n", imageVersion: "8.9.0\nnonsense\n"},
	}

	for _, record := range records {
		t.Run(record.name, func(t *testing.T) {
			serviceRoot := withServiceRoot(t, redis, "lollipop")
			writeRecord(t, serviceRoot, record.image, record.imageVersion)

			resolved, err := ImageForService(ImageForServiceInput{
				Datastore:   redis,
				ServiceName: "lollipop",
			})
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}

			if actual := redis.taggedImage("lollipop"); actual != resolved {
				t.Errorf("taggedImage answered %q where ImageForService answered %q", actual, resolved)
			}
		})
	}
}

// What the read paths get for a record nothing can settle. They have nowhere to
// return an error to, so they are handed the repository with an empty tag - a
// reference docker refuses - rather than one it would resolve to latest. The
// verbs are the callers that would run it, and they refuse first.
func TestTaggedImageReportsARecordItCannotSettle(t *testing.T) {
	redis := redisDatastore(t)
	serviceRoot := withServiceRoot(t, redis, "lollipop")
	writeRecord(t, serviceRoot, "redis/redis-stack-server", "")

	if actual := redis.taggedImage("lollipop"); actual != "redis/redis-stack-server:" {
		t.Errorf("expected the recorded repository with no tag, got %q", actual)
	}
}

// An offline verb stops the service and runs a throwaway container against its
// data, so which version it runs is the whole question. A service whose record
// cannot answer is told rather than run at whatever the definition ships now.
func TestAVerbRefusesARecordItCannotSettle(t *testing.T) {
	redis := redisDatastore(t)
	serviceRoot := withServiceRoot(t, redis, "lollipop")
	writeRecord(t, serviceRoot, "redis/redis-stack-server", "")

	err := redis.ExportService(context.Background(), ExportServiceInput{
		ServiceName: "lollipop",
		Writer:      io.Discard,
	})
	if !errors.Is(err, ErrNoImageVersion) {
		t.Fatalf("expected a refusal, got %v", err)
	}

	if !strings.Contains(err.Error(), "lollipop") {
		t.Errorf("expected the refusal to name the service, got %q", err)
	}
}

func TestReadRecordedImage(t *testing.T) {
	redis := redisDatastore(t)

	tests := []struct {
		name                 string
		image                string
		imageVersion         string
		expectedImage        string
		expectedImageVersion string
		expectedComplete     bool
	}{
		{
			name:                 "both halves",
			image:                "redis",
			imageVersion:         "8.9.0",
			expectedImage:        "redis",
			expectedImageVersion: "8.9.0",
			expectedComplete:     true,
		},
		{
			name: "no files at all",
		},
		{
			name:          "an empty version file",
			image:         "redis",
			imageVersion:  "",
			expectedImage: "redis",
		},
		{
			// read as saying nothing, the same as a file that is not there
			name:          "a whitespace only version file",
			image:         "redis",
			imageVersion:  "   \n",
			expectedImage: "redis",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			serviceRoot := withServiceRoot(t, redis, "lollipop")
			writeRecord(t, serviceRoot, test.image, test.imageVersion)

			recorded := ReadRecordedImage(redis, "lollipop")
			if recorded.Image != test.expectedImage {
				t.Errorf("expected image %q, got %q", test.expectedImage, recorded.Image)
			}
			if recorded.ImageVersion != test.expectedImageVersion {
				t.Errorf("expected version %q, got %q", test.expectedImageVersion, recorded.ImageVersion)
			}
			if recorded.Complete() != test.expectedComplete {
				t.Errorf("expected complete %v, got %v", test.expectedComplete, recorded.Complete())
			}
		})
	}
}

// Half a record places a container as surely as none of it does: the missing
// half would come from the definition, which is the drift the record exists to
// stop. This is what Start refuses on, and a gate that only asked whether the
// record was empty would have let these through.
func TestRecordedImageIsIncompleteWithHalfARecord(t *testing.T) {
	tests := []struct {
		name     string
		recorded RecordedImage
		expected bool
	}{
		{name: "both halves", recorded: RecordedImage{Image: "redis", ImageVersion: "8.9.0"}, expected: true},
		{name: "only the image", recorded: RecordedImage{Image: "redis"}},
		{name: "only the version", recorded: RecordedImage{ImageVersion: "8.9.0"}},
		{name: "neither"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if actual := test.recorded.Complete(); actual != test.expected {
				t.Errorf("expected complete %v, got %v", test.expected, actual)
			}
		})
	}
}

func TestRecoveredImage(t *testing.T) {
	tests := []struct {
		name            string
		recorded        RecordedImage
		running         string
		expected        RecordedImage
		expectedChanged bool
	}{
		{
			// the record wins. A container running something else is what Start
			// rebuilds, not a correction to write down
			name:     "a complete record and a container that disagrees",
			recorded: RecordedImage{Image: "redis", ImageVersion: "8.9.0"},
			running:  "redis:8.10.0",
			expected: RecordedImage{Image: "redis", ImageVersion: "8.9.0"},
		},
		{
			name:            "no record and a container",
			running:         "redis:8.9.0",
			expected:        RecordedImage{Image: "redis", ImageVersion: "8.9.0"},
			expectedChanged: true,
		},
		{
			name: "no record and no container",
		},
		{
			name:            "a record missing only the version",
			recorded:        RecordedImage{Image: "redis/redis-stack-server"},
			running:         "redis/redis-stack-server:7.2.0",
			expected:        RecordedImage{Image: "redis/redis-stack-server", ImageVersion: "7.2.0"},
			expectedChanged: true,
		},
		{
			// nothing to split, so nothing is learned rather than a version of ""
			name:     "a container image with no tag",
			running:  "redis",
			expected: RecordedImage{},
		},
		{
			// splitting on the first colon recorded the image as
			// registry.example.com at the version 5000/redis:8.9.0, and every
			// later decision was then made about a host name
			name:            "a container image from a private registry",
			running:         "registry.example.com:5000/redis:8.9.0",
			expected:        RecordedImage{Image: "registry.example.com:5000/redis", ImageVersion: "8.9.0"},
			expectedChanged: true,
		},
		{
			name:     "a container image from a private registry with no tag",
			running:  "registry.example.com:5000/redis",
			expected: RecordedImage{},
		},
		{
			// the colon in sha256: belongs to the digest, so there is no tag to
			// learn rather than one called after the hash
			name:     "a container image pinned by digest",
			running:  "redis@sha256:0000000000000000000000000000000000000000000000000000000000000000",
			expected: RecordedImage{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actual, changed := recoveredImage(test.recorded, test.running)
			if actual != test.expected {
				t.Errorf("expected %+v, got %+v", test.expected, actual)
			}
			if changed != test.expectedChanged {
				t.Errorf("expected changed %v, got %v", test.expectedChanged, changed)
			}
		})
	}
}

// Start runs from the pre-start trigger and dokku restores apps in parallel, so
// two deploys can reach one service at once. A record that is already there is
// never rewritten, which is what keeps a concurrent reader from finding the file
// empty. Read only files stand in for the write that must not happen.
func TestRecoverRecordedImageSkipsAnUnchangedRecord(t *testing.T) {
	redis := redisDatastore(t)
	serviceRoot := withServiceRoot(t, redis, "lollipop")
	writeRecord(t, serviceRoot, "redis", "8.9.0")

	for _, name := range []string{"IMAGE", "IMAGE_VERSION"} {
		filename := filepath.Join(serviceRoot, name)
		if err := os.Chmod(filename, 0444); err != nil {
			t.Fatalf("failed to chmod %s: %v", filename, err)
		}
	}

	recorded, err := RecoverRecordedImage(context.Background(), RecoverRecordedImageInput{
		Datastore:   redis,
		ServiceName: "lollipop",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if recorded.Tagged() != "redis:8.9.0" {
		t.Errorf("expected redis:8.9.0, got %q", recorded.Tagged())
	}

	for name, expected := range map[string]string{"IMAGE": "redis", "IMAGE_VERSION": "8.9.0"} {
		contents, err := os.ReadFile(filepath.Join(serviceRoot, name))
		if err != nil {
			t.Fatalf("failed to read %s: %v", name, err)
		}

		if string(contents) != expected {
			t.Errorf("expected %s to still hold %q, got %q", name, expected, string(contents))
		}
	}
}

// The wording a disabled pull leaves behind is what an operator pastes, and it
// already shipped in two places before it was shared, so it is pinned here.
//
// The actions are the ones the tree actually uses: create, upgrade and start
// name the service image; the rest name a step that runs one of the images the
// plugin runs beside a service, and export stands in for every verb, which
// passes its own name.
// The wording an operator reads when they named an image and no version. The
// sentinel is unwrapped to rather than wrapped, so its own text does not turn up
// in front of the sentence.
func TestNoImageVersionError(t *testing.T) {
	err := NoImageVersionError("redis/redis-stack-server", "redis")

	expected := "redis/redis-stack-server is not the image the redis definition ships, " +
		"so it has no version to fall back on; name one with --image-version"
	if err.Error() != expected {
		t.Errorf("expected:\n%s\ngot:\n%s", expected, err.Error())
	}

	if !errors.Is(err, ErrNoImageVersion) {
		t.Error("expected the refusal to be an ErrNoImageVersion")
	}
}

func TestPullDisabledError(t *testing.T) {
	actions := []string{
		"creation",
		"upgrade",
		"start",
		"port publishing",
		"readiness check",
		"backup",
		"destroy",
		"export",
	}

	for _, action := range actions {
		t.Run(action, func(t *testing.T) {
			err := pullDisabledError("REDIS_DISABLE_PULL environment variable", "redis:8.9.0", "lollipop", action)

			expected := "REDIS_DISABLE_PULL environment variable detected. Not running pull command.\n" +
				"docker image pull redis:8.9.0\n" +
				"lollipop service " + action + " failed"
			if err.Error() != expected {
				t.Errorf("expected:\n%s\ngot:\n%s", expected, err.Error())
			}
		})
	}
}

// Install fetches what a plugin needs before any service exists, so the line
// naming a service and what could not be done to it has nothing to say and is
// left off. This is the wording install warns with and then carries on past.
func TestPullDisabledErrorWithoutAService(t *testing.T) {
	err := pullDisabledError("REDIS_DISABLE_PULL environment variable", "dokku/wait:0.9.3", "", "")

	expected := "REDIS_DISABLE_PULL environment variable detected. Not running pull command.\n" +
		"docker image pull dokku/wait:0.9.3"
	if err.Error() != expected {
		t.Errorf("expected:\n%s\ngot:\n%s", expected, err.Error())
	}
}

// The global property is what an operator is told to set, and it is named over
// the environment variable when both are, since it is the one a host keeps.
func TestPullDisabledBy(t *testing.T) {
	tests := []struct {
		name     string
		global   string
		env      string
		expected string
	}{
		{name: "nothing set", expected: ""},
		{name: "the global property", global: "true", expected: "disable-pull global property"},
		{name: "the environment variable", env: "true", expected: "REDIS_DISABLE_PULL environment variable"},
		{name: "both", global: "true", env: "true", expected: "disable-pull global property"},
		{name: "the global property turned off", global: "false", expected: ""},
		{name: "anything other than true", global: "yes", env: "1", expected: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			redis := redisDatastore(t)
			withServiceRoot(t, redis, "lollipop")
			t.Setenv("DOKKU_LIB_ROOT", DokkuLibRoot)
			t.Setenv("REDIS_DISABLE_PULL", test.env)

			if err := WriteGlobalProperty(redis, DisablePullProperty, test.global); err != nil {
				t.Fatalf("failed to write the global property: %v", err)
			}

			if source := pullDisabledBy(redis); source != test.expected {
				t.Errorf("expected %q, got %q", test.expected, source)
			}
		})
	}
}

// Install is the one caller that carries on past a disabled pull rather than
// refusing, and it tells the two apart with errors.Is. Nothing about the message
// says so, which is why this is pinned separately from the wording.
func TestPullDisabledErrorIsErrPullDisabled(t *testing.T) {
	err := pullDisabledError("REDIS_DISABLE_PULL environment variable", "redis:8.9.0", "lollipop", "start")
	if !errors.Is(err, ErrPullDisabled) {
		t.Error("expected a disabled pull to be recognisable as one")
	}

	if !errors.Is(fmt.Errorf("unable to start lollipop: %w", err), ErrPullDisabled) {
		t.Error("expected a disabled pull to survive being wrapped")
	}

	if errors.Is(errors.New("failed to pull image redis:8.9.0"), ErrPullDisabled) {
		t.Error("expected a failed pull not to look like a disabled one")
	}
}

// An ambassador is kept only when it is running, was made by
// docker-port-forward, fronts the container the service has now, and can still
// reach it. Everything else about an exposed service's ambassador is replaced
// rather than started.
func TestActionForAmbassador(t *testing.T) {
	tests := []struct {
		name     string
		state    ambassadorState
		expected ambassadorAction
	}{
		{name: "not exposed, no ambassador", state: ambassadorState{Status: "missing", ServiceID: "abc"}, expected: ambassadorNone},
		{name: "not exposed, running ambassador", state: ambassadorState{Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorRemove},
		{name: "not exposed, stopped ambassador", state: ambassadorState{Status: "exited", Managed: true, FrontedID: "old", ServiceID: "abc"}, expected: ambassadorRemove},
		{name: "not exposed, legacy ambassador", state: ambassadorState{Status: "restarting", FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorRemove},
		{name: "exposed, no ambassador", state: ambassadorState{Exposed: true, Status: "missing", ServiceID: "abc"}, expected: ambassadorCreate},
		{name: "exposed, running and fronting the service", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorKeep},
		{name: "exposed, fronting a container that is gone", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "old", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, made before the label existed", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, no service container", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "", ServiceID: ""}, expected: ambassadorReplace},
		{name: "exposed, made with a legacy link", state: ambassadorState{Exposed: true, Status: "running", FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, legacy link failing on docker 29", state: ambassadorState{Exposed: true, Status: "restarting", FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, dialing an address the service no longer has", state: ambassadorState{Exposed: true, Status: "running", Managed: true, Stale: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, stopped by a pause", state: ambassadorState{Exposed: true, Status: "exited", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, created and never started", state: ambassadorState{Exposed: true, Status: "created", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, dead", state: ambassadorState{Exposed: true, Status: "dead", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, a state docker has not shipped yet", state: ambassadorState{Exposed: true, Status: "hibernating", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorReplace},
		{name: "exposed, made with the settings the service has", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", FrontedSettings: ambassadorSettings{Address: "10.0.0.5", SourceRange: "10.0.0.0/8"}, Settings: ambassadorSettings{Address: "10.0.0.5", SourceRange: "10.0.0.0/8"}}, expected: ambassadorKeep},
		{name: "exposed, made before a port-bind-address was set", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", Settings: ambassadorSettings{Address: "10.0.0.5"}}, expected: ambassadorReplace},
		{name: "exposed, made before a port-source-range was set", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", Settings: ambassadorSettings{SourceRange: "10.0.0.0/8"}}, expected: ambassadorReplace},
		{name: "exposed, made with a source range since unset", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", FrontedSettings: ambassadorSettings{SourceRange: "10.0.0.0/8"}}, expected: ambassadorReplace},
		{name: "exposed, made with a source range since changed", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", FrontedSettings: ambassadorSettings{SourceRange: "10.0.0.0/8"}, Settings: ambassadorSettings{SourceRange: "192.0.2.0/24"}}, expected: ambassadorReplace},
		{name: "exposed directly, publishing, no ambassador", state: ambassadorState{Exposed: true, Direct: true, PublishesDirectly: true, Status: "missing", ServiceID: "abc"}, expected: ambassadorNone},
		{name: "exposed directly, publishing, ambassador left over", state: ambassadorState{Exposed: true, Direct: true, PublishesDirectly: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorRemove},
		{name: "exposed directly, not publishing yet, running ambassador", state: ambassadorState{Exposed: true, Direct: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorKeep},
		{name: "exposed directly, not publishing yet, stale ambassador", state: ambassadorState{Exposed: true, Direct: true, Status: "running", Managed: true, Stale: true, FrontedID: "old", ServiceID: "abc"}, expected: ambassadorKeep},
		{name: "exposed directly, not publishing yet, no ambassador", state: ambassadorState{Exposed: true, Direct: true, Status: "missing", ServiceID: "abc"}, expected: ambassadorNone},
		{name: "exposed through an ambassador, still publishing directly", state: ambassadorState{Exposed: true, PublishesDirectly: true, Status: "missing", ServiceID: "abc"}, expected: ambassadorNone},
		{name: "exposed through an ambassador, still publishing directly, ambassador left over", state: ambassadorState{Exposed: true, PublishesDirectly: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorRemove},
		{name: "not exposed, direct mode, ambassador left over", state: ambassadorState{Direct: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc"}, expected: ambassadorRemove},
		{name: "exposed, forwarding the udp ports the service has", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", FrontedSettings: ambassadorSettings{UDPPorts: "8125"}, Settings: ambassadorSettings{UDPPorts: "8125"}}, expected: ambassadorKeep},
		{name: "exposed, made before udp ports were published", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", Settings: ambassadorSettings{UDPPorts: "8125"}}, expected: ambassadorReplace},
		{name: "exposed, on the service container's network", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", FrontedSettings: ambassadorSettings{Network: "bridge"}, Settings: ambassadorSettings{Network: "bridge"}}, expected: ambassadorKeep},
		{name: "exposed, made before the network label existed", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", Settings: ambassadorSettings{Network: "bridge"}}, expected: ambassadorReplace},
		{name: "exposed, on another network than the service container's", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", FrontedSettings: ambassadorSettings{Network: "dokku.postgres.lake.app"}, Settings: ambassadorSettings{Network: "bridge"}}, expected: ambassadorReplace},
		{name: "exposed, made from the image the service is given", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", FrontedSettings: ambassadorSettings{Image: "dokku/ambassador:0.8.4"}, Settings: ambassadorSettings{Image: "dokku/ambassador:0.8.4"}}, expected: ambassadorKeep},
		{name: "exposed, made from another image", state: ambassadorState{Exposed: true, Status: "running", Managed: true, FrontedID: "abc", ServiceID: "abc", FrontedSettings: ambassadorSettings{Image: "dokku/ambassador:0.8.4"}, Settings: ambassadorSettings{Image: "dokku/ambassador:0.8.2"}}, expected: ambassadorReplace},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if actual := actionForAmbassador(test.state); actual != test.expected {
				t.Errorf("expected %d, got %d", test.expected, actual)
			}
		})
	}
}

func TestAmbassadorForwardOptions(t *testing.T) {
	// what every ambassador is made with, whatever it fronts. A service that
	// names no restart policy leaves its ambassador on the same default it has
	base := func(options portforward.Options) portforward.Options {
		options.Addresses = []string{portforward.AllInterfaces}
		options.Detach = true
		options.RestartPolicy = portforward.RestartAlways
		options.HelperImage = "dokku/ambassador:0.8.4"
		options.Pull = portforward.PullNever
		options.TCPHalfCloseTimeout = 100000000 * time.Second
		options.SkipPreflight = true
		return options
	}

	tests := []struct {
		name     string
		input    ambassadorForwardOptionsInput
		expected portforward.Options
	}{
		{
			name: "one port",
			input: ambassadorForwardOptionsInput{
				AmbassadorName: "dokku.postgres.lake.ambassador",
				CommandPrefix:  "postgres",
				ContainerID:    "abc123",
				ContainerPorts: []int{5432},
				HostPorts:      []string{"5678"},
				LogConfig:      LogConfig{Options: map[string]string{"max-size": "10m"}},
			},
			expected: base(portforward.Options{
				Target:  "container/abc123",
				Ports:   []string{"5678:5432"},
				Name:    "dokku.postgres.lake.ambassador",
				LogOpts: map[string]string{"max-size": "10m"},
				Labels: map[string]string{
					"dokku":                         "ambassador",
					"dokku.ambassador":              "postgres",
					"dokku.ambassador.container-id": "abc123",
				},
			}),
		},
		{
			name: "several ports, published in order",
			input: ambassadorForwardOptionsInput{
				AmbassadorName: "dokku.rabbitmq.queue.ambassador",
				CommandPrefix:  "rabbitmq",
				ContainerID:    "def456",
				ContainerPorts: []int{5672, 4369, 35197, 15672},
				HostPorts:      []string{"1", "2", "3", "4"},
			},
			expected: base(portforward.Options{
				Target: "container/def456",
				Ports:  []string{"1:5672", "2:4369", "3:35197", "4:15672"},
				Name:   "dokku.rabbitmq.queue.ambassador",
				Labels: map[string]string{
					"dokku":                         "ambassador",
					"dokku.ambassador":              "rabbitmq",
					"dokku.ambassador.container-id": "def456",
				},
			}),
		},
		{
			name: "ports on addresses of their own",
			input: ambassadorForwardOptionsInput{
				AmbassadorName: "dokku.rabbitmq.queue.ambassador",
				CommandPrefix:  "rabbitmq",
				ContainerID:    "def456",
				ContainerPorts: []int{5672, 4369, 35197, 15672},
				HostPorts:      []string{"127.0.0.1:1", "[::1]:2", "3", "10.0.0.2:4"},
				LogConfig:      LogConfig{Driver: "local", Options: map[string]string{"max-size": "5m", "max-file": "2"}},
			},
			expected: base(portforward.Options{
				Target:    "container/def456",
				Ports:     []string{"127.0.0.1:1:5672", "[::1]:2:4369", "3:35197", "10.0.0.2:4:15672"},
				Name:      "dokku.rabbitmq.queue.ambassador",
				LogDriver: "local",
				LogOpts:   map[string]string{"max-size": "5m", "max-file": "2"},
				Labels: map[string]string{
					"dokku":                         "ambassador",
					"dokku.ambassador":              "rabbitmq",
					"dokku.ambassador.container-id": "def456",
				},
			}),
		},
		{
			// the policy the service it fronts was given, rather than always
			name: "a restart policy of its service's own",
			input: ambassadorForwardOptionsInput{
				AmbassadorName: "dokku.postgres.lake.ambassador",
				CommandPrefix:  "postgres",
				ContainerID:    "abc123",
				ContainerPorts: []int{5432},
				HostPorts:      []string{"5678"},
				RestartPolicy:  "on-failure:3",
			},
			expected: func() portforward.Options {
				options := base(portforward.Options{
					Target: "container/abc123",
					Ports:  []string{"5678:5432"},
					Name:   "dokku.postgres.lake.ambassador",
					Labels: map[string]string{
						"dokku":                         "ambassador",
						"dokku.ambassador":              "postgres",
						"dokku.ambassador.container-id": "abc123",
					},
				})
				options.RestartPolicy = "on-failure:3"
				return options
			}(),
		},
		{
			// a port with no address of its own goes on the port-bind-address, and
			// one with its own keeps it; both are only open to the source range
			name: "a port-bind-address and port-source-range",
			input: ambassadorForwardOptionsInput{
				AmbassadorName: "dokku.rabbitmq.queue.ambassador",
				CommandPrefix:  "rabbitmq",
				ContainerID:    "def456",
				ContainerPorts: []int{5672, 4369},
				HostPorts:      []string{"127.0.0.1:1", "2"},
				Settings:       ambassadorSettings{Address: "10.0.0.5", SourceRange: "10.0.0.0/8"},
			},
			expected: func() portforward.Options {
				options := base(portforward.Options{
					Target:      "container/def456",
					Ports:       []string{"127.0.0.1:1:5672", "2:4369"},
					Name:        "dokku.rabbitmq.queue.ambassador",
					SourceRange: "10.0.0.0/8",
					Labels: map[string]string{
						"dokku":                         "ambassador",
						"dokku.ambassador":              "rabbitmq",
						"dokku.ambassador.container-id": "def456",
						"dokku.ambassador.address":      "10.0.0.5",
						"dokku.ambassador.source-range": "10.0.0.0/8",
					},
				})
				options.Addresses = []string{"10.0.0.5"}
				return options
			}(),
		},
		{
			// statsd speaks udp, and is forwarded and published as udp beside the
			// tcp ports, which keep the spec they always had
			name: "a udp port among tcp ones",
			input: ambassadorForwardOptionsInput{
				AmbassadorName:     "dokku.graphite.metrics.ambassador",
				CommandPrefix:      "graphite",
				ContainerID:        "ghi789",
				ContainerPorts:     []int{8125, 8126, 80},
				ContainerProtocols: []string{"udp", "tcp", "tcp"},
				HostPorts:          []string{"1", "127.0.0.1:2", "3"},
				Settings:           ambassadorSettings{UDPPorts: "8125"},
			},
			expected: base(portforward.Options{
				Target: "container/ghi789",
				Ports:  []string{"1:8125/udp", "127.0.0.1:2:8126", "3:80"},
				Name:   "dokku.graphite.metrics.ambassador",
				Labels: map[string]string{
					"dokku":                         "ambassador",
					"dokku.ambassador":              "graphite",
					"dokku.ambassador.container-id": "ghi789",
					"dokku.ambassador.udp-ports":    "8125",
				},
			}),
		},
		{
			// a port with an address of its own keeps it, and its protocol
			name: "a udp port on an address of its own",
			input: ambassadorForwardOptionsInput{
				AmbassadorName:     "dokku.graphite.metrics.ambassador",
				CommandPrefix:      "graphite",
				ContainerID:        "ghi789",
				ContainerPorts:     []int{8125},
				ContainerProtocols: []string{"udp"},
				HostPorts:          []string{"[::1]:1"},
				Settings:           ambassadorSettings{UDPPorts: "8125"},
			},
			expected: base(portforward.Options{
				Target: "container/ghi789",
				Ports:  []string{"[::1]:1:8125/udp"},
				Name:   "dokku.graphite.metrics.ambassador",
				Labels: map[string]string{
					"dokku":                         "ambassador",
					"dokku.ambassador":              "graphite",
					"dokku.ambassador.container-id": "ghi789",
					"dokku.ambassador.udp-ports":    "8125",
				},
			}),
		},
		{
			// joins the network the service container was made on, rather than
			// one docker-port-forward picks, which may be an internal link network
			name: "the service container's network",
			input: ambassadorForwardOptionsInput{
				AmbassadorName: "dokku.postgres.lake.ambassador",
				CommandPrefix:  "postgres",
				ContainerID:    "abc123",
				ContainerPorts: []int{5432},
				HostPorts:      []string{"5678"},
				Settings:       ambassadorSettings{Network: "bridge"},
			},
			expected: base(portforward.Options{
				Target:  "container/abc123",
				Ports:   []string{"5678:5432"},
				Name:    "dokku.postgres.lake.ambassador",
				Network: "bridge",
				Labels: map[string]string{
					"dokku":                         "ambassador",
					"dokku.ambassador":              "postgres",
					"dokku.ambassador.container-id": "abc123",
					"dokku.ambassador.network":      "bridge",
				},
			}),
		},
		{
			name: "an image of the operator's own",
			input: ambassadorForwardOptionsInput{
				AmbassadorName: "dokku.postgres.lake.ambassador",
				CommandPrefix:  "postgres",
				ContainerID:    "abc123",
				ContainerPorts: []int{5432},
				HostPorts:      []string{"5678"},
				Settings:       ambassadorSettings{Image: "dokku/ambassador:0.8.2"},
			},
			expected: func() portforward.Options {
				options := base(portforward.Options{
					Target: "container/abc123",
					Ports:  []string{"5678:5432"},
					Name:   "dokku.postgres.lake.ambassador",
					Labels: map[string]string{
						"dokku":                         "ambassador",
						"dokku.ambassador":              "postgres",
						"dokku.ambassador.container-id": "abc123",
					},
				})
				options.HelperImage = "dokku/ambassador:0.8.2"
				return options
			}(),
		},
		{
			name: "a port-source-range alone",
			input: ambassadorForwardOptionsInput{
				AmbassadorName: "dokku.postgres.lake.ambassador",
				CommandPrefix:  "postgres",
				ContainerID:    "abc123",
				ContainerPorts: []int{5432},
				HostPorts:      []string{"5678"},
				Settings:       ambassadorSettings{SourceRange: "2001:db8::/32"},
			},
			expected: base(portforward.Options{
				Target:      "container/abc123",
				Ports:       []string{"5678:5432"},
				Name:        "dokku.postgres.lake.ambassador",
				SourceRange: "2001:db8::/32",
				Labels: map[string]string{
					"dokku":                         "ambassador",
					"dokku.ambassador":              "postgres",
					"dokku.ambassador.container-id": "abc123",
					"dokku.ambassador.source-range": "2001:db8::/32",
				},
			}),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// every ambassador is made from the pinned image unless the case says
			// otherwise
			if test.input.Settings.Image == "" {
				test.input.Settings.Image = "dokku/ambassador:0.8.4"
			}
			if actual := ambassadorForwardOptions(test.input); !reflect.DeepEqual(actual, test.expected) {
				t.Errorf("expected:\n%+v\ngot:\n%+v", test.expected, actual)
			}
		})
	}
}

func TestValidateHostPort(t *testing.T) {
	valid := []string{"1", "5432", "65535", "127.0.0.1:5432", "0.0.0.0:6379", "[::1]:5432", "[::]:5432", "[2001:db8::1]:80"}
	for _, value := range valid {
		t.Run("valid "+value, func(t *testing.T) {
			if err := ValidateHostPort(value); err != nil {
				t.Errorf("expected %q to be valid, got %v", value, err)
			}
		})
	}

	invalid := []string{"", "0", "65536", "-1", "port", "127.0.0.1:", ":5432", "localhost:5432", "example.com:5432", "300.0.0.1:5432", "::1:5432", "[::1]5432", "[::1:5432", "[127.0.0.1]:5432", "::ffff:127.0.0.1:5432", "127.0.0.1:5432:5432", "[::1]:0"}
	for _, value := range invalid {
		t.Run("invalid "+value, func(t *testing.T) {
			if err := ValidateHostPort(value); err == nil {
				t.Errorf("expected %q to be invalid", value)
			}
		})
	}
}

// A file holding a secret is written readable by its owner alone and only then
// given its mode, so replacing one never leaves the new contents where others
// could read them, even when the old file was readable by everyone.
func TestReplaceFileAtomicallyAppliesTheModeItIsGiven(t *testing.T) {
	redis := redisDatastore(t)
	serviceRoot := withServiceRoot(t, redis, "lollipop")

	filename := filepath.Join(serviceRoot, "ENV")
	if err := os.WriteFile(filename, []byte("OLD=1"), 0644); err != nil {
		t.Fatalf("failed to write %s: %v", filename, err)
	}
	if err := os.Chmod(filename, 0644); err != nil {
		t.Fatalf("failed to chmod %s: %v", filename, err)
	}

	if err := ReplaceFileAtomically(filename, "NEW=1", PrivateFileMode); err != nil {
		t.Fatalf("failed to replace %s: %v", filename, err)
	}

	info, err := os.Stat(filename)
	if err != nil {
		t.Fatalf("failed to stat %s: %v", filename, err)
	}
	if info.Mode().Perm() != PrivateFileMode {
		t.Errorf("expected %o, got %o", PrivateFileMode, info.Mode().Perm())
	}

	contents, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("failed to read %s: %v", filename, err)
	}
	if string(contents) != "NEW=1" {
		t.Errorf("expected the new contents, got %q", contents)
	}

	// the temporary file is renamed away, so nothing is left beside it
	entries, err := os.ReadDir(serviceRoot)
	if err != nil {
		t.Fatalf("failed to read %s: %v", serviceRoot, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".ENV.") {
			t.Errorf("expected no temporary file to be left behind, found %s", entry.Name())
		}
	}
}

// The custom environment and the config options can both carry credentials,
// where the memory limit carries nothing anyone needs to be kept from.
func TestCommitServiceConfigKeepsTheEnvironmentPrivate(t *testing.T) {
	redis := redisDatastore(t)
	withServiceRoot(t, redis, "lollipop")
	t.Setenv("DOKKU_LIB_ROOT", DokkuLibRoot)

	if err := CommitServiceConfig(CommitServiceConfigInput{
		ConfigOptions: "--requirepass hunter2",
		CustomEnv:     "API_TOKEN=hunter2",
		Datastore:     redis,
		Image:         "redis",
		ImageVersion:  "8.9.0",
		ServiceMemory: "256",
		ServiceName:   "lollipop",
	}); err != nil {
		t.Fatalf("failed to commit the service config: %v", err)
	}

	files := Files(redis, "lollipop")
	for filename, expected := range map[string]os.FileMode{
		files.Env:           PrivateFileMode,
		files.ConfigOptions: PrivateFileMode,
		files.Memory:        0644,
		files.ServiceMemory: 0644,
	} {
		info, err := os.Stat(filename)
		if err != nil {
			t.Fatalf("failed to stat %s: %v", filename, err)
		}
		if info.Mode().Perm() != expected {
			t.Errorf("expected %s to be %o, got %o", filepath.Base(filename), expected, info.Mode().Perm())
		}
	}
}

// Some datastores refuse a hyphen or a dot in a database name, so the name a
// service records has them replaced, the way the bash plugins' write_database_name
// did, and that recorded name is the one every template is handed.
func TestWriteDatabaseName(t *testing.T) {
	// postgres rather than redis, whose templates are handed the index of one of
	// its fixed databases instead
	postgres := postgresDatastore(t)

	tests := []struct {
		serviceName string
		expected    string
	}{
		{serviceName: "lollipop", expected: "lollipop"},
		{serviceName: "lolli-pop", expected: "lolli_pop"},
		{serviceName: "lolli_pop", expected: "lolli_pop"},
		{serviceName: "lolli-pop-2", expected: "lolli_pop_2"},
	}

	for _, test := range tests {
		t.Run(test.serviceName, func(t *testing.T) {
			withServiceRoot(t, postgres, test.serviceName)

			if err := WriteDatabaseName(WriteDatabaseNameInput{
				Datastore:   postgres,
				ServiceName: test.serviceName,
			}); err != nil {
				t.Fatalf("failed to write the database name: %v", err)
			}

			content, err := os.ReadFile(Files(postgres, test.serviceName).DatabaseName)
			if err != nil {
				t.Fatalf("failed to read the database name: %v", err)
			}
			if actual := strings.TrimSpace(string(content)); actual != test.expected {
				t.Errorf("expected the database name %q, got %q", test.expected, actual)
			}

			if actual := postgres.scope(test.serviceName).Database; actual != test.expected {
				t.Errorf("expected templates to be handed the database %q, got %q", test.expected, actual)
			}
		})
	}
}

// A service with no recorded database name is given one, the way the bash
// plugins' get_database_name did: the service name as it is, since that is the
// database such a service was created with.
func TestDatabaseNameSeedsAMissingRecord(t *testing.T) {
	// postgres rather than redis, whose templates are handed the index of one of
	// its fixed databases instead
	postgres := postgresDatastore(t)
	withServiceRoot(t, postgres, "lolli-pop")
	filename := Files(postgres, "lolli-pop").DatabaseName

	if actual := DatabaseName(postgres, "lolli-pop"); actual != "lolli-pop" {
		t.Errorf("expected the service name %q, got %q", "lolli-pop", actual)
	}

	content, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("expected the database name to be recorded: %v", err)
	}
	if actual := strings.TrimSpace(string(content)); actual != "lolli-pop" {
		t.Errorf("expected the recorded database name %q, got %q", "lolli-pop", actual)
	}

	if actual := postgres.scope("lolli-pop").Database; actual != "lolli-pop" {
		t.Errorf("expected templates to be handed the database %q, got %q", "lolli-pop", actual)
	}
}

func TestDatabaseNameKeepsAnExistingRecord(t *testing.T) {
	redis := redisDatastore(t)
	withServiceRoot(t, redis, "lolli-pop")
	filename := Files(redis, "lolli-pop").DatabaseName

	if err := os.WriteFile(filename, []byte("lolli_pop\n"), 0644); err != nil {
		t.Fatalf("failed to write the database name: %v", err)
	}

	if actual := DatabaseName(redis, "lolli-pop"); actual != "lolli_pop" {
		t.Errorf("expected the recorded name %q, got %q", "lolli_pop", actual)
	}
}

// reading a name must not make a service root for a service that does not exist
func TestDatabaseNameWritesNothingForAMissingService(t *testing.T) {
	redis := redisDatastore(t)
	withServiceRoot(t, redis, "lollipop")

	if actual := DatabaseName(redis, "missing"); actual != "missing" {
		t.Errorf("expected the service name %q, got %q", "missing", actual)
	}

	if _, err := os.Stat(Folders(redis, "missing").Root); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected no service root for a missing service, got %v", err)
	}
}

// A service with a port-bind-address has its random ports picked where they are
// published, and an address the host does not have is reported by name rather
// than as a port that could not be found.
func TestGetAvailablePort(t *testing.T) {
	for _, protocol := range []string{"tcp", "udp"} {
		for _, address := range []string{"", "127.0.0.1"} {
			port, err := GetAvailablePort(address, protocol)
			if err != nil {
				t.Fatalf("%s %q: unexpected error: %v", protocol, address, err)
			}
			if port < 1025 || port > 65535 {
				t.Errorf("%s %q: expected an unprivileged port, got %d", protocol, address, port)
			}
		}

		// a documentation address, which no host has
		_, err := GetAvailablePort("192.0.2.1", protocol)
		if err == nil || !strings.Contains(err.Error(), "failed to get an available port on 192.0.2.1") {
			t.Errorf("%s: expected the address to be named, got %v", protocol, err)
		}
	}

	if _, err := GenerateRandomPorts("192.0.2.1", []string{"tcp", "udp"}); err == nil {
		t.Error("expected no ports to be generated on an address the host does not have")
	}
}

// Each port is let go before the next is picked, so the kernel may hand the same
// one out again, and a service cannot publish two of its ports on one. Enough are
// asked for that a repeat is all but certain unless it is picked again.
func TestGenerateRandomPortsAreDistinct(t *testing.T) {
	protocols := make([]string, 2000)
	for i := range protocols {
		protocols[i] = "tcp"
	}

	ports, err := GenerateRandomPorts("127.0.0.1", protocols)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ports) != len(protocols) {
		t.Fatalf("expected %d ports, got %d", len(protocols), len(ports))
	}

	seen := map[int]bool{}
	for _, port := range ports {
		if seen[port] {
			t.Fatalf("expected every port to be distinct, got %d twice", port)
		}
		seen[port] = true
	}
}

// A udp port is given a port no udp socket holds, which a tcp check cannot
// see: one bound over udp alone is free as far as tcp is concerned.
func TestGetAvailablePortChecksUDPOverUDP(t *testing.T) {
	ports, err := GenerateRandomPorts("127.0.0.1", []string{"tcp", "udp", "tcp"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ports) != 3 {
		t.Fatalf("expected a port for each protocol, got %v", ports)
	}

	port, err := GetAvailablePort("127.0.0.1", "udp")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port})
	if err != nil {
		t.Fatalf("expected port %d to be free over udp: %v", port, err)
	}
	conn.Close() //nolint:errcheck
}

// An atomic file is created, with its mode, before anything is written into it,
// and only replaces its target once committed, so an abandoned write leaves the
// target as it was and nothing beside it.
func TestAtomicFile(t *testing.T) {
	t.Run("commit replaces the target", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "data.dump")
		if err := os.WriteFile(target, []byte("old"), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", target, err)
		}

		file, err := CreateAtomicFile(target, PrivateFileMode, true)
		if err != nil {
			t.Fatalf("failed to create: %v", err)
		}
		defer file.Abort()

		// the mode is applied while the file is still empty
		info, err := os.Stat(file.Name())
		if err != nil {
			t.Fatalf("failed to stat the temporary file: %v", err)
		}
		if info.Mode().Perm() != PrivateFileMode {
			t.Errorf("expected the temporary file to be %o, got %o", PrivateFileMode, info.Mode().Perm())
		}

		if _, err := file.WriteString("new"); err != nil {
			t.Fatalf("failed to write: %v", err)
		}
		if err := file.Commit(); err != nil {
			t.Fatalf("failed to commit: %v", err)
		}

		// a deferred abort after a commit leaves the committed file alone
		file.Abort()

		assertFileContents(t, target, "new")
		info, err = os.Stat(target)
		if err != nil {
			t.Fatalf("failed to stat %s: %v", target, err)
		}
		if info.Mode().Perm() != PrivateFileMode {
			t.Errorf("expected %o, got %o", PrivateFileMode, info.Mode().Perm())
		}
		assertNoTemporaryFile(t, dir, ".data.dump.")
	})

	t.Run("commit without replace writes a new target", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "data.dump")

		file, err := CreateAtomicFile(target, PrivateFileMode, false)
		if err != nil {
			t.Fatalf("failed to create: %v", err)
		}
		defer file.Abort()

		if _, err := file.WriteString("new"); err != nil {
			t.Fatalf("failed to write: %v", err)
		}
		if err := file.Commit(); err != nil {
			t.Fatalf("failed to commit: %v", err)
		}

		assertFileContents(t, target, "new")
		info, err := os.Stat(target)
		if err != nil {
			t.Fatalf("failed to stat %s: %v", target, err)
		}
		if info.Mode().Perm() != PrivateFileMode {
			t.Errorf("expected %o, got %o", PrivateFileMode, info.Mode().Perm())
		}
		assertNoTemporaryFile(t, dir, ".data.dump.")
	})

	// a file that appears at the target while the contents are written is not
	// overwritten, since the check before it was made cannot see it
	t.Run("commit without replace leaves a target created since alone", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "data.dump")

		file, err := CreateAtomicFile(target, PrivateFileMode, false)
		if err != nil {
			t.Fatalf("failed to create: %v", err)
		}

		if err := os.WriteFile(target, []byte("old"), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", target, err)
		}
		if _, err := file.WriteString("new"); err != nil {
			t.Fatalf("failed to write: %v", err)
		}

		err = file.Commit()
		if !errors.Is(err, os.ErrExist) {
			t.Fatalf("expected the target to exist, got %v", err)
		}
		file.Abort()

		assertFileContents(t, target, "old")
		assertNoTemporaryFile(t, dir, ".data.dump.")
	})

	t.Run("abort leaves the target alone", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "data.dump")
		if err := os.WriteFile(target, []byte("old"), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", target, err)
		}

		file, err := CreateAtomicFile(target, PrivateFileMode, true)
		if err != nil {
			t.Fatalf("failed to create: %v", err)
		}
		if _, err := file.WriteString("partial"); err != nil {
			t.Fatalf("failed to write: %v", err)
		}
		file.Abort()
		file.Abort()

		assertFileContents(t, target, "old")
		assertNoTemporaryFile(t, dir, ".data.dump.")
	})

	t.Run("a missing directory is an error", func(t *testing.T) {
		if _, err := CreateAtomicFile(filepath.Join(t.TempDir(), "missing", "data.dump"), PrivateFileMode, false); err == nil {
			t.Fatal("expected an error, got none")
		}
	})

	t.Run("a directory that cannot be written is an error", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes a directory whatever its mode")
		}

		dir := t.TempDir()
		if err := os.Chmod(dir, 0555); err != nil {
			t.Fatalf("failed to chmod %s: %v", dir, err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0755) }) //nolint:errcheck

		if _, err := CreateAtomicFile(filepath.Join(dir, "data.dump"), PrivateFileMode, false); err == nil {
			t.Fatal("expected an error, got none")
		}
	})
}

func assertFileContents(t *testing.T, filename string, expected string) {
	t.Helper()
	contents, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("failed to read %s: %v", filename, err)
	}
	if string(contents) != expected {
		t.Errorf("expected %q, got %q", expected, contents)
	}
}

func assertNoTemporaryFile(t *testing.T, dir string, prefix string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), prefix) {
			t.Errorf("expected no temporary file to be left behind, found %s", entry.Name())
		}
	}
}

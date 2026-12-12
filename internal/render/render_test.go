package render

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dokku/dokku-datastore/internal/definition"
	"github.com/dokku/dokku-datastore/internal/registry"
)

// goldenContainerArgs is the file the previous implementation's emitted command
// was pinned to. Reproducing it is the whole point of the declarative renderer:
// it is the difference between believing the migration is faithful and knowing.
//
// It carries one deliberate addition since, the working directory naming the
// data volume. Redis writes its dump to its working directory, and the image's
// entrypoint hands that directory to the redis user, so a service that moved the
// volume would otherwise write its data where nothing is mounted, or be refused
// the directory it is mounted in. And a second, the acl file redis keeps the
// users made in the service in, in the data volume it owns, since saving them
// writes the file again.
const goldenContainerArgs = "testdata/container_args.golden"

// redisScope is the state of a redis service named lollipop, matching the fixture
// the golden file was generated from.
func redisScope() definition.Scope {
	return definition.Scope{
		ServiceName:   "lollipop",
		ContainerName: "dokku.redis.lollipop",
		Host:          "dokku-redis-lollipop",
		Database:      "lollipop",
		Plugin:        "redis",
		Title:         "Redis",
		Variable:      "REDIS",
		Image:         "redis",
		ImageVersion:  "8.8.0",
		TaggedImage:   "redis:8.8.0",
		ServiceRoot:   "/var/lib/dokku/services/redis/lollipop",
		HostRoot:      "/var/lib/dokku/services/redis/lollipop",
		Scheme:        "redis",
		Secret:        map[string]string{"password": "hunter2"},
		Port:          map[string]int{"native": 6379},
	}
}

func redisInput(t *testing.T) Input {
	t.Helper()

	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	redis, ok := loaded.Definition("redis")
	if !ok {
		t.Fatal("expected an embedded redis definition")
	}

	return Input{
		Definition: redis,
		Scope:      redisScope(),
		EnvFile:    "/var/lib/dokku/services/redis/lollipop/ENV",
		IDFile:     "/var/lib/dokku/services/redis/lollipop/ID",
	}
}

// withoutPayload drops the vendored scripts, whose mounts are a deliberate
// addition to what the previous implementation emitted. The golden file is the
// proof that the renderer reproduces that implementation, so it is compared
// against a definition carrying only what the old one had.
func withoutPayload(input Input) Input {
	input.Definition.Rootfs = nil
	return input
}

// TestRendererReproducesTheGoldenArgs is the acceptance check for replacing the
// hand-written redis implementation: the definition must produce the same command
// the Go code produced, for every case the golden file covers.
func TestRendererReproducesTheGoldenArgs(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Input)
	}{
		{
			name:   "defaults",
			mutate: func(input *Input) {},
		},
		{
			name:   "a memory limit",
			mutate: func(input *Input) { input.Scope.Memory = "512" },
		},
		{
			name:   "a shared memory size",
			mutate: func(input *Input) { input.Scope.ShmSize = "128m" },
		},
		{
			name:   "an initial network",
			mutate: func(input *Input) { input.Scope.InitialNetwork = "custom-network" },
		},
		{
			name:   "config options",
			mutate: func(input *Input) { input.ConfigOptions = []string{"--appendonly", "yes"} },
		},
		{
			name:   "config options with an empty element",
			mutate: func(input *Input) { input.ConfigOptions = []string{"--appendonly", "", "yes"} },
		},
		{
			name: "a custom image",
			mutate: func(input *Input) {
				input.Scope.Image = "valkey/valkey"
				input.Scope.ImageVersion = "9.0.0"
			},
		},
		{
			name: "log options",
			mutate: func(input *Input) {
				input.Scope.LogDriver = "json-file"
				input.Scope.LogOptions = map[string]string{"max-size": "20m", "max-file": "3"}
			},
		},
		{
			name: "log options with no driver",
			mutate: func(input *Input) {
				input.Scope.LogOptions = map[string]string{"max-size": "10m"}
			},
		},
		{
			name:   "a restart policy",
			mutate: func(input *Input) { input.Scope.RestartPolicy = "on-failure:3" },
		},
		{
			name: "labels",
			mutate: func(input *Input) {
				input.Scope.Labels = map[string]string{"traefik.enable": "true", "com.example.team": "data,ops"}
			},
		},
		{
			name: "mounts",
			mutate: func(input *Input) {
				input.Scope.Mounts = []string{"/srv/extra:/data/extra:ro,z", "some-volume:/opt/extra"}
			},
		},
		{
			name: "everything at once",
			mutate: func(input *Input) {
				input.ConfigOptions = []string{"--appendonly", "yes"}
				input.Scope.Image = "valkey/valkey"
				input.Scope.ImageVersion = "9.0.0"
				input.Scope.InitialNetwork = "custom-network"
				input.Scope.LogDriver = "json-file"
				input.Scope.LogOptions = map[string]string{"max-size": "20m", "max-file": "3"}
				input.Scope.Memory = "512"
				input.Scope.RestartPolicy = "unless-stopped"
				input.Scope.ShmSize = "128m"
			},
		},
	}

	golden, err := os.ReadFile(goldenContainerArgs)
	if err != nil {
		t.Fatalf("unable to read the golden file: %s", err)
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := withoutPayload(redisInput(t))
			test.mutate(&input)

			args, err := ContainerArgs(input)
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			expected := goldenCase(t, string(golden), test.name)
			actual := strings.Join(DockerCreateArgs(args), "\n")
			if actual != expected {
				t.Errorf("the definition does not reproduce the previous command.\nexpected:\n%s\ngot:\n%s", expected, actual)
			}
		})
	}
}

// goldenCase pulls one named block out of the golden file.
func goldenCase(t *testing.T, golden string, name string) string {
	t.Helper()

	for _, block := range strings.Split(golden, "### ") {
		header, body, found := strings.Cut(block, "\n")
		if !found || header != name {
			continue
		}

		return strings.TrimRight(body, "\n")
	}

	t.Fatalf("the golden file has no case named %q", name)
	return ""
}

func TestRenderRejectsAnUnknownScopeField(t *testing.T) {
	if _, err := definition.Render("{{ .NotAField }}", redisScope()); err == nil {
		t.Error("expected a template naming a field the scope does not have to fail")
	}
}

func TestRenderDoesNotEscapeLikeHTML(t *testing.T) {
	scope := redisScope()
	scope.Secret["password"] = `p&ss<w>'d"`

	rendered, err := definition.Render("{{ .Secret.password }}", scope)
	if err != nil {
		t.Fatalf("unable to render: %s", err)
	}

	if rendered != `p&ss<w>'d"` {
		t.Errorf("expected the password to survive verbatim, got %q", rendered)
	}
}

// A declared variable that renders to nothing is left out rather than passed
// empty. The declared environment is applied after the custom one, so an empty
// value would clear whatever the operator set under the same name.
func TestRenderLeavesOutAnEnvironmentVariableThatRendersEmpty(t *testing.T) {
	input := redisInput(t)
	input.Definition.Service.Environment = map[string]string{
		"HEAP": "{{ if not .Memory }}small{{ end }}",
	}
	input.Scope.Memory = "512"
	input.Environment = []string{"HEAP=custom"}

	args, err := ContainerArgs(input)
	if err != nil {
		t.Fatalf("unable to render: %s", err)
	}

	if value, ok := args.Env["HEAP"]; ok {
		t.Errorf("expected HEAP to be left out, got %q", value)
	}

	for _, arg := range DockerCreateArgs(args) {
		if arg == "--env=HEAP" || strings.HasPrefix(arg, "--env=HEAP=") {
			t.Errorf("expected no --env for HEAP, got %s", arg)
		}
	}

	rendered, err := Compose(input)
	if err != nil {
		t.Fatalf("unable to render: %s", err)
	}

	if !strings.Contains(string(rendered), "HEAP: custom") {
		t.Errorf("expected the custom value to survive, got:\n%s", string(rendered))
	}
}

// Elasticsearch's and opensearch's heap is the service memory when there is one.
// Otherwise each sizes its heap from the container's memory limit, so a service
// with one is left to do that. One with no limit would take half the host, so its
// heap is held to 512m.
func TestHeapFollowsTheMemoryLimit(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	tests := []struct {
		name          string
		memory        string
		serviceMemory string
		expected      string
	}{
		{name: "no limit", memory: "", expected: "-Xms512m -Xmx512m"},
		{name: "a limit", memory: "512", expected: ""},
		{name: "a service memory", serviceMemory: "256", expected: "-Xms256m -Xmx256m"},
		{name: "a service memory and a limit", memory: "1024", serviceMemory: "256", expected: "-Xms256m -Xmx256m"},
	}

	variables := map[string]string{
		"elasticsearch-7": "ES_JAVA_OPTS",
		"elasticsearch-8": "ES_JAVA_OPTS",
		"elasticsearch-9": "ES_JAVA_OPTS",
		"opensearch-2":    "OPENSEARCH_JAVA_OPTS",
		"opensearch-3":    "OPENSEARCH_JAVA_OPTS",
	}

	for variant, variable := range variables {
		found, ok := loaded.Definition(variant)
		if !ok {
			t.Fatalf("expected a %s definition", variant)
		}

		for _, test := range tests {
			t.Run(variant+" "+test.name, func(t *testing.T) {
				args, err := ContainerArgs(Input{
					Definition: found,
					Scope: definition.Scope{
						ServiceName:   "lollipop",
						ContainerName: "dokku." + found.Dokku.Plugin + ".lollipop",
						Image:         found.DefaultImage,
						ImageVersion:  found.DefaultImageVersion,
						HostRoot:      "/var/lib/dokku/services/" + found.Dokku.Plugin + "/lollipop",
						ServiceRoot:   "/var/lib/dokku/services/" + found.Dokku.Plugin + "/lollipop",
						Memory:        test.memory,
						ServiceMemory: test.serviceMemory,
					},
				})
				if err != nil {
					t.Fatalf("unable to render: %s", err)
				}

				if actual := args.Env[variable]; actual != test.expected {
					t.Errorf("expected %s %q, got %q", variable, test.expected, actual)
				}
			})
		}
	}
}

// Kafka's heap is the service memory when there is one, half the memory limit
// when there is that, and 512m otherwise. It is always told one, since its own
// default is a gigabyte whatever the limit. It tells clients of an exposed service
// the address it is exposed on, and has none to tell them otherwise.
func TestKafkaEnvironment(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	kafka, ok := loaded.Definition("kafka")
	if !ok {
		t.Fatal("expected a kafka definition")
	}

	linked := "LINKED://dokku-kafka-lollipop:9092,LOCAL://127.0.0.1:9095"
	tests := []struct {
		name           string
		memory         string
		serviceMemory  string
		exposedAddress string
		heap           string
		listeners      string
	}{
		{name: "nothing set", heap: "-Xms512m -Xmx512m", listeners: linked},
		{name: "a limit", memory: "2048", heap: "-XX:InitialRAMPercentage=50 -XX:MaxRAMPercentage=50", listeners: linked},
		{name: "a service memory and a limit", memory: "2048", serviceMemory: "768", heap: "-Xms768m -Xmx768m", listeners: linked},
		{name: "exposed", exposedAddress: "kafka.example.com:1234", heap: "-Xms512m -Xmx512m", listeners: linked + ",EXPOSED://kafka.example.com:1234"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := ContainerArgs(Input{
				Definition: kafka,
				Scope: definition.Scope{
					ServiceName:    "lollipop",
					ContainerName:  "dokku.kafka.lollipop",
					Host:           "dokku-kafka-lollipop",
					Image:          kafka.DefaultImage,
					ImageVersion:   kafka.DefaultImageVersion,
					HostRoot:       "/var/lib/dokku/services/kafka/lollipop",
					ServiceRoot:    "/var/lib/dokku/services/kafka/lollipop",
					Memory:         test.memory,
					ServiceMemory:  test.serviceMemory,
					ExposedAddress: test.exposedAddress,
					Port:           map[string]int{"native": 9092},
					Secret:         map[string]string{"password": "secret"},
				},
			})
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			if actual := args.Env["KAFKA_HEAP_OPTS"]; actual != test.heap {
				t.Errorf("expected the heap %q, got %q", test.heap, actual)
			}

			if actual := args.Env["KAFKA_ADVERTISED_LISTENERS"]; actual != test.listeners {
				t.Errorf("expected the listeners %q, got %q", test.listeners, actual)
			}
		})
	}
}

// Artemis clears the image's entrypoint, which would otherwise make an instance
// of its own and run the start script as a command of it. The start script is
// told the memory it sizes the heap from, and where each volume is, so that the
// instance it makes or moves is the one in the data volume.
func TestArtemisEnvironment(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	artemis, ok := loaded.Definition("artemis")
	if !ok {
		t.Fatal("expected an artemis definition")
	}

	tests := []struct {
		name          string
		memory        string
		serviceMemory string
		target        map[string]string
		env           map[string]string
		workingDir    string
	}{
		{
			name:       "nothing set",
			env:        map[string]string{"DOKKU_ARTEMIS_INSTANCE": "/var/lib/artemis-instance", "DOKKU_ARTEMIS_CONFIG": "/etc/dokku-artemis", "DOKKU_ARTEMIS_CERTS": "/certs"},
			workingDir: "/var/lib/artemis-instance",
		},
		{
			name:          "a service memory and a limit",
			memory:        "2048",
			serviceMemory: "768",
			env:           map[string]string{"DOKKU_ARTEMIS_MEMORY": "2048", "DOKKU_ARTEMIS_SERVICE_MEMORY": "768"},
			workingDir:    "/var/lib/artemis-instance",
		},
		{
			name:       "a moved data volume",
			target:     map[string]string{"data": "/dokku-moved"},
			env:        map[string]string{"DOKKU_ARTEMIS_INSTANCE": "/dokku-moved"},
			workingDir: "/dokku-moved",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := ContainerArgs(Input{
				Definition: artemis,
				Scope: definition.Scope{
					ServiceName:   "lollipop",
					ContainerName: "dokku.artemis.lollipop",
					Host:          "dokku-artemis-lollipop",
					Image:         artemis.DefaultImage,
					ImageVersion:  artemis.DefaultImageVersion,
					HostRoot:      "/var/lib/dokku/services/artemis/lollipop",
					ServiceRoot:   "/var/lib/dokku/services/artemis/lollipop",
					Memory:        test.memory,
					ServiceMemory: test.serviceMemory,
					Target:        test.target,
					Port:          map[string]int{"native": 61616},
					Secret:        map[string]string{"password": "secret"},
				},
			})
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			if args.Entrypoint == nil || *args.Entrypoint != "" {
				t.Errorf("expected the image's entrypoint to be cleared, got %v", args.Entrypoint)
			}

			if args.WorkingDir != test.workingDir {
				t.Errorf("expected the working directory %q, got %q", test.workingDir, args.WorkingDir)
			}

			for name, expected := range test.env {
				if actual := args.Env[name]; actual != expected {
					t.Errorf("expected %s=%q, got %q", name, expected, actual)
				}
			}

			// an unset memory is left out rather than passed empty
			if test.memory == "" {
				if _, ok := args.Env["DOKKU_ARTEMIS_MEMORY"]; ok {
					t.Errorf("expected no memory to be passed, got %q", args.Env["DOKKU_ARTEMIS_MEMORY"])
				}
			}
		})
	}
}

// Elasticmq's seeded config reads where to keep its database from the
// environment, so the service is told where its data volume is mounted, and
// keeps its queues there wherever that is.
func TestElasticmqEnvironment(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	elasticmq, ok := loaded.Definition("elasticmq")
	if !ok {
		t.Fatal("expected an elasticmq definition")
	}

	tests := []struct {
		name     string
		target   map[string]string
		expected string
	}{
		{name: "nothing set", expected: "/data"},
		{name: "moved volume", target: map[string]string{"data": "/dokku-data"}, expected: "/dokku-data"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := ContainerArgs(Input{
				Definition: elasticmq,
				Scope: definition.Scope{
					ServiceName:   "lollipop",
					ContainerName: "dokku.elasticmq.lollipop",
					Host:          "dokku-elasticmq-lollipop",
					Image:         elasticmq.DefaultImage,
					ImageVersion:  elasticmq.DefaultImageVersion,
					HostRoot:      "/var/lib/dokku/services/elasticmq/lollipop",
					ServiceRoot:   "/var/lib/dokku/services/elasticmq/lollipop",
					Target:        test.target,
					Port:          map[string]int{"native": 9324},
				},
			})
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			if actual := args.Env["DOKKU_ELASTICMQ_DATA"]; actual != test.expected {
				t.Errorf("expected DOKKU_ELASTICMQ_DATA=%q, got %q", test.expected, actual)
			}
		})
	}
}

// Qdrant is told where each volume is, so that it keeps its data and snapshots
// wherever they are mounted rather than where the image would put them, and
// writes the file it marks a finished start with into its data rather than
// beside its binary. Config options are given to qdrant after the image's own
// command, rather than run in its place.
func TestQdrantEnvironment(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	qdrant, ok := loaded.Definition("qdrant")
	if !ok {
		t.Fatal("expected a qdrant definition")
	}

	tests := []struct {
		name   string
		target map[string]string
		env    map[string]string
	}{
		{
			name: "nothing set",
			env: map[string]string{
				"QDRANT__SERVICE__API_KEY":        "secret",
				"QDRANT__TELEMETRY_DISABLED":      "true",
				"QDRANT__STORAGE__STORAGE_PATH":   "/qdrant/storage",
				"QDRANT__STORAGE__SNAPSHOTS_PATH": "/qdrant/snapshots",
				"QDRANT_INIT_FILE_PATH":           "/qdrant/storage/.qdrant-initialized",
			},
		},
		{
			name:   "moved volumes",
			target: map[string]string{"data": "/dokku-data", "snapshots": "/dokku-snapshots"},
			env: map[string]string{
				"QDRANT__STORAGE__STORAGE_PATH":   "/dokku-data",
				"QDRANT__STORAGE__SNAPSHOTS_PATH": "/dokku-snapshots",
				"QDRANT_INIT_FILE_PATH":           "/dokku-data/.qdrant-initialized",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := ContainerArgs(Input{
				Definition:    qdrant,
				ConfigOptions: []string{"--disable-telemetry"},
				Scope: definition.Scope{
					ServiceName:   "lollipop",
					ContainerName: "dokku.qdrant.lollipop",
					Host:          "dokku-qdrant-lollipop",
					Image:         qdrant.DefaultImage,
					ImageVersion:  qdrant.DefaultImageVersion,
					HostRoot:      "/var/lib/dokku/services/qdrant/lollipop",
					ServiceRoot:   "/var/lib/dokku/services/qdrant/lollipop",
					Target:        test.target,
					Port:          map[string]int{"native": 6333, "grpc": 6334},
					Secret:        map[string]string{"password": "secret"},
				},
			})
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			for name, expected := range test.env {
				if actual := args.Env[name]; actual != expected {
					t.Errorf("expected %s=%q, got %q", name, expected, actual)
				}
			}

			expected := []string{qdrant.DefaultImage + ":" + qdrant.DefaultImageVersion, "./entrypoint.sh", "--disable-telemetry"}
			created := DockerCreateArgs(args)
			if actual := created[len(created)-len(expected):]; !slices.Equal(actual, expected) {
				t.Errorf("expected the container to run %v, got %v", expected, actual)
			}
		})
	}
}

// Documentdb makes its admin account from the root password when it makes the
// data directory, and is told where that directory is, inside the data volume
// rather than the volume itself, so that it keeps its cluster wherever the
// volume is mounted and apart from what a sidecar's image mounts there. It is told not to report its use, and
// the service's own password never reaches the container, since the service's
// account is made through the server once it runs.
func TestDocumentdbEnvironment(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	for _, name := range []string{"documentdb-pg17", "documentdb-pg18"} {
		documentdb, ok := loaded.Definition(name)
		if !ok {
			t.Fatalf("expected a %s definition", name)
		}

		tests := []struct {
			name     string
			target   map[string]string
			dataPath string
		}{
			{name: "nothing set", dataPath: "/data/cluster"},
			{name: "a moved volume", target: map[string]string{"data": "/dokku-data"}, dataPath: "/dokku-data/cluster"},
		}

		for _, test := range tests {
			t.Run(name+" "+test.name, func(t *testing.T) {
				args, err := ContainerArgs(Input{
					Definition: documentdb,
					Scope: definition.Scope{
						ServiceName:   "lollipop",
						ContainerName: "dokku.documentdb.lollipop",
						Host:          "dokku-documentdb-lollipop",
						Image:         documentdb.DefaultImage,
						ImageVersion:  documentdb.DefaultImageVersion,
						HostRoot:      "/var/lib/dokku/services/documentdb/lollipop",
						ServiceRoot:   "/var/lib/dokku/services/documentdb/lollipop",
						Target:        test.target,
						Port:          map[string]int{"native": 10260},
						Secret:        map[string]string{"password": "service-secret", "root_password": "root-secret"},
					},
				})
				if err != nil {
					t.Fatalf("unable to render: %s", err)
				}

				expected := map[string]string{
					"USERNAME":                   "admin",
					"PASSWORD":                   "root-secret",
					"DATA_PATH":                  test.dataPath,
					"DOCUMENTDB_USAGE_TELEMETRY": "false",
				}
				for key, value := range expected {
					if actual := args.Env[key]; actual != value {
						t.Errorf("expected %s=%q, got %q", key, value, actual)
					}
				}

				for _, arg := range DockerCreateArgs(args) {
					if strings.Contains(arg, "service-secret") {
						t.Errorf("expected the service's password to be kept out of the container, found it in %q", arg)
					}

					// docker is handed each variable's name, and reads its value
					// from its own environment rather than its argv
					if strings.Contains(arg, "root-secret") {
						t.Errorf("expected the root password kept off docker's command line, found it in %q", arg)
					}
				}

				if !slices.Contains(DockerCreateArgs(args), "--env=PASSWORD") {
					t.Errorf("expected docker to be told to pass PASSWORD on, got %q", DockerCreateArgs(args))
				}
			})
		}
	}
}

// Etcd is given every setting as a flag, since it refuses to start when a flag
// and its ETCD_ variable are both set. It is told where its data volume is, so
// that it keeps its data wherever the volume is mounted, and to compact its
// history on its own. Its peer port is kept to the container, and the address
// it hands a client is the one a linked app reaches it on. Config options come
// after every one of these, so that one given twice is the operator's.
func TestEtcdCommand(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	etcd, ok := loaded.Definition("etcd")
	if !ok {
		t.Fatal("expected an etcd definition")
	}

	tests := []struct {
		name    string
		target  map[string]string
		dataDir string
	}{
		{name: "nothing set", dataDir: "/var/lib/etcd"},
		{name: "a moved volume", target: map[string]string{"data": "/dokku-data"}, dataDir: "/dokku-data"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := ContainerArgs(Input{
				Definition:    etcd,
				ConfigOptions: []string{"--auto-compaction-retention=24h"},
				Scope: definition.Scope{
					ServiceName:   "lollipop",
					ContainerName: "dokku.etcd.lollipop",
					Host:          "dokku-etcd-lollipop",
					Image:         etcd.DefaultImage,
					ImageVersion:  etcd.DefaultImageVersion,
					HostRoot:      "/var/lib/dokku/services/etcd/lollipop",
					ServiceRoot:   "/var/lib/dokku/services/etcd/lollipop",
					Target:        test.target,
					Port:          map[string]int{"native": 2379},
					Secret:        map[string]string{"password": "secret"},
				},
			})
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			for name := range args.Env {
				if strings.HasPrefix(name, "ETCD_") {
					t.Errorf("expected every setting to be a flag, found %s in the environment", name)
				}
			}

			expected := []string{
				etcd.DefaultImage + ":" + etcd.DefaultImageVersion,
				"/usr/local/bin/etcd",
				"--data-dir=" + test.dataDir,
				"--name=dokku",
				"--listen-client-urls=http://0.0.0.0:2379",
				"--advertise-client-urls=http://dokku-etcd-lollipop:2379",
				"--listen-peer-urls=http://127.0.0.1:2380",
				"--initial-advertise-peer-urls=http://127.0.0.1:2380",
				"--initial-cluster=dokku=http://127.0.0.1:2380",
				"--auto-compaction-mode=periodic",
				"--auto-compaction-retention=1h",
				"--auto-compaction-retention=24h",
			}
			created := DockerCreateArgs(args)
			if actual := created[len(created)-len(expected):]; !slices.Equal(actual, expected) {
				t.Errorf("expected the container to run %v, got %v", expected, actual)
			}

			// the password is only ever given to etcd through its api
			for _, arg := range created {
				if strings.Contains(arg, "secret") {
					t.Errorf("expected the password to be kept out of the container, found it in %q", arg)
				}
			}
		})
	}
}

// The cassandra start script is told the memory it sizes the heap from, and
// where each volume is, so that cassandra reads its configuration, keeps its
// data and finds its certificate wherever they are mounted rather than where
// the image would put them.
func TestCassandraEnvironment(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	cassandra, ok := loaded.Definition("cassandra")
	if !ok {
		t.Fatal("expected a cassandra definition")
	}

	tests := []struct {
		name          string
		memory        string
		serviceMemory string
		target        map[string]string
		env           map[string]string
	}{
		{
			name: "nothing set",
			env:  map[string]string{"CASSANDRA_CONF": "/etc/dokku-cassandra", "DOKKU_CASSANDRA_DATA": "/var/lib/cassandra", "DOKKU_CASSANDRA_CERTS": "/certs", "DOKKU_CASSANDRA_KEYSPACE": "lollipop"},
		},
		{
			name:          "a service memory and a limit",
			memory:        "4096",
			serviceMemory: "1536",
			env:           map[string]string{"DOKKU_CASSANDRA_MEMORY": "4096", "DOKKU_CASSANDRA_SERVICE_MEMORY": "1536"},
		},
		{
			name:   "moved volumes",
			target: map[string]string{"data": "/dokku-data", "config": "/dokku-config", "certs": "/dokku-certs"},
			env:    map[string]string{"CASSANDRA_CONF": "/dokku-config", "DOKKU_CASSANDRA_DATA": "/dokku-data", "DOKKU_CASSANDRA_CERTS": "/dokku-certs"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := ContainerArgs(Input{
				Definition: cassandra,
				Scope: definition.Scope{
					ServiceName:   "lollipop",
					ContainerName: "dokku.cassandra.lollipop",
					Host:          "dokku-cassandra-lollipop",
					Database:      "lollipop",
					Image:         cassandra.DefaultImage,
					ImageVersion:  cassandra.DefaultImageVersion,
					HostRoot:      "/var/lib/dokku/services/cassandra/lollipop",
					ServiceRoot:   "/var/lib/dokku/services/cassandra/lollipop",
					Memory:        test.memory,
					ServiceMemory: test.serviceMemory,
					Target:        test.target,
					Port:          map[string]int{"native": 9042},
					Secret:        map[string]string{"password": "secret", "root_password": "root"},
				},
			})
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			for name, expected := range test.env {
				if actual := args.Env[name]; actual != expected {
					t.Errorf("expected %s=%q, got %q", name, expected, actual)
				}
			}

			// an unset memory is left out rather than passed empty, which the
			// start script reads as no memory at all
			if test.memory == "" {
				for _, name := range []string{"DOKKU_CASSANDRA_MEMORY", "DOKKU_CASSANDRA_SERVICE_MEMORY"} {
					if _, ok := args.Env[name]; ok {
						t.Errorf("expected no %s to be passed, got %q", name, args.Env[name])
					}
				}
			}
		})
	}
}

// A moved volume is mounted at its new path and every path the definition
// names for it follows, so redis reads its own config and writes its dump
// where the data is mounted rather than into the container.
func TestContainerArgsMountsAMovedVolume(t *testing.T) {
	input := withoutPayload(redisInput(t))
	input.Scope.Target = map[string]string{"data": "/redis-data"}

	args, err := ContainerArgs(input)
	if err != nil {
		t.Fatalf("unable to render: %s", err)
	}

	argv := strings.Join(DockerCreateArgs(args), "\n")
	for _, expected := range []string{
		"--volume=/var/lib/dokku/services/redis/lollipop/data:/redis-data\n",
		"--volume=/var/lib/dokku/services/redis/lollipop/config:/usr/local/etc/redis\n",
		"--workdir=/redis-data\n",
		"redis-server\n/usr/local/etc/redis/redis.conf\n--bind\n0.0.0.0",
	} {
		if !strings.Contains(argv, expected) {
			t.Errorf("expected %q in the argv, got:\n%s", expected, argv)
		}
	}

	if strings.Contains(argv, "lollipop/data:/data") {
		t.Errorf("expected nothing mounted at the path the volume left, got:\n%s", argv)
	}

	input.Scope.Target = map[string]string{"config": "/etc/redis"}
	args, err = ContainerArgs(input)
	if err != nil {
		t.Fatalf("unable to render: %s", err)
	}

	argv = strings.Join(DockerCreateArgs(args), "\n")
	if !strings.Contains(argv, "redis-server\n/etc/redis/redis.conf\n") {
		t.Errorf("expected the config read from where it is mounted, got:\n%s", argv)
	}
}

// What stands in for the service is given the same volumes the service is, so
// an offline import writes to the path the service reads.
func TestServiceVolumesFollowAMovedVolume(t *testing.T) {
	input := redisInput(t)
	input.Scope.Target = map[string]string{"data": "/redis-data"}
	input.Scope.Mounts = []string{"/srv/extra:/opt/extra"}

	volumes, err := ServiceVolumes(input)
	if err != nil {
		t.Fatalf("unable to resolve: %s", err)
	}

	joined := strings.Join(volumes, " ")
	for _, expected := range []string{
		"/var/lib/dokku/services/redis/lollipop/data:/redis-data",
		"/var/lib/dokku/services/redis/lollipop/config:/usr/local/etc/redis",
		"/usr/local/bin/dokku-redis-import:ro",
	} {
		if !strings.Contains(joined, expected) {
			t.Errorf("expected %q among the volumes, got %v", expected, volumes)
		}
	}

	// only the service is given what the operator mounted
	if strings.Contains(joined, "/srv/extra") {
		t.Errorf("expected the operator's mounts left out, got %v", volumes)
	}
}

// Memcached's cache is the service memory. A service made before there was one
// sized its cache by its memory limit and keeps doing so, and one with neither
// keeps the 64 megabytes the bash plugin gave it rather than being told to
// hold nothing.
func TestMemcachedCacheFollowsTheServiceMemory(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	found, ok := loaded.Definition("memcached")
	if !ok {
		t.Fatal("expected a memcached definition")
	}

	tests := []struct {
		name          string
		memory        string
		serviceMemory string
		expected      string
	}{
		{name: "neither", expected: "64"},
		{name: "a limit", memory: "512", expected: "512"},
		{name: "a service memory", serviceMemory: "256", expected: "256"},
		{name: "a service memory and a limit", memory: "512", serviceMemory: "256", expected: "256"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := ContainerArgs(Input{
				Definition: found,
				Scope: definition.Scope{
					ServiceName:   "lollipop",
					ContainerName: "dokku.memcached.lollipop",
					Image:         "memcached",
					ImageVersion:  "1.6.45",
					HostRoot:      "/var/lib/dokku/services/memcached/lollipop",
					ServiceRoot:   "/var/lib/dokku/services/memcached/lollipop",
					Memory:        test.memory,
					ServiceMemory: test.serviceMemory,
				},
			})
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			expected := []string{"memcached", "-m", test.expected}
			if strings.Join(args.Command, " ") != strings.Join(expected, " ") {
				t.Errorf("expected the command %q, got %q", expected, args.Command)
			}
		})
	}
}

// Redis is only told a maxmemory when the service has a service memory, after
// its config file so that it wins over a maxmemory line there. Without one the
// arguments are left out, and redis keeps whatever its config says.
func TestRedisMaxmemoryFollowsTheServiceMemory(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	found, ok := loaded.Definition("redis")
	if !ok {
		t.Fatal("expected a redis definition")
	}

	tests := []struct {
		name          string
		serviceMemory string
		expected      []string
	}{
		{name: "none", expected: []string{"redis-server", "/usr/local/etc/redis/redis.conf", "--bind", "0.0.0.0", "--aclfile", "/data/users.acl"}},
		{name: "a service memory", serviceMemory: "256", expected: []string{"redis-server", "/usr/local/etc/redis/redis.conf", "--bind", "0.0.0.0", "--aclfile", "/data/users.acl", "--maxmemory", "256mb"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := ContainerArgs(Input{
				Definition: found,
				Scope: definition.Scope{
					ServiceName:   "lollipop",
					ContainerName: "dokku.redis.lollipop",
					Image:         "redis",
					ImageVersion:  "8.0.0",
					HostRoot:      "/var/lib/dokku/services/redis/lollipop",
					ServiceRoot:   "/var/lib/dokku/services/redis/lollipop",
					ServiceMemory: test.serviceMemory,
				},
			})
			if err != nil {
				t.Fatalf("unable to render: %s", err)
			}

			if strings.Join(args.Command, " ") != strings.Join(test.expected, " ") {
				t.Errorf("expected the command %q, got %q", test.expected, args.Command)
			}
		})
	}
}

// Nats reads its credentials from a config file rather than its command line,
// where every user on the host could read the password. The file is written
// each time the container is made and is readable by its owner alone, and the
// password is quoted, since nats would read a bare one of digits as a number.
func TestNatsCredentialsAreKeptInAConfig(t *testing.T) {
	loaded, err := registry.Load(registry.LoadInput{})
	if err != nil {
		t.Fatalf("unable to load the registry: %s", err)
	}

	nats, ok := loaded.Definition("nats")
	if !ok {
		t.Fatal("expected a nats definition")
	}

	for password, expected := range map[string]string{
		"12345":       `password: "12345"`,
		`a b"c\d`:     `password: "a b\"c\\d"`,
		"hunter2abcd": `password: "hunter2abcd"`,
	} {
		input := Input{
			Definition: nats,
			Scope: definition.Scope{
				ServiceName:   "lollipop",
				ContainerName: "dokku.nats.lollipop",
				Image:         nats.DefaultImage,
				ImageVersion:  nats.DefaultImageVersion,
				HostRoot:      "/var/lib/dokku/services/nats/lollipop",
				ServiceRoot:   "/var/lib/dokku/services/nats/lollipop",
				Port:          map[string]int{"native": 4222},
				Secret:        map[string]string{"password": password},
			},
		}

		configs, err := Configs(input)
		if err != nil {
			t.Fatalf("unable to render the configs: %s", err)
		}

		if len(configs) != 1 {
			t.Fatalf("expected one config, got %d", len(configs))
		}

		config := configs[0]
		if config.Path != "/var/lib/dokku/services/nats/lollipop/config/dokku.conf" || !config.Rewrite || config.Mode != 0600 {
			t.Errorf("expected the credentials rewritten at config/dokku.conf with mode 0600, got %s rewrite=%t mode=%v", config.Path, config.Rewrite, config.Mode)
		}

		if !strings.Contains(config.Content, `user: "lollipop"`) || !strings.Contains(config.Content, expected) {
			t.Errorf("expected the config to hold %s, got:\n%s", expected, config.Content)
		}

		args, err := ContainerArgs(input)
		if err != nil {
			t.Fatalf("unable to render: %s", err)
		}

		for _, arg := range DockerCreateArgs(args) {
			if strings.Contains(arg, password) {
				t.Errorf("expected the password kept off the command line, found it in %q", arg)
			}
		}
	}
}

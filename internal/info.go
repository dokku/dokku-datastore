package internal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dokku/dokku-datastore/internal/service"
	"github.com/dokku/dokku/plugins/common"
)

// InfoKey is one entry the info command answers, and the description its flag
// carries
type InfoKey struct {
	// Name is the key as info names it, and the flag that selects it
	Name string

	// Description is what the key holds, as the flag documents it
	Description string
}

// InfoKeys are every key the info command answers, the ones service.Info
// supplies included.
//
// The command generates its flags from this list rather than declaring them one
// by one, so a key can never end up without a flag - which is the hole info
// carried for as long as it returned config-options without accepting
// --config-options. Every property the set command writes is named here, so
// anything that can be set can be read back.
var InfoKeys = []InfoKey{
	{Name: "backend", Description: "show the execution backend the service was created with"},
	{Name: "backup-access-key-id-fingerprint", Description: "show a sha256 fingerprint of the stored backup access key id"},
	{Name: "backup-auth-fingerprint", Description: "show a sha256 fingerprint of the stored backup access key id and secret"},
	{Name: "backup-authenticated", Description: "show whether backup credentials are stored for the service"},
	{Name: "backup-bucket", Description: "show the bucket scheduled backups are shipped to"},
	{Name: "backup-default-region", Description: "show the region backups authenticate against"},
	{Name: "backup-encrypted", Description: "show whether scheduled backups are encrypted with a passphrase"},
	{Name: "backup-encryption-fingerprint", Description: "show a sha256 fingerprint of the stored backup passphrase"},
	{Name: "backup-endpoint-url", Description: "show the s3-compatible endpoint backups are shipped to"},
	{Name: "backup-keyserver", Description: "show the keyserver backup public keys are fetched from"},
	{Name: "backup-mailto", Description: "show who cron mails the output of scheduled backups to in place of the global MAILTO"},
	{Name: "backup-all-databases", Description: "show whether backups hold every database in the service rather than only the one named for it"},
	{Name: "backup-object-name", Description: "show the name backups are uploaded under in place of the default"},
	{Name: "backup-public-key-id", Description: "show the gpg public key id backups are encrypted with"},
	{Name: "backup-schedule", Description: "show the cron schedule backups run on"},
	{Name: "backup-schedules", Description: "show every scheduled backup, as id, schedule, bucket and use-iam"},
	{Name: "backup-secret-access-key-fingerprint", Description: "show a sha256 fingerprint of the stored backup secret access key"},
	{Name: "backup-signature-version", Description: "show the signature version backups authenticate with"},
	{Name: "backup-storage-class", Description: "show the s3 storage class backups are uploaded with"},
	{Name: "backup-timestamp", Description: "show whether backups are uploaded under a key ending in the time they started"},
	{Name: "backup-use-iam", Description: "show whether scheduled backups authenticate with an instance role"},
	{Name: "config-dir", Description: "show the service configuration directory"},
	{Name: "config-options", Description: "show the config options the service container is run with"},
	{Name: "custom-env", Description: "show the custom environment the service container is run with"},
	{Name: "data-dir", Description: "show the service data directory"},
	{Name: "database-name", Description: "show the name of the database inside the service"},
	{Name: "databases", Description: "show the databases an app can be linked to in the service, space separated"},
	{Name: "definition", Description: "show the definition the service was created with"},
	{Name: "dsn", Description: "show the service DSN"},
	{Name: "enabled-plugins", Description: "show the plugins the service runs, all when it runs every plugin its image ships"},
	{Name: "export-args", Description: "show the extra arguments every export of the service is run with"},
	{Name: "expose-host", Description: "show the host the exposed DSN names"},
	{Name: "expose-mode", Description: "show whether exposed ports are published through an ambassador or directly by the service container"},
	{Name: "exposed-dsn", Description: "show the DSN the service is reached at through its exposed ports"},
	{Name: "exposed-ports", Description: "show service exposed ports"},
	{Name: "id", Description: "show the service container id"},
	{Name: "image", Description: "show the image the service runs"},
	{Name: "image-version", Description: "show the image version the service was created with"},
	{Name: "import-args", Description: "show the extra arguments every import into the service is run with"},
	{Name: "initial-network", Description: "show the initial network being connected to"},
	{Name: "internal-ip", Description: "show the service internal ip"},
	{Name: "labels", Description: "show the docker labels the service container is made with beyond dokku's own, as a json object"},
	{Name: "links", Description: "show the service app links"},
	{Name: "log-driver", Description: "show the docker logging driver the service container is run with"},
	{Name: "log-opt", Description: "show the docker log options the service container is run with"},
	{Name: "memory", Description: "show the memory limit the service container is run with"},
	{Name: "mounts", Description: "show the host paths and docker volumes mounted into the service container"},
	{Name: "password-fingerprint", Description: "show a sha256 fingerprint of the service password"},
	{Name: "port-bind-address", Description: "show the address exposed ports without one of their own are bound on"},
	{Name: "port-source-range", Description: "show the only range of client addresses the exposed ports accept"},
	{Name: "post-create-network", Description: "show the networks to attach to after service container creation"},
	{Name: "post-start-network", Description: "show the networks to attach to after service container start"},
	{Name: "restart-policy", Description: "show the restart policy the service container is run with"},
	{Name: "root-password-fingerprint", Description: "show a sha256 fingerprint of the service root password"},
	{Name: "service", Description: "show the name of the service"},
	{Name: "service-memory", Description: "show the memory in megabytes the datastore itself is told to use"},
	{Name: "service-root", Description: "show the service root directory"},
	{Name: "shm-size", Description: "show the shared memory size the service container is run with"},
	{Name: "status", Description: "show the service running status"},
	{Name: "users", Description: "show the users an app can be linked as in the service, space separated"},
	{Name: "version", Description: "show the service image version"},
	{Name: "volume-targets", Description: "show the container paths the service's volumes are mounted at in place of the definition's"},
	{Name: "wait-timeout", Description: "show the seconds the service is waited on to become ready"},
}

// InfoKeyNames returns the keys info answers, in the order they are declared
func InfoKeyNames() []string {
	names := make([]string, 0, len(InfoKeys))
	for _, key := range InfoKeys {
		names = append(names, key.Name)
	}

	return names
}

// InfoInput is the input for the Info function
type InfoInput struct {
	// Datastore is the service to get the information for
	Datastore *service.Datastore

	// ServiceName is the name of the service to get the information for
	ServiceName string
}

// Info returns the state of a service.
//
// It builds on service.Info, which answers the connection oriented keys and is
// all the service package can answer without knowing how backups are stored,
// and adds what that has no way of saying: every property the set command
// writes, the state recorded when the service was created, and the backup
// settings. The dsn and exposed-dsn carry the service's password, since they
// are what a client connects with. The backup credentials and passphrase are
// not reported - they are reported as being present and as a sha256
// fingerprint, never as their values.
//
// It returns no error. A service whose container is gone, or whose files were
// never written, reports an empty value rather than failing, because a report
// of a service in a bad state is what says it is in one.
func Info(ctx context.Context, input InfoInput) map[string]string {
	info := service.Info(ctx, service.InfoInput{
		Datastore:   input.Datastore,
		ServiceName: input.ServiceName,
	})

	serviceFiles := service.Files(input.Datastore, input.ServiceName)
	serviceFolders := service.Folders(input.Datastore, input.ServiceName)
	commandPrefix := input.Datastore.Properties().CommandPrefix

	info["service"] = input.ServiceName
	info["backend"] = common.ReadFirstLine(serviceFiles.Backend)
	info[service.KeyserverProperty] = service.Keyserver(input.Datastore, input.ServiceName)
	info[service.BackupStorageClassProperty] = service.BackupStorageClass(input.Datastore, input.ServiceName)
	info[service.BackupObjectNameProperty] = service.BackupObjectName(input.Datastore, input.ServiceName)
	info[service.BackupTimestampProperty] = strconv.FormatBool(service.BackupTimestamp(input.Datastore, input.ServiceName))
	info[service.BackupAllDatabasesProperty] = strconv.FormatBool(service.BackupAllDatabases(input.Datastore, input.ServiceName))
	info["custom-env"] = customEnv(serviceFiles.Env)
	info["database-name"] = service.DatabaseName(input.Datastore, input.ServiceName)
	// the names alone: a user's password reaches an app through its url, and
	// is never printed here
	info["databases"] = service.DatabasesSummary(input.Datastore, input.ServiceName)
	info["users"] = strings.Join(service.Users(input.Datastore, input.ServiceName), " ")
	info["definition"] = common.ReadFirstLine(serviceFiles.Definition)
	info["image"] = common.ReadFirstLine(serviceFiles.Image)
	info["image-version"] = common.ReadFirstLine(serviceFiles.ImageVersion)
	// what was set rather than what the container ended up with: settling that
	// needs a daemon and a plugn trigger, and this is the one report that has to
	// answer for a service whose container is gone. The readme says what an
	// unset value inherits
	info[service.LogDriverProperty] = common.PropertyGet(commandPrefix, input.ServiceName, service.LogDriverProperty)
	info[service.LogOptProperty] = common.PropertyGet(commandPrefix, input.ServiceName, service.LogOptProperty)
	info[service.RestartPolicyProperty] = service.ServiceRestartPolicy(input.Datastore, input.ServiceName)
	// a property that cannot be read reports as empty, the way the mounts do
	labels, _ := service.ServiceLabels(input.Datastore, input.ServiceName)
	info[service.LabelsProperty] = service.FormatLabels(labels)
	info[service.WaitTimeoutProperty] = service.ServiceWaitTimeout(input.Datastore, input.ServiceName)
	info[service.PortBindAddressProperty] = service.ServicePortBindAddress(input.Datastore, input.ServiceName)
	info[service.PortSourceRangeProperty] = service.ServicePortSourceRange(input.Datastore, input.ServiceName)
	// as it was set, like every other property. The host the exposed dsn falls
	// back to when it is unset shows in the dsn itself
	info[service.ExposeHostProperty] = service.ServiceExposeHost(input.Datastore, input.ServiceName)
	// the mode the service is published with, which is the ambassador when it
	// was never set
	info[service.ExposeModeProperty] = service.ServiceExposeMode(input.Datastore, input.ServiceName)
	info[service.ExportArgsProperty] = service.ServiceExtraArgs(input.Datastore, input.ServiceName, service.ExportArgsProperty)
	info[service.ImportArgsProperty] = service.ServiceExtraArgs(input.Datastore, input.ServiceName, service.ImportArgsProperty)
	info["memory"] = common.ReadFirstLine(serviceFiles.Memory)
	// every field, in the grammar the mount command reads, rather than only the
	// ones docker is handed. A property that cannot be read reports as empty,
	// the way every other value here does
	mounts, _ := service.ServiceMounts(input.Datastore, input.ServiceName)
	info["mounts"] = service.MountSpecs(mounts)
	info[service.ServiceMemoryProperty] = common.ReadFirstLine(serviceFiles.ServiceMemory)
	info["shm-size"] = common.ReadFirstLine(serviceFiles.ShmSize)
	info[service.EnabledPluginsProperty] = service.EnabledPlugins(input.Datastore, input.ServiceName)
	// only the volumes the service moved, as it was set. Where the rest are
	// mounted is the definition's to say, and data-dir and config-dir are where
	// they live on the host either way
	info[service.VolumeTargetsProperty] = strings.TrimSpace(common.PropertyGet(commandPrefix, input.ServiceName, service.VolumeTargetsProperty))

	// authenticated only when a backup would find both halves of the pair, since
	// it refuses to run with either one missing. Each secret is fingerprinted
	// on its own, as a backup reads it, so tooling that holds one candidate can
	// tell whether setting that value would change anything. The digest is not
	// reversible, so the stored value is not in the report. The pair is also
	// fingerprinted together, which is what backup-auth stores in one call.
	accessKeyID := filepath.Join(serviceFolders.Backup, accessKeyIDFile)
	secretAccessKey := filepath.Join(serviceFolders.Backup, secretAccessKeyFile)
	info["backup-access-key-id-fingerprint"] = storedFingerprint(accessKeyID)
	info["backup-secret-access-key-fingerprint"] = storedFingerprint(secretAccessKey)
	authenticated := common.FileExists(accessKeyID) && common.FileExists(secretAccessKey)
	info["backup-authenticated"] = strconv.FormatBool(authenticated)
	info["backup-auth-fingerprint"] = ""
	if authenticated {
		info["backup-auth-fingerprint"] = fingerprint(common.ReadFirstLine(accessKeyID), common.ReadFirstLine(secretAccessKey))
	}
	info["backup-default-region"] = common.ReadFirstLine(filepath.Join(serviceFolders.Backup, defaultRegionFile))
	info["backup-signature-version"] = common.ReadFirstLine(filepath.Join(serviceFolders.Backup, signatureVersionFile))
	info["backup-endpoint-url"] = common.ReadFirstLine(filepath.Join(serviceFolders.Backup, endpointURLFile))

	encryptionKey := filepath.Join(serviceFolders.BackupEncryption, encryptionKeyFile)
	info["backup-encrypted"] = strconv.FormatBool(common.FileExists(encryptionKey))
	info["backup-encryption-fingerprint"] = storedFingerprint(encryptionKey)
	info["backup-public-key-id"] = common.ReadFirstLine(filepath.Join(serviceFolders.BackupEncryption, publicKeyIDFile))

	// the passwords as the backup credentials are, so tooling can tell whether
	// setting one would change it without the report carrying it. The dsn
	// still carries the password, since it is what a client connects with
	info["password-fingerprint"] = secretFingerprint(input.Datastore, input.ServiceName, "password")
	info["root-password-fingerprint"] = secretFingerprint(input.Datastore, input.ServiceName, "root_password")

	schedule, _ := ReadBackupSchedule(input.Datastore, input.ServiceName)
	info["backup-schedule"] = schedule.Schedule
	info["backup-bucket"] = schedule.BucketName
	info["backup-use-iam"] = strconv.FormatBool(schedule.UseIAM)
	info["backup-mailto"] = service.BackupMailto(input.Datastore, input.ServiceName)
	// a schedules file that does not decode still leaves the default schedule,
	// which is what this line is built from
	schedules, _ := ReadBackupSchedules(input.Datastore, input.ServiceName)
	info["backup-schedules"] = FormatBackupSchedules(schedules)

	return info
}

// secretFingerprint is the fingerprint of one of the service's passwords, and
// empty for a datastore that has no such password
func secretFingerprint(s *service.Datastore, serviceName string, name string) string {
	secret, ok := s.Definition.Dokku.Secrets[name]
	if !ok {
		return ""
	}

	return storedFingerprint(s.SecretFile(serviceName, secret))
}

// storedFingerprint is the fingerprint of the first line of a stored
// secret, and empty when the file is absent. A missing file is left empty, so
// an unset credential stays distinct from one that was stored.
func storedFingerprint(filename string) string {
	if !common.FileExists(filename) {
		return ""
	}

	return fingerprint(common.ReadFirstLine(filename))
}

// backupFingerprint is the lowercase hex sha256 of the values joined by
// newlines, with no trailing newline. A stored value is a single line, so the
// join is unambiguous. One value is what `printf '%s' "$a" | sha256sum` prints,
// and two are what `printf '%s\n%s' "$a" "$b" | sha256sum` prints.
func fingerprint(values ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(values, "\n")))
	return hex.EncodeToString(sum[:])
}

// customEnv renders the environment a service was created with the way the
// create command takes it, since the table info prints cannot carry the
// newlines the file is written with
func customEnv(filename string) string {
	lines, err := common.FileToSlice(filename)
	if err != nil {
		return ""
	}

	return strings.Join(lines, ";")
}

package internal

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dokku/dokku-datastore/internal/service"
	"github.com/dokku/dokku/plugins/common"
	"github.com/mitchellh/cli"
)

// linkedServices points the package at a temporary services root and writes the
// links file of every service named, so a trigger runs over a known set rather
// than over whatever the host happens to have.
func linkedServices(t *testing.T, links map[string][]string) *service.Datastore {
	t.Helper()

	return linkedServicesOf(t, service.Datastores["redis"], links)
}

// linkedServicesOf is linkedServices for a datastore other than redis, such as
// one with a jdbc driver
func linkedServicesOf(t *testing.T, datastore *service.Datastore, links map[string][]string) *service.Datastore {
	t.Helper()

	withDataRoot(t)

	for serviceName, apps := range links {
		if err := os.MkdirAll(service.Folders(datastore, serviceName).Root, 0755); err != nil {
			t.Fatalf("failed to create the service root: %s", err)
		}

		for _, appName := range apps {
			input := service.LinkedAppsInput{Datastore: datastore, ServiceName: serviceName}
			if err := service.AddLinkedApp(t.Context(), input, appName); err != nil {
				t.Fatalf("failed to link %s to %s: %s", appName, serviceName, err)
			}
		}
	}

	return datastore
}

// triggerInput carries a usable logger, since RemoveAppLinks reports each
// service it touches and would otherwise report it to nothing at all
func triggerInput(datastore *service.Datastore) TriggerInput {
	return TriggerInput{Datastore: datastore, Logger: Ui{Ui: cli.NewMockUi()}}
}

func cronEntriesInput(datastore *service.Datastore, entryFormat string) CronEntriesInput {
	return CronEntriesInput{TriggerInput: triggerInput(datastore), EntryFormat: entryFormat}
}

func assertLinkedApps(t *testing.T, datastore *service.Datastore, serviceName string, expected []string) {
	t.Helper()

	input := service.LinkedAppsInput{Datastore: datastore, ServiceName: serviceName}
	if actual := service.LinkedApps(t.Context(), input); !slices.Equal(actual, expected) {
		t.Errorf("expected %s to be linked to %v, got %v", serviceName, expected, actual)
	}
}

func assertRecordedKeys(t *testing.T, datastore *service.Datastore, serviceName string, appName string, expected []string) {
	t.Helper()

	if actual := service.LinkConfigKeys(datastore, serviceName, appName); !slices.Equal(actual, expected) {
		t.Errorf("expected %s to record %v for %s, got %v", serviceName, expected, appName, actual)
	}
}

func TestCopyAppLinks(t *testing.T) {
	tests := []struct {
		name     string
		links    map[string][]string
		expected map[string][]string
	}{
		{
			name:     "a service the app is linked to",
			links:    map[string][]string{"lollipop": {"my-app"}},
			expected: map[string][]string{"lollipop": {"my-app", "renamed-app"}},
		},
		{
			// the trigger is handed every service of the datastore, so one the
			// app never used has to come through untouched
			name:     "a service the app is not linked to",
			links:    map[string][]string{"lollipop": {"my-app"}, "gobstopper": {"other-app"}},
			expected: map[string][]string{"lollipop": {"my-app", "renamed-app"}, "gobstopper": {"other-app"}},
		},
		{
			name:     "no service links the app",
			links:    map[string][]string{"lollipop": {"other-app"}},
			expected: map[string][]string{"lollipop": {"other-app"}},
		},
		{
			name:     "a new name that is linked already",
			links:    map[string][]string{"lollipop": {"my-app", "renamed-app"}},
			expected: map[string][]string{"lollipop": {"my-app", "renamed-app"}},
		},
		{
			name:     "a service with no links file at all",
			links:    map[string][]string{"lollipop": {}},
			expected: map[string][]string{"lollipop": {}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			datastore := linkedServices(t, test.links)

			if err := CopyAppLinks(t.Context(), triggerInput(datastore), "my-app", "renamed-app"); err != nil {
				t.Fatalf("failed to copy the app links: %s", err)
			}

			for serviceName, expected := range test.expected {
				assertLinkedApps(t, datastore, serviceName, expected)
			}
		})
	}
}

func TestRemoveAppLinks(t *testing.T) {
	datastore := linkedServices(t, map[string][]string{
		"lollipop":    {"my-app", "other-app"},
		"gobstopper":  {"my-app"},
		"everlasting": {"other-app"},
	})
	for _, serviceName := range []string{"lollipop", "gobstopper"} {
		if err := service.SetLinkConfigKeys(datastore, serviceName, "my-app", []string{"REDIS_URL"}); err != nil {
			t.Fatalf("failed to record the keys: %s", err)
		}
	}
	if err := service.SetLinkConfigKeys(datastore, "lollipop", "other-app", []string{"REDIS_URL"}); err != nil {
		t.Fatalf("failed to record the keys: %s", err)
	}

	if err := RemoveAppLinks(t.Context(), triggerInput(datastore), "my-app"); err != nil {
		t.Fatalf("failed to remove the app links: %s", err)
	}

	assertLinkedApps(t, datastore, "lollipop", []string{"other-app"})
	assertLinkedApps(t, datastore, "gobstopper", []string{})
	assertLinkedApps(t, datastore, "everlasting", []string{"other-app"})

	// the keys go with the app, and another app's are kept
	assertRecordedKeys(t, datastore, "lollipop", "my-app", nil)
	assertRecordedKeys(t, datastore, "gobstopper", "my-app", nil)
	assertRecordedKeys(t, datastore, "lollipop", "other-app", []string{"REDIS_URL"})
}

// The two halves of a rename, in the order dokku runs them: this trigger, and
// then the pre-delete that fires when the old app is destroyed a moment later.
// Reading the first half on its own is what made the old name look like it was
// left behind for good.
func TestARenameLeavesOnlyTheNewName(t *testing.T) {
	datastore := linkedServices(t, map[string][]string{"lollipop": {"my-app"}})
	input := triggerInput(datastore)
	if err := service.SetLinkConfigKeys(datastore, "lollipop", "my-app", []string{"MB_DB_CONNECTION_URI"}); err != nil {
		t.Fatalf("failed to record the keys: %s", err)
	}

	if err := CopyAppLinks(t.Context(), input, "my-app", "renamed-app"); err != nil {
		t.Fatalf("failed to copy the app links: %s", err)
	}

	if err := RemoveAppLinks(t.Context(), input, "my-app"); err != nil {
		t.Fatalf("failed to remove the app links: %s", err)
	}

	assertLinkedApps(t, datastore, "lollipop", []string{"renamed-app"})
	assertRecordedKeys(t, datastore, "lollipop", "renamed-app", []string{"MB_DB_CONNECTION_URI"})
	assertRecordedKeys(t, datastore, "lollipop", "my-app", nil)
}

// The jdbc keys are recorded apart from the url's, and follow a rename the same
// way, so that unlinking the renamed app still unsets them
func TestARenameCarriesTheJDBCKeys(t *testing.T) {
	datastore := linkedServices(t, map[string][]string{"lollipop": {"my-app"}})
	input := triggerInput(datastore)
	jdbcKeys := []string{"JDBC_REDIS_PASSWORD", "JDBC_REDIS_URL", "JDBC_REDIS_USERNAME"}
	if err := service.SetLinkConfigKeys(datastore, "lollipop", "my-app", []string{"REDIS_URL"}); err != nil {
		t.Fatalf("failed to record the keys: %s", err)
	}
	if err := service.SetLinkJDBCConfigKeys(datastore, "lollipop", "my-app", jdbcKeys); err != nil {
		t.Fatalf("failed to record the jdbc keys: %s", err)
	}

	if err := CopyAppLinks(t.Context(), input, "my-app", "renamed-app"); err != nil {
		t.Fatalf("failed to copy the app links: %s", err)
	}

	if err := RemoveAppLinks(t.Context(), input, "my-app"); err != nil {
		t.Fatalf("failed to remove the app links: %s", err)
	}

	if actual := service.LinkJDBCConfigKeys(datastore, "lollipop", "renamed-app"); !slices.Equal(actual, jdbcKeys) {
		t.Errorf("expected the renamed app to record %v, got %v", jdbcKeys, actual)
	}
	if actual := service.LinkJDBCConfigKeys(datastore, "lollipop", "my-app"); actual != nil {
		t.Errorf("expected the old name to record nothing, got %v", actual)
	}
}

// A link made before the keys were recorded has none to copy, and copying
// nothing must not forget the keys the new name already has
func TestCopyAppLinksWithNothingRecorded(t *testing.T) {
	datastore := linkedServices(t, map[string][]string{"lollipop": {"my-app", "renamed-app"}})
	if err := service.SetLinkConfigKeys(datastore, "lollipop", "renamed-app", []string{"REDIS_URL"}); err != nil {
		t.Fatalf("failed to record the keys: %s", err)
	}

	if err := CopyAppLinks(t.Context(), triggerInput(datastore), "my-app", "renamed-app"); err != nil {
		t.Fatalf("failed to copy the app links: %s", err)
	}

	assertRecordedKeys(t, datastore, "lollipop", "renamed-app", []string{"REDIS_URL"})
}

// A clone keeps both, because both apps are still there afterwards and both are
// using the service
func TestACloneLeavesBothNames(t *testing.T) {
	datastore := linkedServices(t, map[string][]string{"lollipop": {"my-app"}})
	if err := service.SetLinkConfigKeys(datastore, "lollipop", "my-app", []string{"MB_DB_CONNECTION_URI"}); err != nil {
		t.Fatalf("failed to record the keys: %s", err)
	}

	if err := CopyAppLinks(t.Context(), triggerInput(datastore), "my-app", "cloned-app"); err != nil {
		t.Fatalf("failed to copy the app links: %s", err)
	}

	assertLinkedApps(t, datastore, "lollipop", []string{"cloned-app", "my-app"})
	assertRecordedKeys(t, datastore, "lollipop", "cloned-app", []string{"MB_DB_CONNECTION_URI"})
	assertRecordedKeys(t, datastore, "lollipop", "my-app", []string{"MB_DB_CONNECTION_URI"})
}

func TestServicesWithLinks(t *testing.T) {
	datastore := linkedServices(t, map[string][]string{
		"lollipop":    {"my-app"},
		"gobstopper":  {"my-app", "other-app"},
		"everlasting": {},
	})

	services, err := ServicesWithLinks(t.Context(), datastore)
	if err != nil {
		t.Fatalf("failed to list the linked services: %s", err)
	}

	slices.Sort(services)
	if expected := []string{"gobstopper", "lollipop"}; !slices.Equal(services, expected) {
		t.Errorf("expected %v, got %v", expected, services)
	}
}

// dokku fires some triggers with no app at all, which leaves nothing to start
func TestStartLinkedServicesWithoutAnApp(t *testing.T) {
	datastore := linkedServices(t, map[string][]string{"lollipop": {"my-app"}})

	if err := StartLinkedServices(t.Context(), triggerInput(datastore), ""); err != nil {
		t.Errorf("expected no error for a trigger naming no app, got %s", err)
	}
}

// Every scheduled service is handed to dokku, in order, and nothing else. A
// service whose recorded schedule cron cannot run is left out and reported,
// since one invalid line makes dokku refuse its whole crontab.
func TestCronEntriesForTrigger(t *testing.T) {
	datastore := withScheduleService(t, "banana", "cherry", "grape", "apple")

	for serviceName, schedule := range map[string]BackupSchedule{
		"apple":  {Schedule: "0 3 * * *", BucketName: "my-bucket"},
		"cherry": {Schedule: "@daily", BucketName: "other-bucket", UseIAM: true},
		"grape":  {Schedule: "daily", BucketName: "my-bucket"},
	} {
		// written directly, since scheduling refuses what grape is recorded
		// with, as a hand edit or an earlier version could have left it
		if err := writeBackupSchedule(datastore, serviceName, schedule); err != nil {
			t.Fatalf("failed to record the schedule for %s: %s", serviceName, err)
		}
	}

	for _, entryFormat := range []string{"", CronEntryFormatJSON} {
		t.Run(entryFormat, func(t *testing.T) {
			tasks, skipped, err := CronEntriesForTrigger(t.Context(), cronEntriesInput(datastore, entryFormat))
			if err != nil {
				t.Fatalf("failed to list the cron entries: %s", err)
			}

			expected := []CronTask{
				{Schedule: "0 3 * * *", Command: "dokku redis:backup apple my-bucket --id default", LogFile: "/var/log/dokku/redis.apple.backup.log"},
				{Schedule: "@daily", Command: "dokku redis:backup cherry other-bucket --id default --use-iam", LogFile: "/var/log/dokku/redis.cherry.backup.log"},
			}
			if !slices.Equal(tasks, expected) {
				t.Errorf("expected %+v, got %+v", expected, tasks)
			}

			if len(skipped) != 1 || !strings.Contains(skipped[0].Error(), "grape") {
				t.Errorf("expected grape to be reported as skipped, got %v", skipped)
			}
		})
	}
}

// A service's MAILTO is handed to dokku with its task. Dokku versions that do not
// read json entries cannot be handed it, so it is reported as ignored there,
// while the backup itself is still scheduled.
func TestCronEntriesForTriggerWithAMailto(t *testing.T) {
	datastore := withScheduleService(t, "apple", "cherry")

	for serviceName, schedule := range map[string]BackupSchedule{
		"apple":  {Schedule: "0 3 * * *", BucketName: "my-bucket", Mailto: "ops@example.com"},
		"cherry": {Schedule: "@daily", BucketName: "my-bucket", Mailto: "ops@example.com;true"},
	} {
		if err := writeBackupSchedule(datastore, serviceName, schedule); err != nil {
			t.Fatalf("failed to record the schedule for %s: %s", serviceName, err)
		}

		// written directly, since set refuses what cherry is recorded with, as
		// a hand edit could have left it
		if err := common.PropertyWrite("redis", serviceName, service.BackupMailtoProperty, schedule.Mailto); err != nil {
			t.Fatalf("failed to record the mailto for %s: %s", serviceName, err)
		}
	}

	expected := []CronTask{
		{Schedule: "0 3 * * *", Command: "dokku redis:backup apple my-bucket --id default", LogFile: "/var/log/dokku/redis.apple.backup.log", Mailto: "ops@example.com"},
	}

	tasks, warnings, err := CronEntriesForTrigger(t.Context(), cronEntriesInput(datastore, CronEntryFormatJSON))
	if err != nil {
		t.Fatalf("failed to list the cron entries: %s", err)
	}
	if !slices.Equal(tasks, expected) {
		t.Errorf("expected %+v, got %+v", expected, tasks)
	}
	// cherry's mailto cannot be written into the crontab, so it is skipped
	if len(warnings) != 1 || !strings.Contains(warnings[0].Error(), "skipping the scheduled backup for cherry") {
		t.Errorf("expected only cherry to be reported as skipped, got %v", warnings)
	}

	tasks, warnings, err = CronEntriesForTrigger(t.Context(), cronEntriesInput(datastore, ""))
	if err != nil {
		t.Fatalf("failed to list the cron entries: %s", err)
	}
	if !slices.Equal(tasks, expected) {
		t.Errorf("expected %+v, got %+v", expected, tasks)
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0].Error(), "backup-mailto for apple is ignored") {
		t.Errorf("expected apple's mailto to be reported as ignored, got %v", warnings)
	}
}

// A datastore with nothing scheduled prints nothing, rather than a blank line
// that would make dokku drop every task other plugins hand it
func TestCronEntriesForTriggerWithNothingScheduled(t *testing.T) {
	datastore := withScheduleService(t, "lollipop")

	entries, skipped, err := CronEntriesForTrigger(t.Context(), cronEntriesInput(datastore, ""))
	if err != nil {
		t.Fatalf("failed to list the cron entries: %s", err)
	}

	if len(entries) != 0 || len(skipped) != 0 {
		t.Errorf("expected nothing, got %q and %v", entries, skipped)
	}
}

// Each schedule is its own task. A schedule that set its own recipient uses
// that, and every other schedule uses the service's.
func TestCronEntriesForTriggerWithSeveralSchedules(t *testing.T) {
	datastore := withScheduleService(t, "lollipop")
	ctx := t.Context()

	for _, input := range []ScheduleBackupInput{
		{Schedule: "0 3 * * *", BucketName: "my-bucket"},
		{ID: "frequent", Schedule: "*/15 * * * *", BucketName: "bucket-a"},
		{ID: "monthly", Schedule: "@monthly", BucketName: "bucket-c", UseIAM: true},
	} {
		input.Datastore = datastore
		input.ServiceName = "lollipop"
		if err := ScheduleBackup(ctx, input); err != nil {
			t.Fatalf("failed to schedule %q: %s", input.ID, err)
		}
	}
	if err := SetProperty(datastore, "lollipop", service.BackupMailtoProperty, "ops@example.com"); err != nil {
		t.Fatalf("failed to set the service mailto: %s", err)
	}
	if err := SetBackupScheduleOverride(ctx, datastore, "lollipop", "frequent", service.BackupMailtoProperty, "dba@example.com"); err != nil {
		t.Fatalf("failed to set the schedule mailto: %s", err)
	}

	tasks, warnings, err := CronEntriesForTrigger(ctx, cronEntriesInput(datastore, CronEntryFormatJSON))
	if err != nil {
		t.Fatalf("failed to list the cron entries: %s", err)
	}
	if len(warnings) != 0 {
		t.Errorf("expected no warnings, got %v", warnings)
	}

	expected := []CronTask{
		{Schedule: "0 3 * * *", Command: "dokku redis:backup lollipop my-bucket --id default", LogFile: "/var/log/dokku/redis.lollipop.backup.log", Mailto: "ops@example.com"},
		{Schedule: "*/15 * * * *", Command: "dokku redis:backup lollipop bucket-a --id frequent", LogFile: "/var/log/dokku/redis.lollipop.backup.log", Mailto: "dba@example.com"},
		{Schedule: "@monthly", Command: "dokku redis:backup lollipop bucket-c --id monthly --use-iam", LogFile: "/var/log/dokku/redis.lollipop.backup.log", Mailto: "ops@example.com"},
	}
	if !slices.Equal(tasks, expected) {
		t.Errorf("expected %+v, got %+v", expected, tasks)
	}
}

// Ahead of a restore every running service exposed through an ambassador has
// it checked, linked or not, as docker started it again by itself after the
// reboot with whatever address it had. One exposed directly has no ambassador,
// and one that is not running gets one when it is started. One whose
// ambassador cannot be made is only warned about, and the rest are still seen
// to.
func TestReconcileExposedServices(t *testing.T) {
	datastore := linkedServices(t, map[string][]string{
		"broken":   {},
		"direct":   {},
		"exposed":  {"hub"},
		"plain":    {},
		"stopped":  {},
		"unlinked": {},
	})
	for _, serviceName := range []string{"broken", "direct", "exposed", "stopped", "unlinked"} {
		if err := os.WriteFile(service.Files(datastore, serviceName).Port, []byte("1234"), 0644); err != nil {
			t.Fatalf("failed to write the port file: %s", err)
		}
	}
	if err := common.PropertyWrite(datastore.Properties().CommandPrefix, "direct", service.ExposeModeProperty, service.ExposeModeDirect); err != nil {
		t.Fatalf("failed to write the property: %s", err)
	}

	// every service but the stopped one has a running container
	scriptedDocker(t, map[string]string{
		"container ps":     `case "$*" in *stopped*) printf def456 ;; *) printf abc123 ;; esac`,
		"inspect --format": `case "$*" in *def456*) printf exited ;; *) printf running ;; esac`,
	})

	reconciled := []string{}
	original := reconcileServicePorts
	t.Cleanup(func() { reconcileServicePorts = original })
	reconcileServicePorts = func(_ context.Context, _ *service.Datastore, serviceName string) error {
		reconciled = append(reconciled, serviceName)
		if serviceName == "broken" {
			return errors.New("unable to publish ports for broken")
		}
		return nil
	}

	ui := cli.NewMockUi()
	if err := ReconcileExposedServices(t.Context(), TriggerInput{Datastore: datastore, Logger: Ui{Ui: ui}}); err != nil {
		t.Fatalf("expected no error, got %s", err)
	}

	if expected := []string{"broken", "exposed", "unlinked"}; !slices.Equal(reconciled, expected) {
		t.Errorf("expected %q to be reconciled, got %q", expected, reconciled)
	}

	if !strings.Contains(ui.ErrorWriter.String(), "unable to publish ports for broken") {
		t.Errorf("expected a warning, got %q", ui.ErrorWriter.String())
	}
}

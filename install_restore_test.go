package main

import "testing"

// TestClassifyInstallOutcome covers every evidence branch of the installer
// result decision without running a real installer or touching the registry.
func TestClassifyInstallOutcome(t *testing.T) {
	const (
		before = "572.60"
		after  = "580.00"
	)
	cases := []struct {
		name         string
		exitCode     int
		rebootNeeded bool
		beforeVer    string
		afterVer     string
		want         installOutcome
	}{
		{"failed exit code", 1603, false, before, "", installOutcomeFailed},
		{"verified version change", exitCodeSuccess, false, before, after, installOutcomeVerified},
		{"version unchanged after success", exitCodeSuccess, false, before, before, installOutcomeNoChange},
		{"unchanged with reboot flag", exitCodeRebootRequired, true, before, before, installOutcomeNoChange},
		{"no version read, reboot required", exitCodeRebootRequired, true, before, "", installOutcomeReboot},
		{"no version read, no reboot", exitCodeSuccess, false, before, "", installOutcomeLaunched},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classifyInstallOutcome(c.exitCode, c.rebootNeeded, c.beforeVer, c.afterVer)
			if got != c.want {
				t.Fatalf("classifyInstallOutcome(%d, %v, %q, %q) = %v, want %v",
					c.exitCode, c.rebootNeeded, c.beforeVer, c.afterVer, got, c.want)
			}
		})
	}
}

// TestInstallNoChangeKeyExistsAndIsLocalized ensures the honest unchanged-version
// message is present in both languages.
func TestInstallNoChangeKeyExistsAndIsLocalized(t *testing.T) {
	for name, set := range map[string]map[string]string{"zh": zhStrings, "en": enStrings} {
		v, ok := set["info_inst_nochange"]
		if !ok || v == "" {
			t.Errorf("%s: info_inst_nochange missing", name)
		}
	}
}

// TestRestoreTDRBackupNoBackupFailsFast verifies the locked restore path keeps
// failing fast when no baseline file exists (no registry write is performed).
func TestRestoreTDRBackupNoBackupFailsFast(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()
	if _, err := RestoreTDRBackup(); err == nil {
		t.Fatal("expected error when restoring with no backup")
	}
}

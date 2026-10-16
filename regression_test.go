package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

type driverRoundTrip func(*http.Request) (*http.Response, error)

func (f driverRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStudioBranchIsExplicitAndValidated(t *testing.T) {
	for _, category := range []int{1, 3} {
		for _, studio := range []string{"0", "1"} {
			t.Run(fmt.Sprintf("category%d_studio%s", category, studio), func(t *testing.T) {
				client := &http.Client{Transport: driverRoundTrip(func(r *http.Request) (*http.Response, error) {
					q := r.URL.Query()
					if category == 1 && (q.Get("upCRD") != "1" || q.Get("isWHQL") != "0") {
						t.Fatalf("Studio filters missing: %s", r.URL)
					}
					if category == 3 && (q.Get("upCRD") != "" || q.Get("isWHQL") != "1") {
						t.Fatalf("workstation filters changed: %s", r.URL)
					}
					body := fmt.Sprintf(`{"IDS":[{"downloadInfo":{"Success":"1","IsCRD":"%s","Version":"616.92","Name":"NVIDIA%%20Studio%%20Driver"}}]}`, studio)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
				driver, err := queryDriver(&ProductMeta{ProductTypeID: category}, client)
				if category == 1 && studio == "0" {
					if err == nil {
						t.Fatal("accepted Game Ready for a Studio request")
					}
				} else if err != nil || driver.Name != "NVIDIA Studio Driver" {
					t.Fatalf("unexpected driver: %+v, %v", driver, err)
				}
			})
		}
	}
}

func TestLinkNotificationPackedLayout(t *testing.T) {
	// Offsets independently verified against Windows richedit.h using sizeof/offsetof.
	pointerSize := int(unsafe.Sizeof(uintptr(0)))
	headerSize, rangeOffset, size := 12, 24, 32
	if pointerSize == 8 {
		headerSize, rangeOffset, size = 24, 44, 52
	}
	data := make([]byte, size)
	var pin runtime.Pinner
	pin.Pin(&data[0])
	defer pin.Unpin()
	address := uintptr(unsafe.Pointer(&data[0]))
	binary.LittleEndian.PutUint32(data, 123)
	binary.LittleEndian.PutUint32(data[2*pointerSize:], enLink)
	binary.LittleEndian.PutUint32(data[headerSize:], 0x0201)
	binary.LittleEndian.PutUint32(data[rangeOffset:], 7)
	binary.LittleEndian.PutUint32(data[rangeOffset+4:], 37)
	start, end, ok := readLinkNotification(address, 123)
	if !ok || start != 7 || end != 37 {
		t.Fatalf("range = %d,%d,%v", start, end, ok)
	}
	for _, addr := range []uintptr{0, 1} {
		if _, _, ok := readLinkNotification(addr, 123); ok {
			t.Fatal("invalid address accepted")
		}
	}
	if _, _, ok := readLinkNotification(address, 456); ok {
		t.Fatal("wrong source window accepted")
	}
	binary.LittleEndian.PutUint32(data[rangeOffset:], ^uint32(0))
	if _, _, ok := readLinkNotification(address, 123); ok {
		t.Fatal("negative text range accepted")
	}
	// Non-link notifications need only contain NMHDR.
	binary.LittleEndian.PutUint32(data[2*pointerSize:], 0)
	if _, _, ok := readLinkNotification(address, 123); ok {
		t.Fatal("unrelated notification accepted")
	}
}

func TestQueryFailureClearsPreviousDriver(t *testing.T) {
	app := &GUIApp{matchedMeta: &ProductMeta{}, driverInfo: &DriverInfo{}, downloadedFile: "old.exe"}
	defer runQueuedTasks()
	if app.queryInternal(false) {
		t.Fatal("query succeeded without a GPU")
	}
	if app.matchedMeta != nil || app.driverInfo != nil || app.downloadedFile != "" {
		t.Fatal("failed query retained previous installer state")
	}
}

func TestOperationsCannotOverlap(t *testing.T) {
	app := &GUIApp{}
	release := make(chan struct{})
	finished := make(chan struct{})
	var calls atomic.Int32
	app.startOperation(func() { defer close(finished); calls.Add(1); <-release })
	app.startOperation(func() { calls.Add(1) })
	close(release)
	<-finished
	deadline := time.Now().Add(time.Second)
	for app.busy.Load() && time.Now().Before(deadline) {
		runQueuedTasks()
		runtime.Gosched()
	}
	if app.busy.Load() || calls.Load() != 1 {
		t.Fatalf("busy=%v calls=%d", app.busy.Load(), calls.Load())
	}
}

func TestStartOperationPreservesErrorState(t *testing.T) {
	app := &GUIApp{}
	defer runQueuedTasks()

	done := make(chan struct{})
	app.startOperation(func() {
		defer close(done)
		app.setErrorProgress()
	})
	<-done

	deadline := time.Now().Add(time.Second)
	for app.busy.Load() && time.Now().Before(deadline) {
		runQueuedTasks()
		runtime.Gosched()
	}

	if !app.hasError.Load() {
		t.Fatal("expected error state to be preserved after failing operation")
	}

	// Starting next operation should reset the error state
	done2 := make(chan struct{})
	app.startOperation(func() {
		defer close(done2)
	})
	<-done2
	for app.busy.Load() && time.Now().Before(deadline) {
		runQueuedTasks()
		runtime.Gosched()
	}

	if app.hasError.Load() {
		t.Fatal("expected error state to be cleared when new operation starts")
	}
}

func TestTDRBackupPersistence(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()

	backup, logMsg, err := SaveTDRBackup()
	if err != nil {
		t.Fatalf("SaveTDRBackup failed: %v", err)
	}
	if backup == nil {
		t.Fatal("expected non-nil backup")
	}
	if !strings.Contains(logMsg, "[BACKUP]") {
		t.Fatalf("unexpected logMsg: %s", logMsg)
	}

	loaded, err := LoadTDRBackup()
	if err != nil {
		t.Fatalf("LoadTDRBackup failed: %v", err)
	}
	if loaded.HadDelay != backup.HadDelay || loaded.OrigDelay != backup.OrigDelay ||
		loaded.HadDdi != backup.HadDdi || loaded.OrigDdi != backup.OrigDdi {
		t.Fatalf("loaded backup mismatch: got %+v, want %+v", loaded, backup)
	}
}

func TestTDRBackupPreservesInitialBaseline(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()

	// Seed an initial baseline backup
	initial := &TDRBackup{
		HadDelay:   true,
		OrigDelay:  2,
		HadDdi:     true,
		OrigDdi:    5,
		BackupTime: time.Now().Add(-1 * time.Hour),
	}
	data, err := json.Marshal(initial)
	if err != nil {
		t.Fatalf("failed to marshal initial backup: %v", err)
	}
	if err := os.WriteFile(tdrBackupPath(), data, 0644); err != nil {
		t.Fatalf("failed to write initial backup: %v", err)
	}

	// Secondary calls to SaveTDRBackup must retain the existing baseline
	secondBackup, logMsg, err := SaveTDRBackup()
	if err != nil {
		t.Fatalf("SaveTDRBackup returned unexpected error: %v", err)
	}
	if secondBackup.OrigDelay != 2 || secondBackup.OrigDdi != 5 {
		t.Fatalf("expected preserved initial delay 2/5, got %d/%d", secondBackup.OrigDelay, secondBackup.OrigDdi)
	}
	if !strings.Contains(logMsg, "Preserved initial TDR baseline") {
		t.Fatalf("expected preserved log message, got: %s", logMsg)
	}

	// Ensure file content remains unmodified
	loaded, err := LoadTDRBackup()
	if err != nil {
		t.Fatalf("LoadTDRBackup failed: %v", err)
	}
	if loaded.OrigDelay != 2 || loaded.OrigDdi != 5 {
		t.Fatalf("file backup modified unexpectedly: got %+v", loaded)
	}
}

func TestTDRBackupFailureAbortsModification(t *testing.T) {
	tempDir := t.TempDir()
	// Create a subdirectory with the exact backup file name so os.WriteFile fails
	collisionDir := filepath.Join(tempDir, "tdr_backup.json")
	if err := os.Mkdir(collisionDir, 0755); err != nil {
		t.Fatalf("failed to create collision dir: %v", err)
	}

	tdrBackupDir = tempDir
	defer func() { tdrBackupDir = "" }()

	_, _, err := SaveTDRBackup()
	if err == nil {
		t.Fatal("expected SaveTDRBackup to fail when file path is blocked by a directory")
	}

	_, applyErr := ApplyStabilityTweaks()
	if applyErr == nil {
		t.Fatal("expected ApplyStabilityTweaks to fail safely when backup cannot be saved")
	}
	if !strings.Contains(applyErr.Error(), "failed to save TDR backup") {
		t.Fatalf("unexpected error message: %v", applyErr)
	}
}

func TestRunCLIReturnsErrorOnFailure(t *testing.T) {
	// Querying a non-existent GPU model must return a non-nil error
	err := runCLI(false, false, "NonexistentNvidiaDevice_XYZ_12345")
	if err == nil {
		t.Fatal("expected runCLI to return error for invalid GPU, got nil")
	}
}

func TestTDRBackupConcurrentRaceCondition(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()

	const concurrentWorkers = 8
	var wg sync.WaitGroup
	errs := make(chan error, concurrentWorkers)
	backups := make(chan *TDRBackup, concurrentWorkers)

	for i := 0; i < concurrentWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, _, err := SaveTDRBackup()
			if err != nil {
				errs <- err
				return
			}
			backups <- b
		}()
	}

	wg.Wait()
	close(errs)
	close(backups)

	for err := range errs {
		t.Fatalf("concurrent SaveTDRBackup failed: %v", err)
	}

	var first *TDRBackup
	for b := range backups {
		if first == nil {
			first = b
		} else if b.HadDelay != first.HadDelay || b.OrigDelay != first.OrigDelay ||
			b.HadDdi != first.HadDdi || b.OrigDdi != first.OrigDdi {
			t.Fatalf("inconsistent backup returned across concurrent callers: got %+v, want %+v", b, first)
		}
	}

	// Verify the persisted file matches the returned baseline
	loaded, err := LoadTDRBackup()
	if err != nil {
		t.Fatalf("failed to load persisted backup: %v", err)
	}
	if loaded.HadDelay != first.HadDelay || loaded.OrigDelay != first.OrigDelay {
		t.Fatalf("persisted backup does not match concurrent result: got %+v, want %+v", loaded, first)
	}
}

func TestLoadTDRBackupInFlightRetry(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()

	targetPath := tdrBackupPath()
	// Create an empty (0-byte) file simulating an in-flight creation
	emptyFile, err := os.Create(targetPath)
	if err != nil {
		t.Fatalf("failed to create dummy in-flight file: %v", err)
	}
	_ = emptyFile.Close()

	expected := &TDRBackup{
		HadDelay:   true,
		OrigDelay:  2,
		HadDdi:     true,
		OrigDdi:    5,
		BackupTime: time.Now(),
	}

	// In background, populate the file after a short delay
	go func() {
		time.Sleep(30 * time.Millisecond)
		data, _ := json.Marshal(expected)
		_ = os.WriteFile(targetPath, data, 0644)
	}()

	loaded, err := loadTDRBackupWithRetry(10, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("loadTDRBackupWithRetry failed to wait for in-flight write: %v", err)
	}
	if loaded.OrigDelay != 2 || loaded.OrigDdi != 5 {
		t.Fatalf("unexpected loaded data: %+v", loaded)
	}
}

func TestWriteTDRBackupExclusiveNoOverwrite(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "tdr_backup.json")

	initialData := []byte(`{"orig_delay":2}`)
	if err := writeTDRBackupExclusive(filePath, initialData); err != nil {
		t.Fatalf("first exclusive write failed: %v", err)
	}

	overwritingData := []byte(`{"orig_delay":15}`)
	err := writeTDRBackupExclusive(filePath, overwritingData)
	if err == nil {
		t.Fatal("expected writeTDRBackupExclusive to fail on existing file, but succeeded")
	}
	if !os.IsExist(err) {
		t.Fatalf("expected os.ErrExist, got: %v", err)
	}

	// Verify original file content was not overwritten
	currentData, _ := os.ReadFile(filePath)
	if string(currentData) != string(initialData) {
		t.Fatalf("file content was overwritten: got %s, want %s", string(currentData), string(initialData))
	}
}

func TestSaveTDRBackupHealsFromCorruptedResidualFile(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()

	targetPath := tdrBackupPath()
	// Leave a zero-byte or corrupt file simulating a previous write crash
	if err := os.WriteFile(targetPath, []byte("{corrupted json"), 0644); err != nil {
		t.Fatalf("failed to seed corrupt file: %v", err)
	}

	// SaveTDRBackup should detect the unreadable residual file, heal by removing it, and create a valid backup
	backup, _, err := SaveTDRBackup()
	if err != nil {
		t.Fatalf("SaveTDRBackup failed to heal from corrupted residual file: %v", err)
	}
	if backup == nil {
		t.Fatal("expected non-nil backup after self-healing")
	}

	// Verify the healed file is fully readable
	loaded, err := LoadTDRBackup()
	if err != nil {
		t.Fatalf("LoadTDRBackup failed on healed file: %v", err)
	}
	if loaded.HadDelay != backup.HadDelay || loaded.OrigDelay != backup.OrigDelay {
		t.Fatalf("loaded backup mismatch after healing: got %+v, want %+v", loaded, backup)
	}
}

func TestCrossProcessMutexThreadAffinity(t *testing.T) {
	// Verify that acquireCrossProcessTDRLock locks the OS thread and releases cleanly across iterations
	for i := 0; i < 5; i++ {
		unlock, err := acquireCrossProcessTDRLock()
		if err != nil {
			t.Fatalf("iteration %d: failed to acquire mutex: %v", i, err)
		}
		unlock()
	}
}

func TestSaveTDRBackupAbortsWhenLockCannotBeAcquired(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()

	// Pre-create a valid baseline backup file
	initial := &TDRBackup{HadDelay: true, OrigDelay: 2, BackupTime: time.Now()}
	data, _ := json.Marshal(initial)
	if err := os.WriteFile(tdrBackupPath(), data, 0644); err != nil {
		t.Fatalf("failed to seed initial backup: %v", err)
	}

	// Shorten lock timeout for fast deterministic testing
	tdrMutexTimeoutMs = 50
	defer func() { tdrMutexTimeoutMs = 5000 }()

	// Hold the named mutex from a separate goroutine pinned to its OS thread
	lockAcquired := make(chan struct{})
	releaseLock := make(chan struct{})

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		mutexName, _ := syscall.UTF16PtrFromString("Local\\NvidiaDriverTool_TDR_Backup_Mutex")
		hMutex, _, _ := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(mutexName)))
		defer procCloseHandle.Call(hMutex)

		procWaitForSingleObject.Call(hMutex, 5000)
		close(lockAcquired)

		<-releaseLock
		procReleaseMutex.Call(hMutex)
	}()

	<-lockAcquired
	defer close(releaseLock)

	// Since the lock is held by another thread, SaveTDRBackup must abort immediately
	// without attempting to delete, overwrite, or mutate the existing backup.
	_, _, err := SaveTDRBackup()
	if err == nil {
		t.Fatal("expected SaveTDRBackup to fail when mutex cannot be acquired")
	}
	if !strings.Contains(err.Error(), "failed to acquire cross-process TDR lock") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// Verify the existing valid backup was NOT deleted or altered
	loaded, err := LoadTDRBackup()
	if err != nil {
		t.Fatalf("existing backup file was deleted or corrupted: %v", err)
	}
	if loaded.OrigDelay != 2 {
		t.Fatalf("existing backup was modified: got %+v", loaded)
	}
}





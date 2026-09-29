package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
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

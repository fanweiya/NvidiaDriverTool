package main

import (
	"syscall"
	"testing"
	"unsafe"
)

const rollbackTestKey = `Software\NvidiaDriverToolRollbackTest`
const keyCreateSubKeyFlag = 0x0004

// TestRollbackRegistryValueRestoresOriginal 验证第二处写入失败时，第一个值能回滚到备份记录的状态。
func TestRollbackRegistryValueRestoresOriginal(t *testing.T) {
	var hKey uintptr
	subKey, _ := syscall.UTF16PtrFromString(rollbackTestKey)
	access := uintptr(keySetValue | keyQueryValue | keyCreateSubKeyFlag)
	ret, _, _ := procRegCreateKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		0, 0, 0, access, 0,
		uintptr(unsafe.Pointer(&hKey)),
		0,
	)
	if ret != 0 {
		t.Fatalf("create test key failed: code %d", ret)
	}
	defer func() {
		procRegCloseKey.Call(hKey)
		del := syscall.NewLazyDLL("advapi32.dll").NewProc("RegDeleteKeyW")
		del.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)))
	}()

	// 原本不存在的值：回滚应当删除
	if err := writeRegistryDword(hKey, "TdrDelay", 3); err != nil {
		t.Fatalf("seed TdrDelay failed: %v", err)
	}
	rollbackRegistryValue(hKey, &TDRBackup{HadDelay: false}, "TdrDelay")
	if v, ok := readRollbackTestDword(hKey, "TdrDelay"); ok {
		t.Fatalf("expected TdrDelay deleted, got %d", v)
	}

	// 原本存在的值：回滚应当写回备份原值
	if err := writeRegistryDword(hKey, "TdrDdiDelay", 2); err != nil {
		t.Fatalf("seed TdrDdiDelay failed: %v", err)
	}
	rollbackRegistryValue(hKey, &TDRBackup{HadDdi: true, OrigDdi: 9}, "TdrDdiDelay")
	if v, ok := readRollbackTestDword(hKey, "TdrDdiDelay"); !ok || v != 9 {
		t.Fatalf("TdrDdiDelay restored to %d (found %v), want 9", v, ok)
	}
}

func readRollbackTestDword(hKey uintptr, name string) (uint32, bool) {
	nameW, _ := syscall.UTF16PtrFromString(name)
	var value uint32
	var size uint32 = 4
	ret, _, _ := procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(nameW)),
		0, 0,
		uintptr(unsafe.Pointer(&value)),
		uintptr(unsafe.Pointer(&size)),
	)
	if ret != 0 {
		return 0, false
	}
	return value, true
}

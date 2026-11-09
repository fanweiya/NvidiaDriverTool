package main

import (
	"strings"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
)

// 后端逻辑（安装器提权、TDR 注册表锁、自检）仍直接调用的 Win32 入口。
// 界面已改用 mygo 原生绘制，这里只保留这些调用所需的声明。
var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")

	procCloseHandle         = kernel32.NewProc("CloseHandle")
	procWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	procGetExitCodeProcess  = kernel32.NewProc("GetExitCodeProcess")
	procShellExecuteExW     = shell32.NewProc("ShellExecuteExW")

	procGetUserDefaultUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")
	procFindWindowW              = user32.NewProc("FindWindowW")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")

	procGetDiskFreeSpaceExW = kernel32.NewProc("GetDiskFreeSpaceExW")
)

// RichEdit ENLINK 通知码，notifications.go 与回归测试使用。
const enLink = 0x070B

func toUTF16(s string) *uint16 {
	ptr, _ := syscall.UTF16PtrFromString(s)
	return ptr
}

// systemUILang 依据 Windows 显示语言选择界面语言：主语言为中文时用中文，其余用英文。
func systemUILang() Lang {
	langID, _, _ := procGetUserDefaultUILanguage.Call()
	if uint16(langID)&0x3FF == 0x04 {
		return LangZH
	}
	return LangEN
}

// singleInstanceMutex 保存互斥量句柄，进程存活期间一直持有。
var singleInstanceMutex uintptr

const errorAlreadyExists = syscall.Errno(183)

// ensureSingleInstance 用命名互斥量限制同一时间只运行一个图形界面实例。
// 已有实例时尝试把它的窗口提到前台并返回 false。
func ensureSingleInstance() bool {
	name := toUTF16("Local\\NvidiaDriverTool.GUI")
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if errno, ok := err.(syscall.Errno); ok && errno == errorAlreadyExists {
		if hwnd := findWindowByTitlePart(T("win_title")); hwnd != 0 {
			procShowWindow.Call(hwnd, 9)
			procSetForegroundWindow.Call(hwnd)
			return false
		}
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Type:    mygo.MessageInfo,
			Title:   T("single_instance_title"),
			Message: T("single_instance_body"),
			Buttons: []string{T("btn_confirm")},
		})
		return false
	}
	singleInstanceMutex = h
	return true
}

const hkeyCurrentUser = 0x80000001

// readHKCUString 读取当前用户注册表字符串值。
func readHKCUString(subKey, name string) string {
	keyW := toUTF16(subKey)
	var hKey uintptr
	if ret, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(keyW)), 0, 0x20019, uintptr(unsafe.Pointer(&hKey))); ret != 0 {
		return ""
	}
	defer procRegCloseKey.Call(hKey)
	buf := make([]uint16, 512)
	size := uint32(len(buf) * 2)
	if ret, _, _ := procRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(toUTF16(name))), 0, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ret != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// readHKCUDword 读取当前用户注册表 32 位值。
func readHKCUDword(subKey, name string) (uint32, bool) {
	keyW := toUTF16(subKey)
	var hKey uintptr
	if ret, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(keyW)), 0, 0x20019, uintptr(unsafe.Pointer(&hKey))); ret != 0 {
		return 0, false
	}
	defer procRegCloseKey.Call(hKey)
	var val uint32
	size := uint32(4)
	if ret, _, _ := procRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(toUTF16(name))), 0, 0, uintptr(unsafe.Pointer(&val)), uintptr(unsafe.Pointer(&size))); ret != 0 {
		return 0, false
	}
	return val, true
}

// freeSpaceBytes 返回指定目录所在卷的剩余空间。
func freeSpaceBytes(dir string) (uint64, error) {
	var free, total, avail uint64
	p := toUTF16(dir)
	ret, _, err := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&avail)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&free)),
	)
	if ret == 0 {
		return 0, err
	}
	return avail, nil
}

// findWindowByTitlePart 找出标题里包含指定文字的第一个顶层窗口。
// 运行中标题可能带上进度后缀，按包含匹配才不会漏掉。
func findWindowByTitlePart(part string) uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		n, _, _ := procGetWindowTextLengthW.Call(hwnd)
		if n == 0 {
			return 1
		}
		buf := make([]uint16, n+1)
		procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
		if strings.Contains(syscall.UTF16ToString(buf), part) {
			found = hwnd
			return 0
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return found
}

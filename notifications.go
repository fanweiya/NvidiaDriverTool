package main

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

var readProcessMemory = syscall.NewLazyDLL("kernel32.dll").NewProc("ReadProcessMemory")

type notificationHeader struct {
	Window uintptr
	ID     uintptr
	Code   uint32
}

func copyNotification(address uintptr, destination unsafe.Pointer, size uintptr) bool {
	var copied uintptr
	result, _, _ := readProcessMemory.Call(^uintptr(0), address, uintptr(destination), size, uintptr(unsafe.Pointer(&copied)))
	return result != 0 && copied == size
}

func readLinkNotification(address, window uintptr) (int32, int32, bool) {
	var header notificationHeader
	if window == 0 || !copyNotification(address, unsafe.Pointer(&header), unsafe.Sizeof(header)) ||
		header.Window != window || header.Code != enLink {
		return 0, 0, false
	}
	// RichEdit ENLINK uses 4-byte packing, including on 64-bit Windows.
	const pointerSize = unsafe.Sizeof(uintptr(0))
	var body [4 + 2*pointerSize + 8]byte
	if !copyNotification(address+unsafe.Sizeof(header), unsafe.Pointer(&body[0]), uintptr(len(body))) {
		return 0, 0, false
	}
	const wmLButtonDown = 0x0201
	if binary.LittleEndian.Uint32(body[:4]) != wmLButtonDown {
		return 0, 0, false
	}
	rangeOffset := 4 + 2*pointerSize
	start := int32(binary.LittleEndian.Uint32(body[rangeOffset:]))
	end := int32(binary.LittleEndian.Uint32(body[rangeOffset+4:]))
	return start, end, start >= 0 && end > start && int64(end)-int64(start) <= 2048
}

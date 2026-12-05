package main

import (
	_ "embed"
	"encoding/binary"
	"unsafe"
)

//go:embed web/app.ico
var appIcon []byte

func loadAppIcon(size int32) uintptr {
	count := int(binary.LittleEndian.Uint16(appIcon[4:]))
	chosen := 6
	for i := 0; i < count; i++ {
		offset := 6 + i*16
		if int32(appIcon[offset]) == size {
			chosen = offset
			break
		}
	}
	length := binary.LittleEndian.Uint32(appIcon[chosen+8:])
	offset := binary.LittleEndian.Uint32(appIcon[chosen+12:])
	if uint64(offset)+uint64(length) > uint64(len(appIcon)) {
		return 0
	}
	return win(user, "CreateIconFromResourceEx", uintptr(unsafe.Pointer(&appIcon[offset])), uintptr(length), 1, 0x00030000, uintptr(size), uintptr(size), 0)
}

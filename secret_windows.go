package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const dpapiAvailable = true

// extra input to DPAPI, so other programs of the same user can't decrypt the
// passwords by accident with a plain CryptUnprotectData call
var dpapiEntropy = []byte("ReoMan device password v1")

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func blobBytes(b *windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(b.Data))) //nolint:errcheck
	return append([]byte(nil), unsafe.Slice(b.Data, b.Size)...)
}

// machine: bound to this computer instead of the user account, so the Windows
// service (its own account) can read the passwords too.
func dpapiProtect(plain []byte, machine bool) ([]byte, error) {
	var out windows.DataBlob
	flags := uint32(windows.CRYPTPROTECT_UI_FORBIDDEN)
	if machine {
		flags |= windows.CRYPTPROTECT_LOCAL_MACHINE
	}
	err := windows.CryptProtectData(blob(plain), nil, blob(dpapiEntropy), 0, nil, flags, &out)
	if err != nil {
		return nil, err
	}
	return blobBytes(&out), nil
}

func dpapiUnprotect(sealed []byte) ([]byte, error) {
	var out windows.DataBlob
	err := windows.CryptUnprotectData(blob(sealed), nil, blob(dpapiEntropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return nil, err
	}
	return blobBytes(&out), nil
}

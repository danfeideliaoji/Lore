//go:build windows

package studio

import (
	"encoding/base64"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const modelKeyEncoding = "windows-dpapi"

func protectModelKey(key string) (string, string, error) {
	if key == "" {
		return modelKeyEncoding, "", nil
	}
	input := []byte(key)
	in := windows.DataBlob{Size: uint32(len(input)), Data: &input[0]}
	var out windows.DataBlob
	err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	runtime.KeepAlive(input)
	if err != nil {
		return "", "", err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return modelKeyEncoding, base64.StdEncoding.EncodeToString(unsafe.Slice(out.Data, int(out.Size))), nil
}
func unprotectModelKey(kind, encoded string) (string, error) {
	if kind != modelKeyEncoding {
		return "", fmt.Errorf("密钥保护格式与本机不兼容")
	}
	if encoded == "" {
		return "", nil
	}
	input, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(input) == 0 {
		return "", fmt.Errorf("已保存的密钥格式无效")
	}
	in := windows.DataBlob{Size: uint32(len(input)), Data: &input[0]}
	var out windows.DataBlob
	err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	runtime.KeepAlive(input)
	if err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return string(unsafe.Slice(out.Data, int(out.Size))), nil
}
func replaceModelConfigFile(source, target string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

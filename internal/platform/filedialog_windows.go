//go:build windows

package platform

import (
	"strings"
	"syscall"
	"unsafe"
)

var (
	comdlg32            = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileName = comdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileName = comdlg32.NewProc("GetSaveFileNameW")
)

const (
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000
	ofnOverwritePrompt = 0x00000002
	ofnNoChangeDir     = 0x00000008
)

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

func utf16Filter(label string, exts []string) []uint16 {
	var patterns []string
	for _, e := range exts {
		patterns = append(patterns, "*"+e)
	}
	if len(patterns) == 0 {
		patterns = []string{"*.*"}
	}
	s := label + "\x00" + strings.Join(patterns, ";") + "\x00All Files\x00*.*\x00\x00"
	var out []uint16
	for _, r := range s {
		out = append(out, uint16(r))
	}
	return out
}

// OpenFile invokes Windows comdlg32 GetOpenFileNameW with zero CGO.
func OpenFile(title string, exts []string) (string, error) {
	buf := make([]uint16, 4096)
	filter := utf16Filter("Supported files", exts)
	titlePtr, _ := syscall.UTF16PtrFromString(title)

	ofn := openFileNameW{
		lpstrFilter: &filter[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  titlePtr,
		flags:       ofnPathMustExist | ofnFileMustExist | ofnNoChangeDir,
	}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	ret, _, _ := procGetOpenFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", ErrCanceled
	}
	return syscall.UTF16ToString(buf), nil
}

// SaveFile invokes Windows comdlg32 GetSaveFileNameW with zero CGO.
func SaveFile(title, suggestedName, ext string) (string, error) {
	buf := make([]uint16, 4096)
	initName, _ := syscall.UTF16FromString(suggestedName + ext)
	copy(buf, initName)
	var exts []string
	if ext != "" {
		exts = []string{ext}
	}
	filter := utf16Filter("Export", exts)
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	defExt := strings.TrimPrefix(ext, ".")
	defExtPtr, _ := syscall.UTF16PtrFromString(defExt)

	ofn := openFileNameW{
		lpstrFilter: &filter[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  titlePtr,
		lpstrDefExt: defExtPtr,
		flags:       ofnOverwritePrompt | ofnNoChangeDir,
	}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	ret, _, _ := procGetSaveFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", ErrCanceled
	}
	return syscall.UTF16ToString(buf), nil
}

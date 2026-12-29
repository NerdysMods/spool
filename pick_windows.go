package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	ole32         = syscall.NewLazyDLL("ole32.dll")
	shell32       = syscall.NewLazyDLL("shell32.dll")
	user32        = syscall.NewLazyDLL("user32.dll")
	coInitialize  = ole32.NewProc("CoInitializeEx")
	coUninit      = ole32.NewProc("CoUninitialize")
	coCreate      = ole32.NewProc("CoCreateInstance")
	coFree        = ole32.NewProc("CoTaskMemFree")
	itemFromPath  = shell32.NewProc("SHCreateItemFromParsingName")
	foreground    = user32.NewProc("GetForegroundWindow")
	getWindowText = user32.NewProc("GetWindowTextW")

	clsidFileOpen = syscall.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde, Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	iidFileOpen   = syscall.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768, Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	iidShellItem  = syscall.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}

	pickMu sync.Mutex
)

// comObj is a Windows COM object. Calls go by position in its method table;
// the numbers below come from Microsoft's shobjidl.h order.
type comObj struct{ methods *[32]uintptr }

const (
	mRelease     = 2
	mShow        = 3
	mSetOptions  = 9
	mGetOptions  = 10
	mSetFolder   = 12
	mSetTitle    = 17
	mGetResults  = 27
	mDisplayName = 5 // on a shell item
	mCount       = 7 // on a list of shell items
	mItemAt      = 8

	foldersOnly     = 0x20
	forceFileSystem = 0x40
	pathMustExist   = 0x800
	severalItems    = 0x200
	fileSystemPath  = 0x80058000
	cancelled       = 0x800704c7
)

//go:uintptrescapes
func (o *comObj) call(n int, a ...uintptr) uint32 {
	r, _, _ := syscall.SyscallN(o.methods[n], append([]uintptr{uintptr(unsafe.Pointer(o))}, a...)...)
	return uint32(r)
}

func failed(hr uint32) bool { return hr&0x80000000 != 0 }

// spoolWindow finds our own window, so the folder window opens on top of it.
func spoolWindow() uintptr {
	h, _, _ := foreground.Call()
	if h == 0 {
		return 0
	}
	buf := make([]uint16, 128)
	getWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if !strings.HasPrefix(syscall.UTF16ToString(buf), "Spool") {
		return 0
	}
	return h
}

// pickFolders shows the standard Windows folder window. No paths means cancelled.
func pickFolders(title, start string, several bool) ([]string, error) {
	if !pickMu.TryLock() {
		return nil, nil // one is already open
	}
	defer pickMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if hr, _, _ := coInitialize.Call(0, 2|4); failed(uint32(hr)) { // single-threaded, as shell windows need
		return nil, fmt.Errorf("folder window: %#x", uint32(hr))
	}
	defer coUninit.Call()

	var dlg *comObj
	if hr, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&clsidFileOpen)), 0, 1, uintptr(unsafe.Pointer(&iidFileOpen)), uintptr(unsafe.Pointer(&dlg))); failed(uint32(hr)) || dlg == nil {
		return nil, fmt.Errorf("folder window: %#x", uint32(hr))
	}
	defer dlg.call(mRelease)

	var opts uint32
	dlg.call(mGetOptions, uintptr(unsafe.Pointer(&opts)))
	opts |= foldersOnly | forceFileSystem | pathMustExist
	if several {
		opts |= severalItems
	}
	if hr := dlg.call(mSetOptions, uintptr(opts)); failed(hr) {
		return nil, fmt.Errorf("folder window: %#x", hr)
	}
	if t, err := syscall.UTF16PtrFromString(title); err == nil {
		dlg.call(mSetTitle, uintptr(unsafe.Pointer(t)))
	}
	if p, err := syscall.UTF16PtrFromString(start); err == nil && start != "" {
		var item *comObj
		hr, _, _ := itemFromPath.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
		if !failed(uint32(hr)) && item != nil {
			dlg.call(mSetFolder, uintptr(unsafe.Pointer(item)))
			item.call(mRelease)
		}
	}

	if hr := dlg.call(mShow, spoolWindow()); hr == cancelled {
		return nil, nil
	} else if failed(hr) {
		return nil, fmt.Errorf("folder window: %#x", hr)
	}
	var list *comObj
	if hr := dlg.call(mGetResults, uintptr(unsafe.Pointer(&list))); failed(hr) || list == nil {
		return nil, fmt.Errorf("folder window: %#x", hr)
	}
	defer list.call(mRelease)
	var n uint32
	list.call(mCount, uintptr(unsafe.Pointer(&n)))
	var out []string
	for i := uint32(0); i < n; i++ {
		var item *comObj
		if hr := list.call(mItemAt, uintptr(i), uintptr(unsafe.Pointer(&item))); failed(hr) || item == nil {
			return nil, fmt.Errorf("folder window: %#x", hr)
		}
		p, err := itemPath(item)
		item.call(mRelease)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func itemPath(item *comObj) (string, error) {
	var name *uint16
	if hr := item.call(mDisplayName, fileSystemPath, uintptr(unsafe.Pointer(&name))); failed(hr) || name == nil {
		return "", fmt.Errorf("folder window: %#x", hr)
	}
	defer coFree.Call(uintptr(unsafe.Pointer(name)))
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(name), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(name, n)), nil
}

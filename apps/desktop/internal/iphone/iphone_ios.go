// Package iphone is the app's side of what only iOS can do and Wails
// doesn't: links other apps open, and keeping web pages out of the app's own
// web view. native_ios.m is the other half.
package iphone

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework UIKit -framework WebKit
#include <stdlib.h>
void halyardNoBackup(const char *path);
*/
import "C"

import (
	"sync"
	"unsafe"
)

var (
	mu      sync.Mutex
	open    func(url string)
	waiting []string // opened before the app was ready
)

// OnOpen calls f with each halyard: link opened with Halyard, also those
// that started it.
func OnOpen(f func(url string)) {
	mu.Lock()
	open = f
	early := waiting
	waiting = nil
	mu.Unlock()
	for _, u := range early {
		f(u)
	}
}

//export halyardOpened
func halyardOpened(url *C.char) {
	u := C.GoString(url)
	mu.Lock()
	f := open
	if f == nil {
		waiting = append(waiting, u)
	}
	mu.Unlock()
	if f != nil {
		f(u)
	}
}

// NoBackup leaves a folder out of iCloud and computer backups: it holds this
// device's private key.
func NoBackup(dir string) {
	p := C.CString(dir)
	defer C.free(unsafe.Pointer(p))
	C.halyardNoBackup(p)
}

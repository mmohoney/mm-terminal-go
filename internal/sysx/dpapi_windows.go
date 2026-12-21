package sysx

import (
	"errors"
	"syscall"
	"unsafe"
)

var (
	crypt32  = syscall.NewLazyDLL("crypt32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	protect  = crypt32.NewProc("CryptProtectData")
	unprot   = crypt32.NewProc("CryptUnprotectData")
	localFre = kernel32.NewProc("LocalFree")
)

type blob struct {
	n uint32
	p *byte
}

func toBlob(b []byte) blob {
	if len(b) == 0 {
		return blob{}
	}
	return blob{n: uint32(len(b)), p: &b[0]}
}

func transform(proc *syscall.LazyProc, data []byte) ([]byte, error) {
	in := toBlob(data)
	var out blob
	r, _, err := proc.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, errors.New("encryption call failed: " + err.Error())
	}
	defer localFre.Call(uintptr(unsafe.Pointer(out.p)))
	res := make([]byte, out.n)
	copy(res, unsafe.Slice(out.p, out.n))
	return res, nil
}

func Protect(data []byte) ([]byte, error)   { return transform(protect, data) }
func Unprotect(data []byte) ([]byte, error) { return transform(unprot, data) }

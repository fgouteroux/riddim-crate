package win

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// comObject is a Windows COM object: a pointer to its table of methods.
type comObject struct {
	methods *[64]uintptr
}

// call calls a method. What args point to must stay where it is until the end,
// but Go can move the variables of a function: uintptrescapes keeps those that
// are converted in the call itself, as LazyProc.Call does.
//
//go:uintptrescapes
func (c *comObject) call(method int, args ...uintptr) error {
	args = append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)
	hr, _, _ := syscall.SyscallN(c.methods[method], args...)
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}

// The first methods of every COM object.
const (
	comQueryInterface = 0
	comAddRef         = 1
	comRelease        = 2
)

// comHandler is a COM object of ours, that Windows calls when something happens.
type comHandler struct {
	methods *[4]uintptr
	kind    windows.GUID
	invoke  func(a, b uintptr)
}

// newHandler returns an object of this kind, whose only method is invoke. It is kept until
// the end of the program, as the other side does not tell Go when it is done.
func newHandler(kind string, invoke func(a, b uintptr)) uintptr {
	id, err := windows.GUIDFromString(kind)
	if err != nil {
		panic(err) // a constant of the program
	}
	h := &comHandler{&handlerMethods, id, invoke}
	handlers = append(handlers, h)
	return uintptr(unsafe.Pointer(h))
}

var (
	handlers       []*comHandler      // only used by the thread of the window
	refused        func(windows.GUID) // for the tests: another kind was asked
	handlerMethods = [4]uintptr{
		queryInterface(func(object uintptr) windows.GUID { return (*(**comHandler)(unsafe.Pointer(&object))).kind }),
		syscall.NewCallback(func(*comHandler) uintptr { return 1 }),
		syscall.NewCallback(func(*comHandler) uintptr { return 1 }),
		syscall.NewCallback(func(h *comHandler, a, b uintptr) uintptr {
			h.invoke(a, b)
			return 0
		}),
	}
)

// queryInterface makes the first method of an object of ours: it says that the
// object is of its kind, besides IUnknown, which they all are.
func queryInterface(kind func(object uintptr) windows.GUID) uintptr {
	iUnknown := windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	const noInterface = 0x80004002
	return syscall.NewCallback(func(object uintptr, id *windows.GUID, out *uintptr) uintptr {
		if *id != iUnknown && *id != kind(object) {
			if refused != nil {
				refused(*id)
			}
			*out = 0
			return noInterface
		}
		*out = object
		return 0
	})
}

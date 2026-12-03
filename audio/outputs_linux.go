//go:build linux && (amd64 || arm64)

package audio

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The system's outputs, for Outputs: through PulseAudio's context API,
// which PipeWire serves through pipewire-pulse as well (sinks are the
// devices of both), or, where libpulse is missing, through ALSA's device
// name hints. All of it through purego, like the output itself.

const ptrSize = 8 // amd64 and arm64, which this file builds for

var (
	pulseCtxLoad sync.Once
	pulseCtxErr  error

	paThreadedMainloopNew     func() uintptr
	paThreadedMainloopGetAPI  func(ml uintptr) uintptr
	paThreadedMainloopStart   func(ml uintptr) int32
	paThreadedMainloopStop    func(ml uintptr)
	paThreadedMainloopLock    func(ml uintptr)
	paThreadedMainloopUnlock  func(ml uintptr)
	paThreadedMainloopWait    func(ml uintptr)
	paThreadedMainloopSignal  func(ml uintptr, waitForAccept int32)
	paThreadedMainloopFree    func(ml uintptr)
	paContextNew              func(api uintptr, name *byte) uintptr
	paContextUnref            func(cx uintptr)
	paContextDisconnect       func(cx uintptr)
	paContextGetState         func(cx uintptr) int32
	paContextSetStateCallback func(cx uintptr, cb uintptr)
	paContextConnect          func(cx uintptr, server *byte, flags uint32, dir *byte) int32
	paContextErrno            func(cx uintptr) int32
	paContextGetServerInfo    func(cx uintptr, cb uintptr, data uintptr) uintptr
	paContextGetSinkInfoList  func(cx uintptr, cb uintptr, data uintptr) uintptr
	paOperationUnref          func(op uintptr)
	paOperationGetState       func(op uintptr) int32
	paStrerrorOf              func(err int32) *byte
)

// PulseAudio's context and operation states, and its connection flags.
const (
	paContextFailed     = 5
	paContextTerminated = 6
	paContextReady      = 4

	paContextNoFlags   = 0
	paOperationRunning = 0
)

// loadPulseContext binds libpulse's context API, once.
func loadPulseContext() {
	pulseCtxLoad.Do(func() {
		lib, err := purego.Dlopen("libpulse.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			pulseCtxErr = err
			return
		}
		bind := func(f any, name string) {
			purego.RegisterLibFunc(f, lib, name)
		}
		bind(&paThreadedMainloopNew, "pa_threaded_mainloop_new")
		bind(&paThreadedMainloopGetAPI, "pa_threaded_mainloop_get_api")
		bind(&paThreadedMainloopStart, "pa_threaded_mainloop_start")
		bind(&paThreadedMainloopStop, "pa_threaded_mainloop_stop")
		bind(&paThreadedMainloopLock, "pa_threaded_mainloop_lock")
		bind(&paThreadedMainloopUnlock, "pa_threaded_mainloop_unlock")
		bind(&paThreadedMainloopWait, "pa_threaded_mainloop_wait")
		bind(&paThreadedMainloopSignal, "pa_threaded_mainloop_signal")
		bind(&paThreadedMainloopFree, "pa_threaded_mainloop_free")
		bind(&paContextNew, "pa_context_new")
		bind(&paContextUnref, "pa_context_unref")
		bind(&paContextDisconnect, "pa_context_disconnect")
		bind(&paContextGetState, "pa_context_get_state")
		bind(&paContextSetStateCallback, "pa_context_set_state_callback")
		bind(&paContextConnect, "pa_context_connect")
		bind(&paContextErrno, "pa_context_errno")
		bind(&paContextGetServerInfo, "pa_context_get_server_info")
		bind(&paContextGetSinkInfoList, "pa_context_get_sink_info_list")
		bind(&paOperationUnref, "pa_operation_unref")
		bind(&paOperationGetState, "pa_operation_get_state")
		bind(&paStrerrorOf, "pa_strerror")
	})
}

// paErr says err as PulseAudio names it, or the raw number.
func paErr(code int32) error {
	if paStrerrorOf != nil {
		if p := paStrerrorOf(code); p != nil {
			return fmt.Errorf("audio: PulseAudio: %s", goStrOf(p))
		}
	}
	return fmt.Errorf("audio: PulseAudio: error %d", code)
}

// goStrOf copies the C string at p.
func goStrOf(p *byte) string {
	if p == nil {
		return ""
	}
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	n := 0
	for *(*byte)(unsafe.Add(base, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(base), n))
}

// cstrAt reads the NUL-terminated C string at p.
func cstrAt(p ptr) string {
	if p == 0 {
		return ""
	}
	return goStrOf((*byte)(cptr(p)))
}

// ptr is a C pointer, as the linux backend's ffi.go has it.
type ptr = uintptr

// cptr turns a C pointer held in a uintptr into one unsafe.Add can take,
// as ffi.go's goStr reads its strings.
func cptr(p ptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

// listOutputs lists the sinks of the sound server: through PulseAudio's
// context API where libpulse is there (PipeWire's pipewire-pulse speaks
// it too), else through ALSA's device name hints.
func listOutputs() ([]Output, error) {
	loadPulseContext()
	if pulseCtxErr == nil {
		if outs, err := pulseOutputs(); err == nil {
			return outs, nil
		}
	}
	return alsaOutputs()
}

// sinkInfo collects what the sink callbacks gather, under its lock.
type sinkInfo struct {
	mu        sync.Mutex
	done      bool   // the sink list's operation finished
	defaultID string // the server's default sink
	outs      []Output
}

// serverInfoDefaultSink is the offset of pa_server_info's default_sink_name:
// four pointers, then pa_sample_spec (12 bytes with its padding), then the
// pointer, which C aligns to the pointer's size.
const serverInfoDefaultSink = 4*ptrSize + 12 + (ptrSize - (4*ptrSize+12)%ptrSize)

// pulseOutputs connects to the sound server and lists its sinks: the
// server info for the default, the sink list for all of them. The state
// and the two operations are polled: libpulse calls the state callback
// from inside pa_context_connect, on the calling thread, which wedges the
// threaded mainloop's dispatch, so nothing of the callback kind is
// registered before the connection is up.
func pulseOutputs() ([]Output, error) {
	ml := paThreadedMainloopNew()
	if ml == 0 {
		return nil, errors.New("audio: PulseAudio: no threaded mainloop")
	}
	defer paThreadedMainloopFree(ml)
	if paThreadedMainloopStart(ml) < 0 {
		return nil, errors.New("audio: PulseAudio: the mainloop did not start")
	}

	info := &sinkInfo{}
	serverCb := purego.NewCallback(func(_ uintptr, si uintptr, _ uintptr) int32 {
		if si != 0 {
			info.mu.Lock()
			defaultP := *(*ptr)(unsafe.Add(cptr(si), serverInfoDefaultSink))
			info.defaultID = cstrAt(defaultP)
			info.mu.Unlock()
		}
		return 0
	})
	sinkCb := purego.NewCallback(func(_ uintptr, si uintptr, eol uintptr, _ uintptr) int32 {

		if eol == 0 && si != 0 {
			name := cstrAt(*(*ptr)(cptr(si)))
			desc := cstrAt(*(*ptr)(unsafe.Add(cptr(si), 2*ptrSize)))
			info.mu.Lock()
			info.outs = append(info.outs, Output{ID: name, Name: desc})
			info.mu.Unlock()
		}
		return 0
	})

	cx, err := pulseConnect(ml)
	if cx != 0 {
		defer paContextUnref(cx)
	}
	if err != nil {
		return nil, err
	}

	paThreadedMainloopLock(ml)
	serverOp := paContextGetServerInfo(cx, serverCb, 0)
	if serverOp != 0 {
		defer paOperationUnref(serverOp)
	}
	sinkOp := paContextGetSinkInfoList(cx, sinkCb, 0)
	if sinkOp != 0 {
		defer paOperationUnref(sinkOp)
	}
	if serverOp == 0 || sinkOp == 0 {
		paThreadedMainloopUnlock(ml)
		return nil, errors.New("audio: PulseAudio: the server refused the queries")
	}
	// The operations run on the mainloop thread: unlocked, it dispatches
	// them; the answers land in info.
	deadline := time.Now().Add(5 * time.Second)
	for {
		serverDone := paOperationGetState(serverOp) != paOperationRunning
		sinkDone := paOperationGetState(sinkOp) != paOperationRunning
		if serverDone && sinkDone || time.Now().After(deadline) {
			break
		}
		paThreadedMainloopUnlock(ml)
		time.Sleep(10 * time.Millisecond)
		paThreadedMainloopLock(ml)
	}
	paThreadedMainloopUnlock(ml)
	if serverOp := paOperationGetState(serverOp); serverOp == paOperationRunning {
		return nil, errors.New("audio: PulseAudio: the server info did not come")
	}
	if paOperationGetState(sinkOp) == paOperationRunning {
		return nil, errors.New("audio: PulseAudio: the sink list did not come")
	}

	info.mu.Lock()
	defer info.mu.Unlock()
	if len(info.outs) == 0 {
		return nil, errors.New("audio: PulseAudio: no output")
	}
	for i := range info.outs {
		info.outs[i].Default = info.outs[i].ID == info.defaultID
	}
	return info.outs, nil
}

// pulseConnect makes the context of the threaded mainloop and connects it
// to the sound server, waiting for it to be ready or fail: the context is
// returned either way, for the caller to unref.
func pulseConnect(ml uintptr) (cx ptr, err error) {
	paThreadedMainloopLock(ml)
	defer paThreadedMainloopUnlock(ml)
	cx = paContextNew(paThreadedMainloopGetAPI(ml), cstr(appName()))
	if cx == 0 {
		return 0, errors.New("audio: PulseAudio: no context")
	}
	if paContextConnect(cx, nil, paContextNoFlags, nil) < 0 {
		return cx, paErr(int32(paContextErrno(cx)))
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		switch paContextGetState(cx) {
		case paContextReady:
			return cx, nil
		case paContextFailed, paContextTerminated:
			return cx, paErr(int32(paContextErrno(cx)))
		}
		if time.Now().After(deadline) {
			return cx, errors.New("audio: PulseAudio: the connection did not come")
		}
		paThreadedMainloopUnlock(ml)
		time.Sleep(10 * time.Millisecond)
		paThreadedMainloopLock(ml)
	}
}

// ALSA, where libpulse is missing: snd_device_name_hint lists the PCM
// devices, their NAME the device open takes and their DESC the first line
// of what they are called.

var (
	alsaHintLoad sync.Once
	alsaHintErr  error

	sndDeviceNameHint     func(card int32, iface *byte, hints *uintptr) int32
	sndDeviceNameGetHint  func(hint uintptr, key *byte) *byte
	sndDeviceNameFreeHint func(hints uintptr) int32
	freeFn                uintptr
)

// alsaOutputs lists the playback devices ALSA names: each hint's NAME is
// what the device open takes, its DESC's first line what it is called.
func alsaOutputs() ([]Output, error) {
	alsaHintLoad.Do(func() {
		lib, err := purego.Dlopen("libasound.so.2", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			alsaHintErr = err
			return
		}
		purego.RegisterLibFunc(&sndDeviceNameHint, lib, "snd_device_name_hint")
		purego.RegisterLibFunc(&sndDeviceNameGetHint, lib, "snd_device_name_get_hint")
		purego.RegisterLibFunc(&sndDeviceNameFreeHint, lib, "snd_device_name_free_hint")
		freeFn, _ = purego.Dlsym(purego.RTLD_DEFAULT, "free")
	})
	if alsaHintErr != nil {
		return nil, alsaHintErr
	}
	iface := cstr("pcm")
	var hints uintptr
	if e := sndDeviceNameHint(-1, iface, &hints); e < 0 {
		return nil, fmt.Errorf("audio: ALSA: %d", e)
	}
	defer sndDeviceNameFreeHint(hints)
	var outs []Output
	for i := 0; ; i++ {
		// hints is a nil-terminated array of opaque hints, each read by
		// snd_device_name_get_hint, whose answer is malloc'd: freed here.
		h := *(*ptr)(unsafe.Add(cptr(hints), i*ptrSize))
		if h == 0 {
			break
		}
		name, desc := hintValue(h, "NAME"), hintValue(h, "DESC")
		isOut := hintValue(h, "IOID") != "Input"
		if name != "" && isOut {
			outs = append(outs, Output{ID: name, Name: strings.SplitN(desc, "\n", 2)[0]})
		}
	}
	if len(outs) == 0 {
		return nil, errors.New("audio: ALSA: no output")
	}
	return outs, nil
}

// hintValue reads key of the ALSA hint h, "" for none. The answer is
// malloc'd, and freed here with libc's free.
func hintValue(h ptr, key string) string {
	if freeFn == 0 {
		return ""
	}
	k := cstr(key)
	v := sndDeviceNameGetHint(h, k)
	defer purego.SyscallN(freeFn, uintptr(unsafe.Pointer(v)))
	return goStrOf(v)
}

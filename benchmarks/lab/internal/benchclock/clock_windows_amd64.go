// Package benchclock measures short intervals on machines with an invariant,
// synchronized TSC. Only the benchmark depends on this package.
package benchclock

import (
	"fmt"
	"slices"
	"syscall"
	"time"
	"unsafe"
)

func Read() uint64

var nsPerTick float64

func Since(start uint64) int64 {
	end := Read()
	if end <= start {
		panic("non-monotonic TSC")
	}
	return int64(float64(end-start)*nsPerTick + 0.5)
}

func Calibrate() string {
	dll := syscall.NewLazyDLL("kernel32.dll")
	qpc := dll.NewProc("QueryPerformanceCounter")
	var hz int64
	if ok, _, _ := dll.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&hz))); ok == 0 || hz <= 0 {
		panic("no QPC")
	}
	pair := func() (uint64, int64) {
		var q int64
		a := Read()
		ok, _, _ := qpc.Call(uintptr(unsafe.Pointer(&q)))
		b := Read()
		if ok == 0 {
			panic("QPC failed")
		}
		return (a + b) / 2, q
	}
	pair()
	var freq [5]float64
	for i := range freq {
		a, q := pair()
		time.Sleep(100 * time.Millisecond)
		b, r := pair()
		freq[i] = float64(b-a) * float64(hz) / float64(r-q)
	}
	slices.Sort(freq[:])
	if freq[2] <= 0 || freq[3]/freq[1] > 1.002 {
		panic("unstable TSC calibration")
	}
	nsPerTick = 1e9 / freq[2]
	return fmt.Sprintf("TSC %.0f Hz (QPC %d Hz), estimates %.0f", freq[2], hz, freq)
}

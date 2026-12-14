//go:build !windows || !amd64

package benchclock

import "time"

var epoch = time.Now()

func Calibrate() string        { return "Go monotonic clock" }
func Read() uint64             { return uint64(time.Since(epoch)) }
func Since(start uint64) int64 { return int64(Read() - start) }
